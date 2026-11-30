package generate

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pixelbench/internal/apperr"
)

type openAI struct {
	base      string
	model     string
	editModel string
	editBase  string
	editKey   string
	editErr   error
	size      string
	key       string
	client    *http.Client
	// 从设置中解析出的文本接口；可能与图像共用地址和密钥。
	textBase  string
	textModel string
	textKey   string
	textErr   error
}

func newOpenAI(settings Settings) (*openAI, error) {
	base, err := validateHTTPURL(settings.OpenAI.BaseURL, "OpenAI 兼容接口")
	if err != nil {
		return nil, err
	}
	key, err := settings.APIKey()
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(settings.OpenAI.Model)
	if model == "" {
		model = "gpt-image-1"
	}
	editModel := strings.TrimSpace(settings.OpenAI.EditModel)
	if editModel == "" {
		editModel = model
	}
	size := strings.TrimSpace(settings.OpenAI.Size)
	if size == "" {
		size = "1024x1024"
	}
	o := &openAI{
		base:      base,
		model:     model,
		editModel: editModel,
		editBase:  settings.EditBaseURL(),
		size:      size,
		key:       key,
		client:    httpClient(10 * time.Minute),
		textModel: strings.TrimSpace(settings.OpenAI.TextModel),
	}
	if settings.EditProviderMode() == EditProviderOwn && o.editBase == "" {
		o.editErr = apperr.New("PROVIDER_AUTH", "图像编辑接口还没填地址，请填写独立接口地址或改用沿用图像接口")
	} else {
		o.editBase, o.editErr = validateHTTPURL(o.editBase, "图像编辑接口")
	}
	if o.editErr == nil {
		o.editKey, o.editErr = settings.EditKey()
	}
	if o.editErr == nil && strings.TrimSpace(o.editKey) == "" {
		o.editErr = apperr.New("PROVIDER_AUTH", "图像编辑接口还没有 API Key，请填写对应密钥或改用沿用图像接口")
	}
	if o.textModel == "" {
		o.textModel = "gpt-4o-mini"
	}
	o.textBase, o.textKey, o.textErr = settings.TextBaseURL(), "", nil
	if o.textBase != "" {
		o.textBase, o.textErr = validateHTTPURL(o.textBase, "文本接口")
	}
	if settings.TextProviderMode() == TextProviderOwn && o.textBase == "" && o.textErr == nil {
		o.textErr = apperr.New("PROVIDER_AUTH", "文本接口还没填地址")
	}
	if o.textErr == nil {
		o.textKey, o.textErr = settings.TextKey()
	}
	if o.textErr == nil && strings.TrimSpace(o.textKey) == "" {
		o.textErr = apperr.New("PROVIDER_AUTH", "文本接口还没有 API Key")
	}
	return o, nil
}

func (o *openAI) ID() string { return ProviderOpenAI }

func (o *openAI) requireKey() error {
	if strings.TrimSpace(o.key) == "" {
		return apperr.New("PROVIDER_AUTH", "请先在设置里填写 OpenAI 兼容接口的 API Key")
	}
	return nil
}

func (o *openAI) do(ctx context.Context, method, target string, body []byte) ([]byte, error) {
	if err := o.requireKey(); err != nil {
		return nil, err
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "接口地址无效", err)
	}
	req.Header.Set("Authorization", "Bearer "+o.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return o.send(ctx, req)
}

// send 执行一个已准备好的请求，并把 API 错误转换为可读的错误。
func (o *openAI) send(ctx context.Context, req *http.Request) ([]byte, error) {
	resp, err := o.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法连接图像接口", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "读取接口响应失败", err)
	}
	if resp.StatusCode >= 400 {
		message, code := parseAPIError(raw)
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, apperr.New("PROVIDER_AUTH", "API Key 无效或没有权限").WithDetail(message)
		}
		if message == "" {
			message = readSnippet(bytes.NewReader(raw))
		}
		detail := fmt.Sprintf("HTTP %d %s: %s", resp.StatusCode, code, message)
		lower := strings.ToLower(message)
		if strings.Contains(lower, "mask") && strings.Contains(lower, "support") {
			if o.model != "" {
				detail = fmt.Sprintf("图像模型「%s」不支持蒙版编辑。\n%s", o.model, detail)
			}
			detail += "\n请换用支持 /images/edits 的图像模型（例如 gpt-image 系列），或改用 ComfyUI 局部重绘工作流。"
			return nil, apperr.New("PROVIDER_EDITS_UNSUPPORTED", "当前图像模型不支持蒙版编辑").WithDetail(detail)
		}
		if isModelNotFound(code, message) {
			if ids, listErr := o.modelIDs(ctx); listErr == nil && len(ids) > 0 {
				detail += "\n该账户目前可用的模型：" + sampleModels(ids, 12)
			}
			detail += "\n若模型确实存在，多在模型名后带线路号：把模型写成 模型名@线路号，例如 gemini-4-argon@156。"
			return nil, apperr.New("PROVIDER_MODEL", "该模型在当前分组下没有可用渠道").WithDetail(detail)
		}
		if resp.StatusCode == 404 || resp.StatusCode == 400 || resp.StatusCode == 405 {
			detail += "\n若该服务商不支持 /images/edits，请改用 ComfyUI 局部重绘工作流。"
		}
		return nil, apperr.New("PROVIDER_ERROR", "图像接口返回错误").WithDetail(detail)
	}
	return raw, nil
}

// inpaint 把原图与蒙版发送到 OpenAI 兼容的编辑接口。
func (o *openAI) inpaint(
	ctx context.Context,
	req JobRequest,
	progress ProgressFunc,
) ([]GeneratedImage, error) {
	if o.editErr != nil {
		return nil, o.editErr
	}
	if strings.TrimSpace(o.editKey) == "" {
		return nil, apperr.New("PROVIDER_AUTH", "局部重绘接口还没有 API Key")
	}
	base, err := decodeImageDataURL(req.BaseImage)
	if err != nil {
		return nil, err
	}
	baseImg, err := decodeNRGBA(base)
	if err != nil {
		return nil, err
	}
	rawMask, err := decodeImageDataURL(req.Mask)
	if err != nil {
		return nil, err
	}
	strength, err := maskStrength(rawMask)
	if err != nil {
		return nil, err
	}
	// 原图与蒙版先放进模型支持的固定画布：32×32 的精灵、1024×768 的
	// 地图帧都会被多数网关判为非法尺寸。结果再裁回原始尺寸，
	// 调用方拿到的宽高保持不变。
	fit := fitForEdit(baseImg.Bounds().Dx(), baseImg.Bounds().Dy())
	canvasImage, err := encodeImagePNG(fit.placeOnCanvas(baseImg))
	if err != nil {
		return nil, err
	}
	canvasMask, err := encodeNRGBA(fit.placeMaskOnCanvas(strength))
	if err != nil {
		return nil, err
	}
	mask, err := maskForOpenAI(canvasMask)
	if err != nil {
		return nil, err
	}
	return o.postEdit(ctx, editPayload{
		image: canvasImage,
		mask:  mask,
		fit:   fit,
		req:   req,
		stage: "提交局部重绘",
		count: 1,
	}, progress)
}

// reference 把参考图发送到 OpenAI 兼容的编辑接口：只有 image，
// 没有 mask，也没有非标准的 weight 字段；n 取请求数量。
func (o *openAI) reference(
	ctx context.Context,
	req JobRequest,
	progress ProgressFunc,
) ([]GeneratedImage, error) {
	if o.editErr != nil {
		return nil, o.editErr
	}
	if strings.TrimSpace(o.editKey) == "" {
		return nil, apperr.New("PROVIDER_AUTH", "图像编辑接口还没有 API Key")
	}
	base, err := decodeReferenceImage(req.ReferenceImage)
	if err != nil {
		return nil, err
	}
	baseImg, err := decodeNRGBA(base)
	if err != nil {
		return nil, err
	}
	fit := fitForEdit(baseImg.Bounds().Dx(), baseImg.Bounds().Dy())
	canvasImage, err := encodeImagePNG(fit.placeOnCanvas(baseImg))
	if err != nil {
		return nil, err
	}
	count := req.Count
	if count < 1 {
		count = 1
	}
	return o.postEdit(ctx, editPayload{
		image:           canvasImage,
		fit:             fit,
		req:             req,
		stage:           "提交参考图编辑",
		count:           count,
		resizeToRequest: true,
	}, progress)
}

// editPayload 是 /images/edits 请求的组装参数。
type editPayload struct {
	image []byte
	mask  []byte
	fit   editFit
	req   JobRequest
	stage string
	count int
	// resizeToRequest 为 true 时把结果缩放到请求的 Width×Height；
	// 参考图模式需要，局部重绘保持原有的裁回原图尺寸行为。
	resizeToRequest bool
}

// postEdit 组装 multipart 并调用 /images/edits，再把画布结果裁回
// 请求尺寸。没有 mask 时只发送 image，不附带 mask 字段。
func (o *openAI) postEdit(ctx context.Context, payload editPayload, progress ProgressFunc) ([]GeneratedImage, error) {
	if progress != nil {
		progress(20, payload.stage)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("model", o.editModel)
	_ = writer.WriteField("prompt", payload.req.Prompt)
	_ = writer.WriteField("size", fmt.Sprintf("%dx%d", payload.fit.canvas, payload.fit.canvas))
	_ = writer.WriteField("n", strconv.Itoa(payload.count))
	imagePart, err := writer.CreateFormFile("image", "image.png")
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "无法组装编辑请求", err)
	}
	if _, err := imagePart.Write(payload.image); err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "无法组装编辑请求", err)
	}
	if payload.mask != nil {
		maskPart, err := writer.CreateFormFile("mask", "mask.png")
		if err != nil {
			return nil, apperr.Wrap("PROVIDER_ERROR", "无法组装编辑请求", err)
		}
		if _, err := maskPart.Write(payload.mask); err != nil {
			return nil, apperr.Wrap("PROVIDER_ERROR", "无法组装编辑请求", err)
		}
	}
	if err := writer.Close(); err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "无法组装编辑请求", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.editBase+"/images/edits", &body)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "接口地址无效", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+o.editKey)
	httpReq.Header.Set("Content-Type", writer.FormDataContentType())
	// 错误诊断中的 /models 查询也必须使用编辑接口，而不是图像凭据。
	edit := *o
	edit.base, edit.model, edit.key = o.editBase, o.editModel, o.editKey
	raw, err := edit.send(ctx, httpReq)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress(85, "下载编辑结果")
	}
	images, err := o.decodeImages(ctx, raw)
	if err != nil {
		return nil, err
	}
	// 把画布结果裁回原始尺寸，下游（素材、地图切片）看到的宽高不变。
	for i, item := range images {
		decoded, decodeErr := decodeNRGBA(item.Data)
		if decodeErr != nil {
			return nil, decodeErr
		}
		cropped := payload.fit.cropBack(decoded)
		// 参考图结果最终对齐到请求尺寸；缩放用最近邻保持像素硬边。
		if payload.resizeToRequest && payload.req.Width > 0 && payload.req.Height > 0 {
			cropped = resizeNearest(cropped, payload.req.Width, payload.req.Height)
		}
		data, encodeErr := encodeImagePNG(cropped)
		if encodeErr != nil {
			return nil, encodeErr
		}
		images[i] = GeneratedImage{Data: data, Format: "png"}
	}
	return images, nil
}

func parseAPIError(raw []byte) (message, code string) {
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Code    any    `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", ""
	}
	if payload.Error.Code != nil {
		code = fmt.Sprint(payload.Error.Code)
	}
	return strings.TrimSpace(payload.Error.Message), code
}

func (o *openAI) Test(ctx context.Context) (TestResult, error) {
	if err := o.requireKey(); err != nil {
		return TestResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	ids, err := o.modelIDs(ctx)
	if err != nil {
		return TestResult{}, err
	}
	result := TestResult{OK: true, Message: "图像接口已连接", Detail: o.model}
	if len(ids) > 0 && !containsModel(ids, o.model) {
		result = TestResult{
			OK:      false,
			Message: "图像接口可用，但图像模型不在可用列表中",
			Detail:  fmt.Sprintf("当前填写 %s，账户可用：%s", o.model, sampleModels(ids, 12)),
		}
	} else if len(ids) > 0 {
		result.Detail = fmt.Sprintf("%s（账户共 %d 个模型）", o.model, len(ids))
	}
	result.Text = o.testText(ctx, ids)
	return result, nil
}

// testText 检查对话接口与已配置的文本模型。当两个接口共用
// base URL 时，它会复用模型列表。
func (o *openAI) testText(ctx context.Context, sharedIDs []string) *TestResult {
	if o.textErr != nil {
		message, detail := "文本接口不可用", ""
		var app *apperr.Error
		if errors.As(o.textErr, &app) {
			message, detail = app.Message, app.Detail
		} else {
			message = o.textErr.Error()
		}
		return &TestResult{OK: false, Message: message, Detail: detail}
	}
	ids := sharedIDs
	if o.textBase != o.base {
		var err error
		ids, err = o.modelIDsAt(ctx, o.textBase, o.textKey)
		if err != nil {
			message, detail := "文本接口不可用", ""
			var app *apperr.Error
			if errors.As(err, &app) {
				message, detail = app.Message, app.Detail
			} else {
				message = err.Error()
			}
			return &TestResult{OK: false, Message: message, Detail: detail}
		}
	}
	detail := o.textModel
	if len(ids) > 0 && !containsModel(ids, o.textModel) {
		return &TestResult{
			OK:      false,
			Message: "文本模型不在该接口的可用列表中",
			Detail:  fmt.Sprintf("当前填写 %s，接口可用：%s", o.textModel, sampleModels(ids, 12)),
		}
	}
	if len(ids) > 0 {
		detail = fmt.Sprintf("%s（接口共 %d 个模型）", o.textModel, len(ids))
	}
	if o.textBase != o.base {
		detail += " · " + o.textBase
	}
	return &TestResult{OK: true, Message: "文本模型已连接", Detail: detail}
}

// modelIDs 从 /models 读取该账户的模型列表。有些代理会省略
// 该端点或返回空列表；调用方把这种情况视为“未知”。
func (o *openAI) modelIDs(ctx context.Context) ([]string, error) {
	return o.modelIDsAt(ctx, o.base, o.key)
}

func (o *openAI) modelIDsAt(ctx context.Context, base, key string) ([]string, error) {
	if strings.TrimSpace(key) == "" {
		return nil, apperr.New("PROVIDER_AUTH", "还没有填写 API Key")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/models", nil)
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "接口地址无效", err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := o.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法连接接口", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, apperr.Wrap("PROVIDER_ERROR", "读取模型列表失败", err)
	}
	if resp.StatusCode >= 400 {
		message, code := parseAPIError(raw)
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, apperr.New("PROVIDER_AUTH", "API Key 无效或没有权限").WithDetail(message)
		}
		if message == "" {
			message = readSnippet(bytes.NewReader(raw))
		}
		return nil, apperr.New("PROVIDER_ERROR", "读取模型列表失败").
			WithDetail(fmt.Sprintf("HTTP %d %s: %s", resp.StatusCode, code, message))
	}
	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		// 代理可能用非标准响应体应答 /models；把列表视为未知，
		// 而不是因此阻塞生成。
		return nil, nil
	}
	ids := make([]string, 0, len(payload.Data))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// isModelNotFound 识别 OpenAI 兼容代理（NewAPI、one-api）在模型
// 于账户分组中没有渠道时所用的措辞。
func isModelNotFound(code, message string) bool {
	text := strings.ToLower(code + " " + message)
	return strings.Contains(text, "model_not_found") ||
		strings.Contains(text, "no available channel") ||
		strings.Contains(text, "model not found") ||
		strings.Contains(text, "模型不存在") ||
		strings.Contains(text, "无可用渠道") ||
		(strings.Contains(text, "does not exist") && strings.Contains(text, "model"))
}

func containsModel(ids []string, model string) bool {
	for _, id := range ids {
		if strings.EqualFold(id, model) {
			return true
		}
	}
	return false
}

// sampleModels 优先列出支持图像的 id，使建议有参考价值，
// 而不是整页的聊天模型。
func sampleModels(ids []string, limit int) string {
	image, other := make([]string, 0, limit), make([]string, 0, limit)
	for _, id := range ids {
		lower := strings.ToLower(id)
		if strings.Contains(lower, "image") || strings.Contains(lower, "dall") ||
			strings.Contains(lower, "flux") || strings.Contains(lower, "stable") ||
			strings.Contains(lower, "seedream") || strings.Contains(lower, "qwen-image") {
			image = append(image, id)
		} else {
			other = append(other, id)
		}
	}
	ordered := append(image, other...)
	if len(ordered) > limit {
		ordered = ordered[:limit]
	}
	return strings.Join(ordered, ", ")
}

// sizeFor 把请求的尺寸映射为模型支持的宽高比。
func sizeFor(width, height int) string {
	ratio := float64(width) / float64(height)
	switch {
	case ratio >= 1.2:
		return "1536x1024"
	case ratio <= 0.83:
		return "1024x1536"
	default:
		return "1024x1024"
	}
}

func (o *openAI) Generate(
	ctx context.Context,
	req JobRequest,
	progress ProgressFunc,
) ([]GeneratedImage, error) {
	if req.Mode == JobModeInpaint {
		return o.inpaint(ctx, req, progress)
	}
	if strings.TrimSpace(req.ReferenceImage) != "" {
		return o.reference(ctx, req, progress)
	}
	report := func(percent int, stage string) {
		if progress != nil {
			progress(percent, stage)
		}
	}
	if err := o.requireKey(); err != nil {
		return nil, err
	}
	count := req.Count
	if count < 1 {
		count = 1
	}
	size := sizeFor(req.Width, req.Height)
	out := make([]GeneratedImage, 0, count)
	// 有些网关每次调用只生成一张图并拒绝 `n`，因此按需要的
	// 数量各请求一次，而不是依赖该参数。
	for index := 0; index < count; index++ {
		if count == 1 {
			report(15, "提交图像请求")
		} else {
			report(15+60*index/count, fmt.Sprintf("提交图像请求 %d/%d", index+1, count))
		}
		payload, _ := json.Marshal(o.generationPayload(req.Prompt, size))
		body, err := o.do(ctx, http.MethodPost, o.base+"/images/generations", payload)
		if err != nil {
			return nil, err
		}
		images, err := o.decodeImages(ctx, body)
		if err != nil {
			return nil, err
		}
		out = append(out, images...)
		if len(out) >= count {
			out = out[:count]
			break
		}
	}
	report(85, "下载结果")
	if len(out) == 0 {
		return nil, apperr.New("PROVIDER_ERROR", "图像接口没有返回可用图片")
	}
	return out, nil
}

// generationPayload 让请求只保留最通用的字段子集。`n` 与
// response_format 被省略，因为各家网关对它们的处理不一致，
// 而两者默认都会返回一张 base64 图片。
func (o *openAI) generationPayload(prompt, size string) map[string]any {
	return map[string]any{
		"model":  o.model,
		"prompt": prompt,
		"size":   size,
	}
}

func (o *openAI) decodeImages(ctx context.Context, body []byte) ([]GeneratedImage, error) {
	var response struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, apperr.New("PROVIDER_ERROR", "无法解析图像接口响应").
			WithDetail(readSnippet(bytes.NewReader(body)))
	}
	if len(response.Data) == 0 {
		return nil, apperr.New("PROVIDER_ERROR", "图像接口没有返回结果")
	}
	out := make([]GeneratedImage, 0, len(response.Data))
	for _, item := range response.Data {
		if item.B64JSON != "" {
			data, err := base64.StdEncoding.DecodeString(item.B64JSON)
			if err != nil {
				return nil, apperr.Wrap("PROVIDER_ERROR", "图像数据损坏", err)
			}
			out = append(out, GeneratedImage{Data: data, Format: "png"})
			continue
		}
		if item.URL != "" {
			dlReq, err := http.NewRequestWithContext(ctx, http.MethodGet, item.URL, nil)
			if err != nil {
				return nil, apperr.Wrap("PROVIDER_ERROR", "结果地址无效", err)
			}
			resp, err := o.client.Do(dlReq)
			if err != nil {
				return nil, apperr.Wrap("PROVIDER_UNAVAILABLE", "无法下载生成结果", err)
			}
			data, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
			resp.Body.Close()
			if readErr != nil {
				return nil, apperr.Wrap("PROVIDER_ERROR", "读取生成结果失败", readErr)
			}
			out = append(out, GeneratedImage{Data: data, Format: "png"})
		}
	}
	return out, nil
}

var _ Provider = (*openAI)(nil)
