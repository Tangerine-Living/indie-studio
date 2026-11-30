package generate

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"sort"
	"strconv"
	"strings"

	"pixelbench/internal/apperr"
)

// 参考图模式的解码预算：先读 PNG 头部校验尺寸，再做完整解码，
// 避免把超大图片整张读进内存。这些上限与前端的提交限制一致。
const (
	maxReferenceBytes  = 12 << 20
	maxReferenceSide   = 8192
	maxReferencePixels = 16 << 20
)

// decodeReferenceImage 解析参考图的 PNG data URL，并在完整解码前
// 校验字节与像素上限。错误码为 INVALID_REFERENCE，不会与局部重绘
// 的 INVALID_INPAINT 混淆。
func decodeReferenceImage(raw string) ([]byte, error) {
	data, err := decodeImageDataURL(raw)
	if err != nil {
		return nil, apperr.New("INVALID_REFERENCE", "参考图数据无效").WithDetail(err.Error())
	}
	if len(data) > maxReferenceBytes {
		return nil, apperr.New("INVALID_REFERENCE", "参考图文件过大")
	}
	// 先读头部，拒绝超边长或超像素总量的图片，再做完整解码。
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, apperr.Wrap("INVALID_REFERENCE", "参考图不是有效的 PNG", err)
	}
	if err := checkReferenceBounds(cfg.Width, cfg.Height); err != nil {
		return nil, err
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return nil, apperr.Wrap("INVALID_REFERENCE", "参考图无法解码", err)
	}
	return data, nil
}

// checkReferenceBounds 在完整解码前校验参考图尺寸：边长不超过
// 8192、像素总量不超过 16M。
func checkReferenceBounds(width, height int) error {
	if width < 1 || height < 1 {
		return apperr.New("INVALID_REFERENCE", "参考图尺寸无效")
	}
	if width > maxReferenceSide || height > maxReferenceSide {
		return apperr.New("INVALID_REFERENCE", "参考图边长超出限制")
	}
	if int64(width)*int64(height) > maxReferencePixels {
		return apperr.New("INVALID_REFERENCE", "参考图像素总量超出限制")
	}
	return nil
}

// nextNodeID 返回一个未被占用的整数节点 id，从 20 起找。
func nextNodeID(graph map[string]any) string {
	for i := 20; ; i++ {
		id := strconv.Itoa(i)
		if _, ok := graph[id]; !ok {
			return id
		}
	}
}

// sortedNodeIDs 返回按字符串排序的节点 id，保证挑选结果稳定。
func sortedNodeIDs(graph map[string]any) []string {
	ids := make([]string, 0, len(graph))
	for id := range graph {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// nodeInputs 返回节点的 inputs，缺失时补一个空 map。
func nodeInputs(node map[string]any) map[string]any {
	inputs, _ := node["inputs"].(map[string]any)
	if inputs == nil {
		inputs = map[string]any{}
		node["inputs"] = inputs
	}
	return inputs
}

// resizeNearest 用最近邻把图片缩放到目标尺寸，保持像素硬边不糊。
func resizeNearest(src *image.NRGBA, width, height int) *image.NRGBA {
	if width < 1 || height < 1 {
		return src
	}
	srcBounds := src.Bounds()
	srcW, srcH := srcBounds.Dx(), srcBounds.Dy()
	if srcW == width && srcH == height {
		return src
	}
	out := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		sy := y * srcH / height
		if sy >= srcH {
			sy = srcH - 1
		}
		for x := 0; x < width; x++ {
			sx := x * srcW / width
			if sx >= srcW {
				sx = srcW - 1
			}
			out.SetNRGBA(x, y, src.NRGBAAt(srcBounds.Min.X+sx, srcBounds.Min.Y+sy))
		}
	}
	return out
}

// 本地参考图使用产品内置的 IP-Adapter 工作流，模型固定。
// 依赖由「本地 ComfyUI」一键安装负责，不根据已装节点改接线。
const (
	sdxlReferenceAdapter = "ip-adapter-plus_sdxl_vit-h.safetensors"
	referenceVision      = "CLIP-ViT-H-14-laion2B-s32B-b79K.safetensors"
)

// referenceEngineAllowed 报告该引擎是否支持参考图。
func referenceEngineAllowed(engine Engine) bool {
	return engine == EngineSDXL
}

// localReferenceSupport 由引擎决定能力，不从 object_info 猜测。
func localReferenceSupport(engine Engine, _ string) bool {
	return referenceEngineAllowed(engine)
}

func unsupportedReferenceError(model string) error {
	_ = model
	return apperr.New("REFERENCE_UNSUPPORTED", "当前本地模型不支持参考图").
		WithDetail("本地生成固定使用 SDXL；请确认「设置 → 本地 ComfyUI」的内置模型已安装，或使用支持参考图的云模型。")
}

// ipAdapterModels 是从 object_info 解析出的 IP-Adapter 模型信息。
type ipAdapterModels struct {
	ipadapter  string
	clipVision string
}

// resolveIPAdapterModels 查询 ComfyUI 的 /object_info，再交给纯函数
// detectIPAdapterModels 判定。网络访问只在这里发生，便于单测。
func (c *comfy) resolveIPAdapterModels(ctx context.Context, checkpoint string) (ipAdapterModels, error) {
	info, err := loadObjectInfo(ctx, c.client, c.base, false)
	if err != nil {
		return ipAdapterModels{}, err
	}
	return detectIPAdapterModels(info, c.engine, checkpoint)
}

// detectIPAdapterModels 校验内置 SD1.5 工作流声明的节点与配套模型。
// 文件清单只用于检查依赖，不能据此改变产品支持矩阵或工作流。
func detectIPAdapterModels(info objectInfo, engine Engine, checkpoint string) (ipAdapterModels, error) {
	if !localReferenceSupport(engine, checkpoint) {
		return ipAdapterModels{}, unsupportedReferenceError(checkpoint)
	}
	adapter, vision := sdxlReferenceAdapter, referenceVision
	// 接线固定使用 IPAdapterAdvanced（带 weight_type/start_at/end_at），
	// 只用基础 IPAdapter 会让序列化出的节点类在服务端不存在。
	missingNodes := []string{}
	for _, class := range []string{"IPAdapterAdvanced", "IPAdapterModelLoader", "CLIPVisionLoader"} {
		if _, ok := info[class]; !ok {
			missingNodes = append(missingNodes, class)
		}
	}
	missingModels := []string{}
	if !containsString(enumOptions(info["IPAdapterModelLoader"], "ipadapter_file"), adapter) {
		missingModels = append(missingModels, adapter+"（models/ipadapter）")
	}
	if !containsString(enumOptions(info["CLIPVisionLoader"], "clip_name"), vision) {
		missingModels = append(missingModels, vision+"（models/clip_vision）")
	}
	if len(missingNodes) > 0 || len(missingModels) > 0 {
		lines := []string{"参考图工作流需要 ComfyUI_IPAdapter_plus（IPAdapterAdvanced）及以下配套模型。"}
		if len(missingNodes) > 0 {
			lines = append(lines, "缺少节点："+strings.Join(missingNodes, "、"))
		}
		if len(missingModels) > 0 {
			lines = append(lines, "缺少模型："+strings.Join(missingModels, "、"))
		}
		lines = append(lines, "在「设置 → 本地 ComfyUI」里一键安装，或补齐后重启 ComfyUI 再重试。不会改用其他模型或第三方节点。")
		return ipAdapterModels{}, apperr.New("COMFY_DEPENDENCY", "参考图依赖未就绪").WithDetail(strings.Join(lines, "\n"))
	}
	return ipAdapterModels{ipadapter: adapter, clipVision: vision}, nil
}

// wireReferenceGraph 把上传的参考图通过 IP-Adapter 接进工作流：
// LoadImage(参考图) → IPAdapterAdvanced(image, model, weight) → 其输出
// MODEL 接回原本吃 model 的采样器。latent 仍是原来的 EmptyLatentImage，
// 保持文生图本质，宽高数量不变，denoise 不改。models 由调用方提供，
// 避免纯函数依赖网络。
func wireReferenceGraph(graph map[string]any, req JobRequest, models ipAdapterModels) error {
	// 找唯一采样器。
	samplerIDs, modelSources := findSamplersWithModelSource(graph)
	if len(samplerIDs) == 0 {
		return apperr.New("PROVIDER_WORKFLOW", "当前 ComfyUI 工作流不支持参考图").
			WithDetail("需要至少一个标准 KSampler 或 KSamplerAdvanced，且有 model 输入链接。")
	}
	// 检查所有采样器的 model 源是否一致。
	firstSource := modelSources[0]
	for _, src := range modelSources[1:] {
		if !sameLinkSource(src, firstSource) {
			return apperr.New("PROVIDER_WORKFLOW", "当前 ComfyUI 工作流不支持参考图").
				WithDetail("工作流中多个采样器的 model 输入源不一致，无法确定 IP-Adapter 接线目标。")
		}
	}

	// 新建参考图 LoadImage 节点，不复用 IMAGE/MASK 标记的节点。
	refImageID := nextNodeID(graph)
	graph[refImageID] = map[string]any{
		"class_type": "LoadImage",
		"_meta":      map[string]any{"title": "REFERENCE_IMAGE"},
		"inputs":     map[string]any{"image": req.ReferenceName},
	}

	// IPAdapterModelLoader
	loaderID := nextNodeID(graph)
	graph[loaderID] = map[string]any{
		"class_type": "IPAdapterModelLoader",
		"_meta":      map[string]any{"title": "REFERENCE_IPADAPTER_LOADER"},
		"inputs":     map[string]any{"ipadapter_file": models.ipadapter},
	}

	// CLIPVisionLoader
	clipVisionID := nextNodeID(graph)
	graph[clipVisionID] = map[string]any{
		"class_type": "CLIPVisionLoader",
		"_meta":      map[string]any{"title": "REFERENCE_CLIP_VISION"},
		"inputs":     map[string]any{"clip_name": models.clipVision},
	}

	// IPAdapterAdvanced 或 IPAdapter（优先用 Advanced）
	adapterID := nextNodeID(graph)
	weight := req.ReferenceWeight
	if weight <= 0 {
		weight = defaultReferenceWeight
	}
	graph[adapterID] = map[string]any{
		"class_type": "IPAdapterAdvanced",
		"_meta":      map[string]any{"title": "REFERENCE_IP_ADAPTER"},
		"inputs": map[string]any{
			"model":       firstSource,
			"ipadapter":   []any{loaderID, 0},
			"clip_vision": []any{clipVisionID, 0},
			"image":       []any{refImageID, 0},
			"weight":      weight,
			// v2.0 的 IPAdapterAdvanced 要求这两个必填项；"linear" 在
			// 新旧版本都有效，"original" 在 v2 已被移除。
			"weight_type":    "linear",
			"combine_embeds": "concat",
			"embeds_scaling": "V only",
			"start_at":       0.0,
			"end_at":         1.0,
		},
	}

	// 把所有采样器的 model 输入改接 IPAdapter 的输出。
	for _, samplerID := range samplerIDs {
		sampler, _ := graph[samplerID].(map[string]any)
		inputs := nodeInputs(sampler)
		inputs["model"] = []any{adapterID, 0}
	}

	return nil
}

// findSamplersWithModelSource 返回所有标准采样器的 id 及其 model 输入源。
// 按节点 id 排序，保证稳定。
func findSamplersWithModelSource(graph map[string]any) ([]string, [][]any) {
	var ids []string
	var sources [][]any
	for _, id := range sortedNodeIDs(graph) {
		node, ok := graph[id].(map[string]any)
		if !ok {
			continue
		}
		class := classOf(node)
		if class != "KSampler" && class != "KSamplerAdvanced" {
			continue
		}
		inputs, _ := node["inputs"].(map[string]any)
		modelLink, _ := inputs["model"].([]any)
		if len(modelLink) != 2 {
			continue
		}
		ids = append(ids, id)
		sources = append(sources, modelLink)
	}
	return ids, sources
}

// sameLinkSource 判断两个 [sourceID, outputIndex] 是否指向同一输出。
func sameLinkSource(a, b []any) bool {
	if len(a) != 2 || len(b) != 2 {
		return false
	}
	aID, aOK := a[0].(string)
	bID, bOK := b[0].(string)
	if !aOK || !bOK || aID != bID {
		return false
	}
	aOut := normalizeOutputIndex(a[1])
	bOut := normalizeOutputIndex(b[1])
	return aOut == bOut
}

// normalizeOutputIndex 把 json.Number / float64 / int 归一化成 int。
func normalizeOutputIndex(value any) int {
	switch v := value.(type) {
	case int:
		return v
	case json.Number:
		index, _ := v.Int64()
		return int(index)
	case float64:
		return int(v)
	default:
		return -1
	}
}
