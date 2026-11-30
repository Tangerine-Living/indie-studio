package generate

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"pixelbench/internal/apperr"
)

// comfyClientID 是本应用提交给 ComfyUI 的客户端标识；取消任务时
// 只清理带这个标识的提示，不会误伤别的客户端。
const comfyClientID = "pixelbench"

type comfy struct {
	base     string
	workflow string
	bindings *ProfileBindings
	engine   Engine
	client   *http.Client
}

func newComfy(cfg ComfyConfig) (*comfy, error) {
	base, err := validateHTTPURL(cfg.BaseURL, "ComfyUI")
	if err != nil {
		return nil, err
	}
	workflow := strings.TrimSpace(cfg.Workflow)
	if workflow == "" {
		workflow = sdxlWorkflow
	}
	return &comfy{
		base:     base,
		workflow: workflow,
		bindings: cfg.Bindings,
		engine:   cfg.Engine,
		client:   httpClient(60 * time.Second),
	}, nil
}

func (c *comfy) ID() string { return ProviderComfyUI }

func (c *comfy) Test(ctx context.Context) (TestResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/system_stats", nil)
	if err != nil {
		return TestResult{}, apperr.Wrap("PROVIDER_UNAVAILABLE", "ComfyUI 地址无效", err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return TestResult{}, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法连接 ComfyUI，请确认它已启动并监听 "+c.base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return TestResult{}, apperr.New("PROVIDER_UNAVAILABLE", "ComfyUI 返回了错误状态").
			WithDetail(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, readSnippet(resp.Body)))
	}
	var stats struct {
		System struct {
			Version string `json:"comfyui_version"`
			Python  string `json:"python_version"`
		} `json:"system"`
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&stats)
	detail := stats.System.Version
	if len(stats.Devices) > 0 {
		detail += " · " + stats.Devices[0].Name
	}
	return TestResult{OK: true, Message: "ComfyUI 已连接", Detail: strings.TrimSpace(detail)}, nil
}

type comfyImage struct {
	Filename  string `json:"filename"`
	Subfolder string `json:"subfolder"`
	Type      string `json:"type"`
}

type comfyHistoryEntry struct {
	Status struct {
		StatusStr string `json:"status_str"`
		Completed bool   `json:"completed"`
	} `json:"status"`
	Outputs map[string]struct {
		Images []comfyImage `json:"images"`
	} `json:"outputs"`
}

func (c *comfy) Generate(
	ctx context.Context,
	req JobRequest,
	progress ProgressFunc,
) ([]GeneratedImage, error) {
	report := func(percent int, stage string) {
		if progress != nil {
			progress(percent, stage)
		}
	}
	// 在上传任何图片或提交任务前处理语言；同样保护参考图和局部重绘。
	req = decorateRequest(req, c.bindings)
	originalPrompt, originalNegative := req.Prompt, req.NegativePrompt
	var err error
	req.Prompt, err = prepareComfyPrompt(req.Prompt, "提示词")
	if err != nil {
		return nil, err
	}
	req.NegativePrompt, err = prepareComfyPrompt(req.NegativePrompt, "负面提示词")
	if err != nil {
		return nil, err
	}
	if req.Prompt != originalPrompt || req.NegativePrompt != originalNegative {
		report(5, "已在本机转换中文提示词")
	}
	if req.Mode == JobModeInpaint {
		uploaded, err := c.uploadInpaintImages(ctx, req)
		if err != nil {
			return nil, err
		}
		req.ImageName = uploaded.image
		req.MaskName = uploaded.mask
		report(8, "已上传原图与蒙版")
	} else if strings.TrimSpace(req.ReferenceImage) != "" {
		// Provider 是最后一道架构边界：即使绕过队列直接调用，也只能
		// 用固定的内置 SDXL 参考图链路。
		if !referenceEngineAllowed(c.engine) {
			return nil, unsupportedReferenceError(FixedSDXLCheckpoint)
		}
		name, err := c.uploadReferenceImage(ctx, req.ReferenceImage)
		if err != nil {
			return nil, err
		}
		req.ReferenceName = name
		report(8, "已上传参考图")
	}
	workflow, err := rewriteWorkflow(c.workflow, req, c.bindings)
	if err != nil {
		return nil, err
	}
	// 参考图接入产品固定的 IP-Adapter 节点；不查询模型清单。
	if strings.TrimSpace(req.ReferenceName) != "" {
		report(9, "接入参考图")
		workflow, err = c.applyReferenceGraph(workflow, req)
		if err != nil {
			return nil, err
		}
	}
	report(10, "提交工作流")
	payload, _ := json.Marshal(map[string]any{
		"prompt":    json.RawMessage(workflow),
		"client_id": comfyClientID,
	})
	body, err := c.request(ctx, http.MethodPost, c.base+"/prompt", payload)
	if err != nil {
		if ctx.Err() != nil {
			// 提交过程中被取消：请求可能已经到了服务端，只是响应没回来。
			// 不知道 prompt id，就按 client_id 清掉本应用排队的提示。
			c.cancelServerPrompts("")
		}
		return nil, err
	}
	var queued struct {
		PromptID string         `json:"prompt_id"`
		NodeErrs map[string]any `json:"node_errors"`
	}
	if err := json.Unmarshal(body, &queued); err != nil || queued.PromptID == "" {
		return nil, apperr.New("PROVIDER_ERROR", "ComfyUI 没有返回任务 ID").
			WithDetail(readSnippet(bytes.NewReader(body)))
	}
	if len(queued.NodeErrs) > 0 {
		raw, _ := json.Marshal(queued.NodeErrs)
		detail := readSnippet(bytes.NewReader(raw))
		lower := strings.ToLower(detail)
		switch {
		case strings.Contains(lower, "ipadapter"):
			return nil, apperr.New("COMFY_DEPENDENCY", "参考图依赖未安装").
				WithDetail(detail + "\n在「设置 → 本地 ComfyUI」点「一键安装依赖」。")
		case strings.Contains(lower, "sd_xl_base_1.0") || strings.Contains(lower, "ckpt_name"):
			return nil, apperr.New("COMFY_DEPENDENCY", "内置 SDXL 模型未安装").
				WithDetail(detail + "\n在「设置 → 本地 ComfyUI」点「一键安装依赖」。")
		}
		return nil, apperr.New("PROVIDER_WORKFLOW", "ComfyUI 工作流节点报错").WithDetail(detail)
	}

	// WebSocket 只负责播报进度；提示可能在连接前就执行完（或已经出错），
	// 此时 WS 不会收到 execution_success。把它放在后台跑，真正的完成与
	// 错误都交给 /history 轮询，否则会一直卡在“提交工作流”。
	go c.watchProgress(ctx, queued.PromptID, report)

	entry, err := c.wait(ctx, queued.PromptID, report, builtinSDXLSource(c.workflow, req))
	if err != nil {
		if ctx.Err() != nil {
			// 本地取消只断开 HTTP；ComfyUI 那边还在排队或占着 GPU。
			// 不清理的话，下一个任务会一直看起来“在排队”。
			c.cancelServerPrompts(queued.PromptID)
		}
		return nil, err
	}

	// 只有产品内置的普通 SDXL 生成启用双输出协议；旧工作流继续
	// 使用 collectComfyImages，不能把任意 SaveImage 猜成原图。
	if builtinSDXLSource(c.workflow, req) {
		pairs, err := collectComfyImagePairs(workflow, entry, req.Count)
		if err != nil {
			return nil, err
		}
		out := make([]GeneratedImage, 0, len(pairs))
		for _, pair := range pairs {
			data, err := c.download(ctx, pair.result)
			if err != nil {
				return nil, err
			}
			source, err := c.downloadSource(ctx, pair.source)
			if err != nil {
				return nil, err
			}
			out = append(out, GeneratedImage{Data: data, Format: "png", SourceData: source, SourceNode: pair.sourceNode})
		}
		report(95, "下载结果")
		return out, nil
	}
	images := collectComfyImages(entry)
	if len(images) == 0 {
		return nil, apperr.New("PROVIDER_ERROR", "ComfyUI 完成任务但没有输出图片")
	}
	out := make([]GeneratedImage, 0, len(images))
	for _, image := range images {
		if len(out) >= req.Count {
			break
		}
		data, err := c.download(ctx, image)
		if err != nil {
			return nil, err
		}
		out = append(out, GeneratedImage{Data: data, Format: "png"})
	}
	report(95, "下载结果")
	return out, nil
}

// bypassHires 去掉放大与二次采样节点，让解码直接使用第一段采样的
// 结果。只处理 SD1.5 内置包那种「LatentUpscale(14) → KSampler(15) →
// VAEDecode(8)」结构；别的图（例如只有一次采样的 Z-Image）原样返回，
// 免得按节点编号误伤。
func bypassHires(graph map[string]any) {
	upscale, ok := graph["14"].(map[string]any)
	if !ok || classOf(upscale) != "LatentUpscale" || !strings.Contains(nodeTitle(upscale), "UPSCALE") {
		return
	}
	second, ok := graph["15"].(map[string]any)
	if !ok || classOf(second) != "KSampler" || !linksTo(second, "latent_image", "14") {
		return
	}
	decode, ok := graph["8"].(map[string]any)
	if !ok || classOf(decode) != "VAEDecode" || !linksTo(decode, "samples", "15") {
		return
	}
	upscaleInputs, _ := upscale["inputs"].(map[string]any)
	first, _ := upscaleInputs["samples"].([]any)
	if len(first) != 2 {
		return
	}
	// 解码节点改接第一段采样；放大与二次采样整段移除，避免留下
	// 悬空引用（ComfyUI 会因此拒绝整个工作流）。
	decodeInputs, _ := decode["inputs"].(map[string]any)
	decodeInputs["samples"] = []any{first[0], first[1]}
	delete(graph, "14")
	delete(graph, "15")
	// 没有降采样节点时，输出节点原本接的是二次采样，要改接解码。
	if save, ok := graph["9"].(map[string]any); ok && classOf(save) == "SaveImage" && linksTo(save, "images", "15") {
		inputs, _ := save["inputs"].(map[string]any)
		inputs["images"] = []any{"8", 0}
	}
}

func classOf(node map[string]any) string {
	class, _ := node["class_type"].(string)
	return class
}

// isLoraLoaderClass 报告是否为原生 LoRA 加载器（而不是 Power
// Lora Loader 这类第三方节点）。
func isLoraLoaderClass(class string) bool {
	return class == "LoraLoader" || class == "LoraLoaderModelOnly"
}

// linksTo 报告某个输入是否接自指定节点 id。
func linksTo(node map[string]any, input string, id string) bool {
	inputs, _ := node["inputs"].(map[string]any)
	link, _ := inputs[input].([]any)
	if len(link) != 2 {
		return false
	}
	from, _ := link[0].(string)
	return from == id
}

// cancelServerPrompts 清理 ComfyUI 上属于本客户端的任务：排队中的
// 直接删掉；正在执行的请求中断。取消只断开本地 HTTP 的话，旧任务
// 仍会占着 ComfyUI 队列和 GPU，下一个任务就会一直“在排队”。
// 这里用独立的短超时，不能再用已经取消的任务 ctx。
func (c *comfy) cancelServerPrompts(promptID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	body, err := c.request(ctx, http.MethodGet, c.base+"/queue", nil)
	if err != nil {
		return
	}
	var queue struct {
		Running [][]json.RawMessage `json:"queue_running"`
		Pending [][]json.RawMessage `json:"queue_pending"`
	}
	if err := json.Unmarshal(body, &queue); err != nil {
		return
	}
	// 先删排队中的：带本应用 client_id 的，外加已知的 prompt id
	// （有些版本的 extra_data 不带 client_id）。
	seen := map[string]bool{}
	ids := make([]string, 0, 2)
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, entry := range queue.Pending {
		if id, ours := queueEntry(entry); ours {
			add(id)
		}
	}
	add(promptID)
	if len(ids) > 0 {
		payload, _ := json.Marshal(map[string]any{"delete": ids})
		_, _ = c.request(ctx, http.MethodPost, c.base+"/queue", payload)
	}
	// 再中断正在执行的那一个：只认本应用发起的，避免误伤别的客户端。
	for _, entry := range queue.Running {
		id, ours := queueEntry(entry)
		if !ours || (promptID != "" && id != promptID) {
			continue
		}
		_, _ = c.request(ctx, http.MethodPost, c.base+"/interrupt", []byte("{}"))
		return
	}
}

// queueEntry 解析 /queue 的一行：[序号, promptId, prompt, extra_data, ...]。
func queueEntry(entry []json.RawMessage) (id string, ours bool) {
	if len(entry) > 1 {
		_ = json.Unmarshal(entry[1], &id)
	}
	if len(entry) > 3 {
		var extra struct {
			ClientID string `json:"client_id"`
		}
		if json.Unmarshal(entry[3], &extra) == nil {
			ours = extra.ClientID == comfyClientID
		}
	}
	return id, ours
}

// watchProgress 通过 ComfyUI 的 /ws 读取生成进度：progress 事件给
// 百分比，execution_success 表示完成。任何失败都返回 false，由调用方
// 退回 HTTP 轮询。
func (c *comfy) watchProgress(ctx context.Context, promptID string, report ProgressFunc) bool {
	endpoint := strings.Replace(strings.Replace(c.base, "http://", "ws://", 1), "https://", "wss://", 1)
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint+"/ws?clientId="+comfyClientID, nil)
	if err != nil {
		return false
	}
	defer conn.Close()
	for {
		var message struct {
			Type string `json:"type"`
			Data struct {
				Value    int    `json:"value"`
				Max      int    `json:"max"`
				PromptID string `json:"prompt_id"`
			} `json:"data"`
		}
		if err := conn.ReadJSON(&message); err != nil {
			return false
		}
		switch message.Type {
		case "progress":
			if message.Data.PromptID != "" && message.Data.PromptID != promptID {
				continue
			}
			if message.Data.Max > 0 && report != nil {
				report(20+70*message.Data.Value/message.Data.Max, "ComfyUI 正在生成")
			}
		case "execution_success":
			if message.Data.PromptID == promptID {
				if report != nil {
					report(90, "生成完成")
				}
				return true
			}
		case "execution_error", "execution_interrupted":
			// 交给 /history 轮询返回具体错误，这里只退出。
			return false
		}
	}
}

func (c *comfy) request(ctx context.Context, method, target string, body []byte) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "ComfyUI 请求无效", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法连接 ComfyUI", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "读取 ComfyUI 响应失败", err)
	}
	if resp.StatusCode >= 400 {
		code := "PROVIDER_ERROR"
		if resp.StatusCode >= 400 && resp.StatusCode < 500 {
			code = "PROVIDER_WORKFLOW"
		}
		return nil, apperr.New(code, "ComfyUI 拒绝了请求").
			WithDetail(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, readSnippet(bytes.NewReader(raw))))
	}
	return raw, nil
}

func (c *comfy) wait(ctx context.Context, promptID string, report ProgressFunc, strictOutputs bool) (comfyHistoryEntry, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	started := time.Now()
	target := c.base + "/history/" + url.PathEscape(promptID)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			if ctx.Err() == context.DeadlineExceeded {
				return comfyHistoryEntry{}, apperr.New("PROVIDER_TIMEOUT", "ComfyUI 生成超时（10 分钟）")
			}
			return comfyHistoryEntry{}, ctx.Err()
		case <-ticker.C:
		}
		body, err := c.request(ctx, http.MethodGet, target, nil)
		if err != nil {
			return comfyHistoryEntry{}, err
		}
		var history map[string]comfyHistoryEntry
		if err := json.Unmarshal(body, &history); err != nil {
			continue
		}
		entry, ok := history[promptID]
		if !ok {
			elapsed := time.Since(started)
			percent := 20 + int(elapsed.Minutes()*6)
			if percent > 85 {
				percent = 85
			}
			report(percent, "ComfyUI 正在生成")
			continue
		}
		if entry.Status.StatusStr == "error" {
			return comfyHistoryEntry{}, apperr.New("PROVIDER_ERROR", "ComfyUI 执行工作流失败")
		}
		if entry.Status.Completed || entry.Status.StatusStr == "success" {
			if len(entry.Outputs) == 0 && !strictOutputs {
				continue
			}
			return entry, nil
		}
		report(85, "ComfyUI 正在生成")
	}
}

const (
	comfyResultTitle = "PIXELBENCH_RESULT"
	comfySourceTitle = "PIXELBENCH_SOURCE"
)

// builtinSDXLSource 严格限定内置模板；地图（包括拼接/扩图）、局部
// 重绘和自定义工作流不新增输出或下载。空 Mode 是直接调用的普通生成。
func builtinSDXLSource(raw string, req JobRequest) bool {
	return strings.TrimSpace(raw) == strings.TrimSpace(sdxlWorkflow) &&
		(req.Mode == "" || req.Mode == JobModeGenerate) &&
		strings.TrimSpace(req.MapID) == "" && strings.TrimSpace(req.MapPurpose) == "" &&
		strings.TrimSpace(req.StitchWorkspaceID) == "" && strings.TrimSpace(req.StitchBlockID) == ""
}

type comfyImagePair struct {
	result     comfyImage
	source     comfyImage
	sourceNode string
}

// collectComfyImagePairs 按提交图的显式角色找历史输出，再按各角色
// images 数组的批次序号配对。禁止依赖节点编号、遍历顺序或图片尺寸；
// 其他预览/输出节点不参与候选数量，也不下载。
func collectComfyImagePairs(workflow []byte, entry comfyHistoryEntry, count int) ([]comfyImagePair, error) {
	var graph map[string]any
	if err := json.Unmarshal(workflow, &graph); err != nil {
		return nil, apperr.Wrap("PROVIDER_WORKFLOW", "无法读取双输出工作流", err)
	}
	roles := map[string]string{}
	for id, raw := range graph {
		node, ok := raw.(map[string]any)
		if !ok || classOf(node) != "SaveImage" {
			continue
		}
		title := nodeTitle(node)
		if title != comfyResultTitle && title != comfySourceTitle {
			continue
		}
		if roles[title] != "" {
			return nil, apperr.New("PROVIDER_WORKFLOW", "双输出工作流角色重复").WithDetail(title)
		}
		roles[title] = id
	}
	resultID, sourceID := roles[comfyResultTitle], roles[comfySourceTitle]
	if resultID == "" || sourceID == "" {
		return nil, apperr.New("PROVIDER_WORKFLOW", "双输出工作流缺少成品或原图角色")
	}
	results, sources := entry.Outputs[resultID].Images, entry.Outputs[sourceID].Images
	if len(results) == 0 || len(sources) == 0 {
		return nil, apperr.New("PROVIDER_ERROR", "ComfyUI 双输出缺少成品或原图")
	}
	if len(results) != len(sources) || len(results) != count {
		return nil, apperr.New("PROVIDER_ERROR", "ComfyUI 成品与原图数量不匹配").
			WithDetail(fmt.Sprintf("成品 %d，原图 %d，请求 %d", len(results), len(sources), count))
	}
	out := make([]comfyImagePair, 0, len(results))
	for i := range results {
		// 不过滤后再配对，否则无效的数组成员会让批次错位。
		for _, image := range []comfyImage{results[i], sources[i]} {
			if strings.TrimSpace(image.Filename) == "" || (image.Type != "" && image.Type != "output") {
				return nil, apperr.New("PROVIDER_ERROR", "ComfyUI 成品或原图输出无效").WithDetail(fmt.Sprintf("批次 %d", i))
			}
		}
		out = append(out, comfyImagePair{result: results[i], source: sources[i], sourceNode: sourceID})
	}
	return out, nil
}

func collectComfyImages(entry comfyHistoryEntry) []comfyImage {
	nodes := make([]string, 0, len(entry.Outputs))
	for id := range entry.Outputs {
		nodes = append(nodes, id)
	}
	sort.Strings(nodes)
	out := []comfyImage{}
	for _, id := range nodes {
		for _, image := range entry.Outputs[id].Images {
			if image.Filename == "" {
				continue
			}
			if image.Type != "" && image.Type != "output" {
				continue
			}
			out = append(out, image)
		}
	}
	return out
}

func (c *comfy) download(ctx context.Context, image comfyImage) ([]byte, error) {
	return c.downloadWithLimit(ctx, image, 32<<20)
}

func (c *comfy) downloadSource(ctx context.Context, image comfyImage) ([]byte, error) {
	// 多读一个字节，以免静默截掉 PNG 尾部元数据后仍被当成完整原图。
	data, err := c.downloadWithLimit(ctx, image, maxSourceBytes+1)
	if err != nil {
		return nil, err
	}
	if len(data) > maxSourceBytes {
		return nil, apperr.New("PROVIDER_ERROR", "生成原图文件过大")
	}
	return data, nil
}

func (c *comfy) downloadWithLimit(ctx context.Context, image comfyImage, limit int64) ([]byte, error) {
	query := url.Values{}
	query.Set("filename", image.Filename)
	if image.Subfolder != "" {
		query.Set("subfolder", image.Subfolder)
	}
	if image.Type != "" {
		query.Set("type", image.Type)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/view?"+query.Encode(), nil)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "ComfyUI 图片地址无效", err)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法下载 ComfyUI 结果", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, apperr.New("PROVIDER_ERROR", "无法下载 ComfyUI 结果").
			WithDetail(fmt.Sprintf("HTTP %d", resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "读取 ComfyUI 结果失败", err)
	}
	return data, nil
}

// setWorkflowImage 填充节点实际使用的图像字段。
func setWorkflowImage(inputs map[string]any, name string) {
	if _, ok := inputs["image"]; ok {
		inputs["image"] = name
		return
	}
	if _, ok := inputs["filename"]; ok {
		inputs["filename"] = name
		return
	}
	inputs["image"] = name
}

type uploadedInpaint struct {
	image string
	mask  string
}

// uploadReferenceImage 解码并上传参考图；解码前先做字节与像素预算校验。
func (c *comfy) uploadReferenceImage(ctx context.Context, dataURL string) (string, error) {
	data, err := decodeReferenceImage(dataURL)
	if err != nil {
		return "", err
	}
	return c.uploadImage(ctx, "pixelbench-reference.png", data)
}

// uploadInpaintImages 把原图与蒙版上传到 ComfyUI 的 input 目录。
func (c *comfy) uploadInpaintImages(ctx context.Context, req JobRequest) (uploadedInpaint, error) {
	base, err := decodeImageDataURL(req.BaseImage)
	if err != nil {
		return uploadedInpaint{}, err
	}
	rawMask, err := decodeImageDataURL(req.Mask)
	if err != nil {
		return uploadedInpaint{}, err
	}
	mask, err := maskForComfy(rawMask)
	if err != nil {
		return uploadedInpaint{}, err
	}
	image, err := c.uploadImage(ctx, "pixelbench-base.png", base)
	if err != nil {
		return uploadedInpaint{}, err
	}
	maskName, err := c.uploadImage(ctx, "pixelbench-mask.png", mask)
	if err != nil {
		return uploadedInpaint{}, err
	}
	return uploadedInpaint{image: image, mask: maskName}, nil
}

func (c *comfy) uploadImage(ctx context.Context, filename string, data []byte) (string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("image", filename)
	if err != nil {
		return "", apperr.Wrap("PROVIDER_ERROR", "无法组装上传请求", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", apperr.Wrap("PROVIDER_ERROR", "无法组装上传请求", err)
	}
	_ = writer.WriteField("type", "input")
	_ = writer.WriteField("overwrite", "true")
	if err := writer.Close(); err != nil {
		return "", apperr.Wrap("PROVIDER_ERROR", "无法组装上传请求", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/upload/image", &body)
	if err != nil {
		return "", apperr.Wrap("PROVIDER_UNAVAILABLE", "ComfyUI 地址无效", err)
	}
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	resp, err := c.client.Do(httpReq)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", apperr.Wrap("PROVIDER_UNAVAILABLE", "无法上传图片到 ComfyUI", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", apperr.Wrap("PROVIDER_ERROR", "读取 ComfyUI 上传响应失败", err)
	}
	if resp.StatusCode >= 400 {
		return "", apperr.New("PROVIDER_WORKFLOW", "ComfyUI 拒绝上传图片").
			WithDetail(fmt.Sprintf("HTTP %d: %s", resp.StatusCode, readSnippet(bytes.NewReader(raw))))
	}
	var out struct {
		Name      string `json:"name"`
		Subfolder string `json:"subfolder"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Name == "" {
		return "", apperr.New("PROVIDER_ERROR", "ComfyUI 没有返回上传文件名").
			WithDetail(readSnippet(bytes.NewReader(raw)))
	}
	if out.Subfolder != "" {
		return out.Subfolder + "/" + out.Name, nil
	}
	return out.Name, nil
}

// rewriteWorkflow 把请求注入工作流。带有 `_meta.title` 且包含
// PROMPT / NEGATIVE / SEED / SIZE / CHECKPOINT / LORA 标记的节点会被改写；
// 没有配置 LoRA 的 LORA 节点会被移除并重新接线。
// 没有 PROMPT 标记时回退到标准的 SD 节点类。
func rewriteWorkflow(raw string, req JobRequest, bindings *ProfileBindings) ([]byte, error) {
	var parsed map[string]any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&parsed); err != nil {
		return nil, apperr.Wrap("PROVIDER_WORKFLOW", "工作流不是有效的 JSON", err)
	}
	graph := parsed
	if inner, ok := parsed["prompt"].(map[string]any); ok {
		graph = inner
	}
	if len(graph) == 0 {
		return nil, apperr.New("PROVIDER_WORKFLOW", "工作流是空的")
	}
	// 内置模板共享给地图/局部重绘，但这些链路维持原来的单输出。
	// 必须在提交前移除旁路，而不是下载时忽略，避免额外保存原图。
	if strings.TrimSpace(raw) == strings.TrimSpace(sdxlWorkflow) && !builtinSDXLSource(raw, req) {
		for id, value := range graph {
			if node, ok := value.(map[string]any); ok && classOf(node) == "SaveImage" && nodeTitle(node) == comfySourceTitle {
				delete(graph, id)
			}
		}
	}
	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano() % 1_000_000_000
		if seed < 0 {
			seed = -seed
		}
	}
	// SDXL 在 1024 原生分辨率下质量最好：先按 1024 采样，再由
	// DOWNSCALE 缩放到用户请求的素材尺寸；SD1.5 包带 LatentUpscale
	// 二次采样，保持原来的请求尺寸。
	hasDownscale := false
	hasLatentUpscale := false
	for _, nodeAny := range graph {
		node, ok := nodeAny.(map[string]any)
		if !ok {
			continue
		}
		if strings.Contains(nodeTitle(node), "DOWNSCALE") {
			hasDownscale = true
		}
		if classOf(node) == "LatentUpscale" {
			hasLatentUpscale = true
		}
	}
	sdxlGraph := hasDownscale && !hasLatentUpscale
	promptSet := false
	imageSet := false
	maskSet := false
	for _, nodeAny := range graph {
		node, ok := nodeAny.(map[string]any)
		if !ok {
			continue
		}
		inputs, ok := node["inputs"].(map[string]any)
		if !ok {
			continue
		}
		title := nodeTitle(node)
		class := classOf(node)
		switch {
		case strings.Contains(title, "NEGATIVE"):
			inputs["text"] = req.NegativePrompt
		case strings.Contains(title, "PROMPT"):
			inputs["text"] = req.Prompt
			promptSet = true
		case strings.Contains(title, "SEED"):
			// 有些工作流把种子放在 PrimitiveInt 里再连到采样器。
			if class == "PrimitiveInt" {
				inputs["value"] = seed
				break
			}
			inputs["seed"] = seed
		case strings.Contains(title, "MASK"):
			if req.Mode == JobModeInpaint && req.MaskName != "" {
				setWorkflowImage(inputs, req.MaskName)
				maskSet = true
			}
		case strings.Contains(title, "IMAGE"):
			if req.Mode == JobModeInpaint && req.ImageName != "" {
				setWorkflowImage(inputs, req.ImageName)
				imageSet = true
			}
		case strings.Contains(title, "DOWNSCALE"):
			inputs["width"] = req.Width
			inputs["height"] = req.Height
		case strings.Contains(title, "UPSCALE"):
			inputs["width"] = req.Width * 3 / 2
			inputs["height"] = req.Height * 3 / 2
		case strings.Contains(title, "SIZE"):
			width, height := req.Width, req.Height
			if sdxlGraph {
				// SDXL 按 1024 原生画布采样，再缩到请求尺寸。
				width, height = 1024, 1024
			}
			inputs["width"] = width
			inputs["height"] = height
			inputs["batch_size"] = req.Count
		case strings.Contains(title, "WIDTH"):
			inputs["width"] = req.Width
		case strings.Contains(title, "HEIGHT"):
			inputs["height"] = req.Height
		}
	}
	dropEmptyLora(graph)
	// 512 以内是 SD1.5 的原生尺寸：单次采样就够，跳过放大与二次采样，
	// 省一半时间。局部重绘也永远跳过：第二遍 hi-res 会对整张 latent
	// 再去噪，把蒙版外的原图也改掉。参考图是正常文生图，不跳过 hi-res。
	if req.Mode == JobModeInpaint || (req.Width <= 512 && req.Height <= 512) {
		bypassHires(graph)
	}
	if req.Mode == JobModeInpaint {
		if !imageSet || !maskSet {
			return nil, apperr.New("PROVIDER_WORKFLOW", "当前 ComfyUI 工作流不支持局部重绘").
				WithDetail("需要在工作流里准备图像输入节点（标题含 IMAGE）与蒙版节点（标题含 MASK），后端会自动填入上传的原图和蒙版。")
		}
		if err := wireInpaintGraph(graph); err != nil {
			return nil, err
		}
	}
	if !promptSet {
		if err := rewriteByClass(graph, req, seed); err != nil {
			return nil, err
		}
	}
	out, err := json.Marshal(graph)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_WORKFLOW", "无法序列化工作流", err)
	}
	return out, nil
}

// applyReferenceGraph 把产品固定的 SDXL IP-Adapter 链路接入工作流。
// 使用固定模型文件，不读取 ComfyUI 的模型清单。
func (c *comfy) applyReferenceGraph(workflow []byte, req JobRequest) ([]byte, error) {
	var graph map[string]any
	if err := json.Unmarshal(workflow, &graph); err != nil {
		return nil, apperr.Wrap("PROVIDER_WORKFLOW", "工作流不是有效的 JSON", err)
	}
	models := ipAdapterModels{ipadapter: sdxlReferenceAdapter, clipVision: referenceVision}
	if err := wireReferenceGraph(graph, req, models); err != nil {
		return nil, err
	}
	return json.Marshal(graph)
}

// wireInpaintGraph 把上传的原图与蒙版接到采样器上：补一个 VAE 编码
// 节点，让 KSampler 从原图的潜空间出发，并在蒙版范围内完全重绘。
// 内置工作流自带 IMAGE / MASK 两个 LoadImage 节点，因此局部重绘
// 不需要用户自己拼图。
func wireInpaintGraph(graph map[string]any) error {
	byTitle := map[string]string{}
	for id, raw := range graph {
		node, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		meta, _ := node["_meta"].(map[string]any)
		title, _ := meta["title"].(string)
		if title != "" {
			byTitle[title] = id
		}
	}
	checkpointID, hasCheckpoint := byTitle["CHECKPOINT"]
	vaeID, hasVae := byTitle["VAE"]
	samplerID, hasSampler := byTitle["SEED"]
	// 工作流自己已经接好图像链路时无需补接；只有缺少 VAE 来源
	// 或采样器才跳过。Z-Image 没有 checkpoint，用 VAELoader 的 VAE。
	if (!hasCheckpoint && !hasVae) || !hasSampler {
		return nil
	}
	sampler, ok := graph[samplerID].(map[string]any)
	if !ok || (classOf(sampler) != "KSampler" && classOf(sampler) != "KSamplerAdvanced") {
		return nil
	}
	imageID, imageOK := byTitle["IMAGE"]
	maskID, maskOK := byTitle["MASK"]
	if !imageOK || !maskOK {
		return apperr.New("PROVIDER_WORKFLOW", "工作流缺少 IMAGE / MASK 节点").
			WithDetail("用标题为 IMAGE 与 MASK 的 LoadImage 节点接收原图与蒙版。")
	}
	inputs, _ := sampler["inputs"].(map[string]any)
	if inputs == nil {
		inputs = map[string]any{}
		sampler["inputs"] = inputs
	}
	// CheckpointLoaderSimple 的 VAE 在输出 2；VAELoader 只有一个输出。
	vaeSource := []any{checkpointID, 2}
	if !hasCheckpoint {
		vaeSource = []any{vaeID, 0}
	}
	// 采样器原本接的是空白潜空间，改成接带蒙版的 VAE 编码结果。
	// VAEEncodeForInpaint 的输入是 pixels（原图）、mask、vae 与
	// grow_mask_by；没有 latent_image 这个字段。
	graph["20"] = map[string]any{
		"class_type": "VAEEncodeForInpaint",
		"inputs": map[string]any{
			"pixels":       []any{imageID, 0},
			"vae":          vaeSource,
			"mask":         []any{maskID, 1},
			"grow_mask_by": 6,
		},
	}
	inputs["latent_image"] = []any{"20", 0}
	inputs["denoise"] = float64(1)
	return nil
}

func rewriteByClass(graph map[string]any, req JobRequest, seed int64) error {
	ids := make([]string, 0, len(graph))
	for id := range graph {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	textNodes := []map[string]any{}
	for _, id := range ids {
		node, ok := graph[id].(map[string]any)
		if !ok {
			continue
		}
		class, _ := node["class_type"].(string)
		inputs, _ := node["inputs"].(map[string]any)
		if inputs == nil {
			continue
		}
		switch class {
		case "CLIPTextEncode":
			textNodes = append(textNodes, inputs)
		case "KSampler", "KSamplerAdvanced":
			if _, ok := inputs["seed"]; ok {
				inputs["seed"] = seed
			}
			if _, ok := inputs["noise_seed"]; ok {
				inputs["noise_seed"] = seed
			}
		case "EmptyLatentImage", "EmptySD3LatentImage":
			inputs["width"] = req.Width
			inputs["height"] = req.Height
			inputs["batch_size"] = req.Count
		}
	}
	if len(textNodes) == 0 {
		return apperr.New("PROVIDER_WORKFLOW", "工作流里找不到提示词节点").
			WithDetail("给节点加上 _meta.title = PROMPT 即可指定")
	}
	textNodes[0]["text"] = req.Prompt
	if len(textNodes) > 1 && req.NegativePrompt != "" {
		textNodes[1]["text"] = req.NegativePrompt
	}
	return nil
}

var _ Provider = (*comfy)(nil)
