package project

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestStyleIdentityPersistsWithoutMigratingLegacyProjects(t *testing.T) {
	store := newTestStore(t, "HD2D identity QA")
	p := store.Session().Project
	// A JSON boundary test detects fields silently discarded by the Go model.
	raw := `{"styleId":"hd2d","stylePrompt":"HD2D custom art","perspective":"side","outline":"none","light":"top-right","maxColors":48}`
	if err := json.Unmarshal([]byte(raw), &p.Settings.StyleGuide); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	root := store.Root()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	data, err := json.Marshal(reopened.Session().Project.Settings.StyleGuide)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["styleId"] != "hd2d" || fields["maxColors"] != float64(48) || fields["outline"] != "none" {
		t.Fatalf("lost style identity/custom fields: %s", data)
	}
	var legacy StyleGuide
	if err := json.Unmarshal([]byte(`{"stylePrompt":"","maxColors":40,"outline":"none"}`), &legacy); err != nil {
		t.Fatal(err)
	}
	data, err = json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "styleId") {
		t.Fatalf("invented legacy template identity: %s", data)
	}
}
