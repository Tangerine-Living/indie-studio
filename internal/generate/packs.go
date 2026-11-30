package generate

import (
	"encoding/json"
	"strings"
)

// ProfileBindings 是每次生成时套用到请求上的设置。
type ProfileBindings struct {
	Trigger string
	Seed    int64
}

// decorateRequest 把触发词与基准种子套用到单个请求上。
func decorateRequest(req JobRequest, b *ProfileBindings) JobRequest {
	if b == nil {
		return req
	}
	parts := []string{}
	if trigger := strings.TrimSpace(b.Trigger); !req.PromptsPrepared && trigger != "" && !strings.Contains(strings.ToLower(req.Prompt), strings.ToLower(trigger)) {
		parts = append(parts, trigger)
	}
	if prompt := strings.TrimSpace(req.Prompt); prompt != "" {
		parts = append(parts, prompt)
	}
	req.Prompt = strings.Join(parts, ", ")
	if req.Seed == 0 && b.Seed != 0 {
		req.Seed = b.Seed
	}
	return req
}

// dropEmptyLora 移除 lora_name 为空、带 LORA 标记的 LoraLoader，
// 并把依赖它的节点重新接到它所包裹的加载器上。
func dropEmptyLora(graph map[string]any) {
	loraID := ""
	var node map[string]any
	for id, nodeAny := range graph {
		candidate, ok := nodeAny.(map[string]any)
		if !ok {
			continue
		}
		if !strings.Contains(nodeTitle(candidate), "LORA") {
			continue
		}
		// 只看真正的 LoRA 加载器：Power Lora Loader 这类第三方节点
		// 用自己的 lora_N 对象，没有 lora_name 字段，误判会被整段删掉。
		if class, _ := candidate["class_type"].(string); !isLoraLoaderClass(class) {
			continue
		}
		inputs, _ := candidate["inputs"].(map[string]any)
		if name, _ := inputs["lora_name"].(string); strings.TrimSpace(name) != "" {
			continue
		}
		loraID, node = id, candidate
		break
	}
	if loraID == "" {
		return
	}
	delete(graph, loraID)
	rewireDropEmptyLora(graph, loraID, node)
}

// rewireDropEmptyLora 把原来依赖 LoRA 节点的输入改接它的上游。
func rewireDropEmptyLora(graph map[string]any, loraID string, node map[string]any) {
	inputs, _ := node["inputs"].(map[string]any)
	modelLink, _ := inputs["model"].([]any)
	clipLink, hasClip := inputs["clip"].([]any)
	for _, raw := range graph {
		other, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		otherInputs, _ := other["inputs"].(map[string]any)
		for key, value := range otherInputs {
			link, ok := value.([]any)
			if !ok || len(link) != 2 {
				continue
			}
			from, _ := link[0].(string)
			if from != loraID {
				continue
			}
			// rewriteWorkflow 用 UseNumber 保留种子的整数精度，链接编号也
			// 因此是 json.Number；不能将断言失败静默当成 MODEL 输出 0。
			index := normalizeOutputIndex(link[1])
			if index == 0 && len(modelLink) == 2 {
				otherInputs[key] = append([]any{}, modelLink...)
			} else if index == 1 && hasClip {
				otherInputs[key] = append([]any{}, clipLink...)
			}
		}
	}
}

type objectInput struct {
	Required map[string]json.RawMessage `json:"required"`
}

type objectNode struct {
	Input objectInput `json:"input"`
}

type objectInfo map[string]objectNode

// nodeTitle 返回节点的工作流标记标题。
func nodeTitle(node map[string]any) string {
	meta, _ := node["_meta"].(map[string]any)
	title, _ := meta["title"].(string)
	return title
}
