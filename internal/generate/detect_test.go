package generate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestComfyCandidatesPutPreferredFirstAndDedupe(t *testing.T) {
	got := comfyCandidates("127.0.0.1:8188")
	if len(got) == 0 {
		t.Fatal("no candidates")
	}
	if got[0] != "http://127.0.0.1:8188" {
		t.Fatalf("first candidate = %q, want the typed address", got[0])
	}
	seen := map[string]bool{}
	for _, base := range got {
		if seen[base] {
			t.Fatalf("duplicate candidate %q", base)
		}
		seen[base] = true
	}
	// 用户填的是默认端口时，候选里不该出现第二份同样的地址。
	if len(got) < 2 {
		t.Fatalf("candidates = %v, want the common ports as fallback", got)
	}
}

func TestDetectComfyUIFindsRunningServerWithoutReadingModels(t *testing.T) {
	objectInfoCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system_stats":
			_, _ = w.Write([]byte(`{"system":{"os":"nt"}}`))
		case "/object_info":
			objectInfoCalls++
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	got := DetectComfyUI(context.Background(), server.URL)
	if got.BaseURL != server.URL {
		t.Fatalf("baseUrl = %q, want %q (tried %v)", got.BaseURL, server.URL, got.Tried)
	}
	// 检测只确认服务是否可达，不应读取模型清单。
	if objectInfoCalls != 0 {
		t.Fatalf("detection must not query /object_info, got %d calls", objectInfoCalls)
	}
}

func TestDetectComfyUIReportsTriedAddressesWhenNothingAnswers(t *testing.T) {
	// 127.0.0.1:1 必然拒绝连接；这里只确认探测会逐个尝试并原样记录。
	got := DetectComfyUI(context.Background(), "http://127.0.0.1:1")
	if len(got.Tried) == 0 || got.Tried[0] != "http://127.0.0.1:1" {
		t.Fatalf("tried = %v, want the typed address first", got.Tried)
	}
}
