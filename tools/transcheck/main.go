// transcheck 用真实设置跑一遍提示词翻译，检查词典命中与 API 兜底。
package main

import (
	"fmt"

	"pixelbench/internal/generate"
)

func main() {
	settings := generate.LoadSettings()
	fmt.Println("文本模型:", settings.OpenAI.TextModel)
	prompts := []string{
		"像素风游戏角色单帧立绘，全身，正面站姿，主体居中，纯色背景，轮廓清晰",
		"像素风道具，木桶居中，纯色背景，无文字",
		"像素风俯视游戏建筑，木结构杂货铺，暖色招牌，屋顶与墙体分层清晰，主体居中、底边对齐，统一光源方向，纯色背景",
		"请画一个在黄昏里提着灯笼、戴着宽檐帽的旅行商人，身边跟着一只小狐狸，远处是层层叠叠的屋顶和一个正在收摊的集市",
	}
	for _, p := range prompts {
		r, err := generate.TranslatePrompt(settings, p, "模糊，抗锯齿")
		if err != nil {
			fmt.Printf("翻译失败: %v\n", err)
			continue
		}
		fmt.Printf("\n[%s] %s\n→ %s\n  负面: %s\n", r.Source, p, r.Prompt, r.Negative)
	}
}
