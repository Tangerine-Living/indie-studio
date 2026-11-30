package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	assetlib "pixelbench/internal/assets"
	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

func TestHD2DNativePreviewSaveAndReopen(t *testing.T) {
	t.Setenv("PIXELBENCH_CONFIG_DIR", t.TempDir())
	a := NewApp()
	defer a.gen.Close()
	defer a.CloseProject()
	_, err := a.CreateProject(project.CreateOptions{ParentDir: t.TempDir(), Name: "HD2D native API QA", Engine: "godot", TileSize: 32, Template: "blank"})
	if err != nil {
		t.Fatal(err)
	}
	source := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	for y := 6; y < 42; y++ {
		for x := 8; x < 56; x++ {
			source.SetNRGBA(x, y, color.NRGBA{R: uint8(50 + x*3), G: uint8(60 + y*3), B: 180, A: 255})
		}
	}
	source.SetNRGBA(3, 3, color.NRGBA{R: 255, G: 230, B: 180, A: 255}) // intentional independent highlight
	var original bytes.Buffer
	if err = png.Encode(&original, source); err != nil {
		t.Fatal(err)
	}
	target := imageproc.Process(source, imageproc.Options{Width: 32, Height: 24, MaxColors: 40})
	var adopted bytes.Buffer
	if err = png.Encode(&adopted, target.Image); err != nil {
		t.Fatal(err)
	}
	asset, err := assetlib.CreateGeneratedAsset(a.currentStore(), assetlib.GeneratedInput{Name: "QA HD2D", Type: "sprite", Width: 32, Height: 24, Pivot: project.Point{X: 16, Y: 23}, PNG: adopted.Bytes(), NativePNG: original.Bytes(), Generator: "ai-comfyui"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := a.GetAssetSource(asset.ID)
	if err != nil || info.Native == nil {
		t.Fatalf("source discovery: %+v %v", info, err)
	}
	req := assetlib.ProcessRequest{Source: "native", Options: imageproc.Options{Width: 64, Height: 48, MaxColors: 40, Grid: &imageproc.GridRequest{Mode: "auto"}}}
	preview, err := a.PreviewPostProcess(asset.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Width != 64 || preview.Height != 48 || preview.Stats.Colors > 40 || preview.Source != "native" || preview.SourceHash != info.Native.Hash {
		t.Fatalf("HD2D preview: %+v", preview.Stats)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(preview.Image, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, alpha := decoded.At(3, 3).RGBA(); alpha == 0 {
		t.Fatal("intentional highlight deleted")
	}
	req.ExpectedVersion = preview.InputVersion
	req.ExpectedSourceHash = preview.SourceHash
	saved, err := a.SavePostProcessedVersion(asset.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	root := a.currentStore().Root()
	output := filepath.Join(project.AssetDir(root, asset.ID), "versions", saved.CurrentVersion, "output.png")
	disk, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, disk) {
		t.Fatal("saved bytes do not match actual preview dataURL")
	}
	if _, err = a.SavePostProcessedVersion(asset.ID, req); err == nil {
		t.Fatal("stale native preview saved twice")
	}
	if err = a.CloseProject(); err != nil {
		t.Fatal(err)
	}
	if _, err = a.OpenProject(root, false); err != nil {
		t.Fatal(err)
	}
	again, err := a.GetAssetSource(asset.ID)
	if err != nil || again.Native == nil || again.Native.Hash != info.Native.Hash || !strings.Contains(again.File, saved.CurrentVersion) {
		t.Fatalf("reopen provenance %+v %v", again, err)
	}
}
