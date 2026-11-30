package assets

import (
	"bytes"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"pixelbench/internal/imageproc"
	"pixelbench/internal/project"
)

func TestGeneratedNativeSourceAndExplicitProcessing(t *testing.T) {
	store := newProject(t)
	input := generatedInput(t)
	input.NativePNG = encodePNG(t, 48, 40, color.NRGBA{B: 220, A: 255})
	input.NativeOrigin = NativeOrigin{JobID: "qa-job", Index: 0, Node: "native-node"}
	asset, err := CreateGeneratedAsset(store, input)
	if err != nil {
		t.Fatal(err)
	}
	if asset.Dimensions != (project.Dimensions{W: 12, H: 10}) {
		t.Fatal("native changed adopted dimensions")
	}
	info, err := InspectNativeSource(store, asset.ID)
	if err != nil || info == nil {
		t.Fatalf("native info %v %v", info, err)
	}
	if info.Width != 48 || info.Height != 40 || info.Hash == "" {
		t.Fatalf("info %+v", info)
	}
	dir := project.AssetDir(store.Root(), asset.ID)
	raw, err := os.ReadFile(filepath.Join(dir, "source/native.png"))
	if err != nil || !bytes.Equal(raw, input.NativePNG) {
		t.Fatal("native bytes not preserved")
	}
	originalV1, err := os.ReadFile(filepath.Join(dir, "versions/0001/output.png"))
	if err != nil || !bytes.Equal(originalV1, input.PNG) {
		t.Fatal("adopted output changed")
	}
	edit := encodePNG(t, 12, 10, color.NRGBA{R: 220, A: 255})
	edited, err := SaveVersion(store, asset.ID, edit)
	if err != nil {
		t.Fatal(err)
	}
	opts := imageproc.Options{Width: 12, Height: 10, MaxColors: 4}
	current, err := ProcessAsset(store, asset.ID, opts)
	if err != nil {
		t.Fatal(err)
	}
	if current.Image.NRGBAAt(0, 0).R < 200 {
		t.Fatal("default no longer uses hand-edited version")
	}
	req := ProcessRequest{Options: opts, Source: "native"}
	preview, source, err := ProcessAssetRequest(store, asset.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Image.NRGBAAt(0, 0).B < 200 || preview.SourceStats.Width != 48 {
		t.Fatal("native preview did not read original")
	}
	if source.InputVersion != edited.CurrentVersion {
		t.Fatal("preview version not bound")
	}
	req.ExpectedVersion = source.InputVersion
	req.ExpectedSourceHash = source.SourceHash
	saved, result, err := SaveProcessedAssetRequest(store, asset.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(preview.Image.Pix, result.Image.Pix) {
		t.Fatal("save differs from preview")
	}
	if saved.Pivot != edited.Pivot {
		t.Fatalf("native coordinates corrupted pivot: %+v -> %+v", edited.Pivot, saved.Pivot)
	}
	unchanged, _ := os.ReadFile(filepath.Join(dir, "versions", edited.CurrentVersion, "output.png"))
	if !bytes.Equal(unchanged, edit) {
		t.Fatal("hand edit overwritten")
	}
	unchanged, _ = os.ReadFile(filepath.Join(dir, "source/native.png"))
	if !bytes.Equal(unchanged, input.NativePNG) {
		t.Fatal("native overwritten")
	}
	var meta VersionMeta
	data, _ := os.ReadFile(filepath.Join(dir, "versions", saved.CurrentVersion, "meta.json"))
	if err = json.Unmarshal(data, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.Process.Source != "native" || meta.Process.SourceHash != info.Hash || meta.Process.InputVersion != edited.CurrentVersion {
		t.Fatalf("missing provenance: %+v", meta.Process)
	}
	// The saved version changes, so an earlier preview must not save again.
	if _, _, err = SaveProcessedAssetRequest(store, asset.ID, req); err == nil {
		t.Fatal("accepted stale preview")
	}
}

func TestNativeSourceRejectsMissingCorruptAndInvalidRequests(t *testing.T) {
	store := newProject(t)
	input := generatedInput(t)
	legacy, err := CreateGeneratedAsset(store, input)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := InspectNativeSource(store, legacy.ID); err != nil || info != nil {
		t.Fatal("legacy image acquired fake native info")
	}
	if _, _, err := ProcessAssetRequest(store, legacy.ID, ProcessRequest{Source: "native"}); err == nil {
		t.Fatal("native silently fell back")
	}
	if _, _, err := ProcessAssetRequest(store, legacy.ID, ProcessRequest{Source: "../native.png"}); err == nil {
		t.Fatal("accepted arbitrary source")
	}
	input.NativePNG = []byte("not png")
	if _, err := CreateGeneratedAsset(store, input); err == nil {
		t.Fatal("invalid original accepted")
	}
	input.NativePNG = encodePNG(t, 48, 40, color.NRGBA{G: 200, A: 255})
	asset, err := CreateGeneratedAsset(store, input)
	if err != nil {
		t.Fatal(err)
	}
	info, err := InspectNativeSource(store, asset.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = ProcessAssetRequest(store, asset.ID, ProcessRequest{Source: "native", ExpectedSourceHash: "changed", ExpectedVersion: asset.CurrentVersion})
	if err == nil {
		t.Fatal("wrong source hash accepted")
	}
	if err = os.WriteFile(filepath.Join(project.AssetDir(store.Root(), asset.ID), "source/native.png"), input.PNG, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ProcessAssetRequest(store, asset.ID, ProcessRequest{Source: "native", ExpectedSourceHash: info.Hash}); err == nil {
		t.Fatal("modified original accepted")
	}
}
