package generate

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"pixelbench/internal/fsutil"
)

type stitchRecordingProvider struct {
	fakeProvider
	requests chan JobRequest
}

func (p *stitchRecordingProvider) Generate(ctx context.Context, req JobRequest, progress ProgressFunc) ([]GeneratedImage, error) {
	p.requests <- req
	return p.fakeProvider.Generate(ctx, req, progress)
}

func TestStitchCorrelationPreservedThroughQueueAndRestore(t *testing.T) {
	root := t.TempDir()
	provider := &stitchRecordingProvider{fakeProvider: fakeProvider{images: [][]byte{tinyPNG(t)}}, requests: make(chan JobRequest, 1)}
	manager := testManager(t, provider)
	req := JobRequest{Provider: ProviderOpenAI, Prompt: "stitch test", Width: 64, Height: 80, Count: 1, MapID: "map-a", MapPurpose: "stitch", MapTop: 1, MapRight: 2, MapBottom: 3, MapLeft: 4, StitchWorkspaceID: "workspace-a", StitchBlockID: "block-a", StitchRevision: 0, Mode: JobModeInpaint, BaseImage: "base", Mask: "mask"}
	job, err := manager.Submit(root, req)
	if err != nil {
		t.Fatal(err)
	}
	done := waitFor(t, manager, job.ID, JobDone)
	manager.Close()
	actual := <-provider.requests
	if actual.MapID != req.MapID || actual.MapPurpose != req.MapPurpose || actual.MapTop != req.MapTop || actual.MapRight != req.MapRight || actual.MapBottom != req.MapBottom || actual.MapLeft != req.MapLeft || actual.StitchWorkspaceID != req.StitchWorkspaceID || actual.StitchBlockID != req.StitchBlockID || actual.StitchRevision != req.StitchRevision {
		t.Fatalf("provider request correlation lost: %+v", actual)
	}
	if done.StitchWorkspaceID != req.StitchWorkspaceID || done.StitchBlockID != req.StitchBlockID {
		t.Fatal("submit/done correlation lost")
	}
	var stored Job
	if err := fsutil.ReadJSON(filepath.Join(jobsDir(root), job.ID+".json"), &stored); err != nil {
		t.Fatal(err)
	}
	if stored.StitchWorkspaceID != req.StitchWorkspaceID || stored.StitchBlockID != req.StitchBlockID || stored.StitchRevision != 0 || stored.MapID != req.MapID || stored.MapPurpose != "stitch" {
		t.Fatal("persisted correlation lost")
	}
	encoded, err := json.Marshal(stored)
	if err != nil || !strings.Contains(string(encoded), `"stitchRevision":0`) {
		t.Fatal("revision zero was omitted")
	}
	restoredManager := testManager(t, &fakeProvider{})
	restored := restoredManager.Restore(root)
	if len(restored) != 1 || restored[0].StitchWorkspaceID != req.StitchWorkspaceID || restored[0].StitchBlockID != req.StitchBlockID || restored[0].StitchRevision != 0 {
		t.Fatalf("restore lost stitch correlation: %+v", restored)
	}
}

func TestStitchJobRejectsDimensionNormalizationAndInvalidCorrelation(t *testing.T) {
	base := JobRequest{Prompt: "test", Width: 64, Height: 80, MapPurpose: "stitch", MapID: "map", StitchWorkspaceID: "workspace", StitchBlockID: "block", StitchRevision: 0}
	for _, mutate := range []func(*JobRequest){func(r *JobRequest) { r.Width = 63 }, func(r *JobRequest) { r.Height = 79 }, func(r *JobRequest) { r.Width = 2056 }, func(r *JobRequest) { r.StitchRevision = -1 }, func(r *JobRequest) { r.StitchWorkspaceID = "../escape" }, func(r *JobRequest) { r.StitchBlockID = "" }, func(r *JobRequest) { r.MapID = "" }} {
		req := base
		mutate(&req)
		if _, err := req.normalize(ProviderOpenAI); err == nil {
			t.Fatalf("invalid stitch request accepted: %+v", req)
		}
	}
	normalized, err := base.normalize(ProviderOpenAI)
	if err != nil || normalized.Width != 64 || normalized.Height != 80 {
		t.Fatalf("valid dimensions changed: %+v %v", normalized, err)
	}
}
