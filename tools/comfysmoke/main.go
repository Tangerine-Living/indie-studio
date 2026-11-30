// comfysmoke 是对真实 ComfyUI 的一次冒烟调用：用和桌面端完全相同的
// Manager + 内置包工作流提交一张图，打印每一步状态与错误。
//
//	go run ./tools/comfysmoke <临时目录> [inpaint]
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"pixelbench/internal/generate"
	"pixelbench/internal/project"

	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
)

// samplePairs 生成一张纯色底图和张白色蒙版，用于局部重绘冒烟。
func samplePairs() (string, string, error) {
	const size = 512
	base := image.NewNRGBA(image.Rect(0, 0, size, size))
	mask := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			base.SetNRGBA(x, y, color.NRGBA{R: 90, G: 140, B: 80, A: 255})
			if x > 160 && x < 350 && y > 160 && y < 350 {
				mask.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	encode := func(img image.Image) (string, error) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			return "", err
		}
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
	}
	baseURL, err := encode(base)
	if err != nil {
		return "", "", err
	}
	maskURL, err := encode(mask)
	if err != nil {
		return "", "", err
	}
	return baseURL, maskURL, nil
}

func main() {
	root := os.Args[1]
	mode := "generate"
	if len(os.Args) > 2 {
		mode = os.Args[2]
	}
	width, height := 512, 512
	if len(os.Args) > 4 {
		width, _ = strconv.Atoi(os.Args[3])
		height, _ = strconv.Atoi(os.Args[4])
	}
	settings := generate.LoadSettings()
	fmt.Printf("comfy=%s workflow=%dB\n", settings.Comfy.BaseURL, len(settings.Comfy.Workflow))

	fxMode := mode == "fx" || mode == "boom" || mode == "fxint8"
	m := generate.NewManager(
		func() generate.Settings { return settings },
		func(jobID, file string) string { return jobID + "/" + file },
		func(jobs []generate.Job) {},
	)

	req := generate.JobRequest{
		Provider:       generate.ProviderComfyUI,
		Prompt:         "像素风游戏角色单帧立绘，全身，正面站姿，主体居中，纯色背景，轮廓清晰",
		NegativePrompt: "模糊，抗锯齿",
		Width:          width,
		Height:         height,
		Count:          1,
		Seed:           42,
		AssetType:      "sprite",
		Name:           "冒烟测试",
	}
	if fxMode && mode != "boom" && mode != "fxint8" {
		req.Prompt = "像素风爆炸特效，明亮的黄色和橙色火焰粒子，深蓝色背景，中心一团爆炸"
		req.NegativePrompt = "模糊，低清"
		req.AssetType = "fx"
		req = generate.ApplyStyle(req, project.StyleGuide{
			Outline: "1px-dark", Light: "top-left", MaxColors: 16,
			StylePrompt: "像素风，新世代幻想",
		})
	} else if fxMode {
		req.Prompt = "像素风游戏特效序列 4 帧，横向等距排列，帧间过渡连贯，粒子轮廓清晰，纯色背景，无文字，无 UI"
		req.NegativePrompt = "模糊，低清"
		req.AssetType = "fx"
		req = generate.ApplyStyle(req, project.StyleGuide{
			Outline: "1px-dark", Light: "top-left", MaxColors: 16,
			StylePrompt: "像素风，新世代幻想",
		})
	}
	if mode == "painterly" {
		req.Prompt = "single character, full body, centered, flat single colour background, " +
			"no outline, light from the upper left, 48 colors or fewer, " +
			"painterly illustration: thick dark outlines, strong value contrast, visible brushwork, dramatic comic lighting, " +
			"a wandering merchant with a lantern"
		req.NegativePrompt = "flat color blocks, vector look, low contrast, blurry, text, watermark, extra limbs, pixel art"
	}
	if mode == "inpaint" {
		base, mask, err := samplePairs()
		if err != nil {
			fmt.Println("prepare:", err)
			os.Exit(1)
		}
		req.Mode = generate.JobModeInpaint
		req.BaseImage = base
		req.Mask = mask
		req.Prompt = "把中间换成一座木屋"
		req.AssetType = "building"
	}

	job, err := m.Submit(root, req)
	if err != nil {
		fmt.Println("submit:", err)
		os.Exit(1)
	}
	fmt.Println("job:", job.ID)
	deadline := time.Now().Add(4 * time.Minute)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		for _, current := range m.List() {
			if current.ID != job.ID {
				continue
			}
			fmt.Printf("  %s %d%% %s\n", current.State, current.Progress, current.Stage)
			if current.State == generate.JobDone || current.State == generate.JobFailed {
				for _, img := range current.Images {
					fmt.Println("image:", filepath.Join(root, "jobs", job.ID, img.File), img.Width, "x", img.Height)
				}
				if current.Error != "" {
					fmt.Println("error:", current.Error)
				}
				return
			}
		}
	}
	fmt.Println("timeout")
}
