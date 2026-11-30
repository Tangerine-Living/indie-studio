package project

import (
	"os"
	"path/filepath"
	"testing"

	"pixelbench/internal/apperr"
	"pixelbench/internal/fsutil"
)

type stitchTestManifest struct {
	ID       string `json:"id"`
	MapID    string `json:"mapId"`
	Revision int    `json:"revision"`
}

func TestMapStitchManifestPublicationAndArchivePreserveFiles(t *testing.T) {
	root := t.TempDir()
	m := stitchTestManifest{ID: "workspace", MapID: "map", Revision: 0}
	if err := WriteMapStitch(root, m.MapID, m.ID, m); err != nil {
		t.Fatal(err)
	}
	imagePath := filepath.Join(MapStitchWorkspaceDir(root, m.MapID, m.ID), "center.png")
	if err := os.WriteFile(imagePath, []byte("immutable source"), 0o644); err != nil {
		t.Fatal(err)
	}
	var read stitchTestManifest
	if err := ReadMapStitch(root, m.MapID, &read); err != nil || read != m {
		t.Fatalf("read=%+v %v", read, err)
	}
	m.Revision++
	if err := WriteMapStitch(root, m.MapID, m.ID, m); err != nil {
		t.Fatal(err)
	}
	if err := WriteMapStitch(root, m.MapID, "replacement", stitchTestManifest{ID: "replacement", MapID: m.MapID}); !apperr.Is(err, "MAP_STITCH_REVISION") {
		t.Fatal("active workspace replaced without reset")
	}
	if err := ArchiveMapStitch(root, m.MapID, m.ID); err != nil {
		t.Fatal(err)
	}
	if err := ReadMapStitch(root, m.MapID, &read); !apperr.Is(err, "MAP_STITCH_NOT_FOUND") {
		t.Fatalf("archive active=%v", err)
	}
	archives, err := os.ReadDir(MapStitchArchiveDir(root, m.MapID))
	if err != nil || len(archives) != 1 {
		t.Fatalf("archive=%v %v", archives, err)
	}
	data, err := os.ReadFile(filepath.Join(MapStitchArchiveDir(root, m.MapID), archives[0].Name(), "center.png"))
	if err != nil || string(data) != "immutable source" {
		t.Fatal("source deleted on reset")
	}
	if err := WriteMapStitch(root, m.MapID, "replacement", stitchTestManifest{ID: "replacement", MapID: m.MapID}); err != nil {
		t.Fatal(err)
	}
}

func TestMapStitchAssetsPublishOnlyInsideSourceGuard(t *testing.T) {
	root := t.TempDir()
	store := &Store{root: root}
	m, err := store.SaveMap(validMap())
	if err != nil {
		t.Fatal(err)
	}
	stage, err := MapStitchStagingStore(root, m.ID, "workspace")
	if err != nil {
		t.Fatal(err)
	}
	const id = "new-atlas"
	if err := fsutil.WriteFileAtomic(filepath.Join(AssetDir(stage.Root(), id), "complete.png"), []byte("complete"), 0o644); err != nil {
		t.Fatal(err)
	}
	called := false
	publish := func(current GameMap, root string) (GameMap, error) {
		called = true
		return current, PublishMapStitchAssets(root, m.ID, "workspace", []string{id})
	}
	if _, err := store.SaveMapIfContentMatches(m.ID, "expected", func(GameMap, string) (string, error) { return "changed", nil }, publish); !apperr.Is(err, "MAP_OUTPAINT_STALE") {
		t.Fatal(err)
	}
	if called {
		t.Fatal("publication callback ran before source guard")
	}
	if _, err := os.Stat(AssetDir(root, id)); !os.IsNotExist(err) {
		t.Fatal("staged atlas published on failed guard")
	}
	if _, err := store.SaveMapIfContentMatches(m.ID, "expected", func(GameMap, string) (string, error) { return "expected", nil }, publish); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(AssetDir(root, id), "complete.png")); err != nil {
		t.Fatal("complete atlas not published", err)
	}
	// Preflight rejects a missing member before moving any complete members.
	if err := fsutil.WriteFileAtomic(filepath.Join(AssetDir(stage.Root(), "first"), "complete.png"), []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := PublishMapStitchAssets(root, m.ID, "workspace", []string{"first", "missing"}); err == nil {
		t.Fatal("missing staged member accepted")
	}
	if _, err := os.Stat(AssetDir(root, "first")); !os.IsNotExist(err) {
		t.Fatal("partial atlas publication")
	}
}

func TestMapStitchStorageRejectsIDsCorruptionAndSymlinks(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"../escape", "a/b", "a\\b", ""} {
		if err := WriteMapStitch(root, "map", id, stitchTestManifest{}); err == nil {
			t.Fatalf("invalid workspace ID %q accepted", id)
		}
	}
	if err := fsutil.WriteJSONAtomic(MapStitchActivePath(root, "map"), stitchActive{ID: "missing"}, 0o644); err != nil {
		t.Fatal(err)
	}
	var read stitchTestManifest
	if err := ReadMapStitch(root, "map", &read); apperr.Is(err, "MAP_STITCH_NOT_FOUND") || err == nil {
		t.Fatal("corrupt active manifest treated as empty")
	}
	if err := fsutil.WriteJSONAtomic(MapStitchManifestPath(root, "map", "missing"), stitchTestManifest{ID: "other", MapID: "map"}, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ReadMapStitch(root, "map", &read); err == nil {
		t.Fatal("mismatched manifest accepted")
	}
	symlinkRoot := t.TempDir()
	if err := os.Symlink(t.TempDir(), WorkbenchDir(symlinkRoot)); err != nil {
		t.Skip("symlink creation is unavailable:", err)
	}
	if err := WriteMapStitch(symlinkRoot, "map", "workspace", stitchTestManifest{}); err == nil {
		t.Fatal("managed tree escaped through symlink")
	}
}
