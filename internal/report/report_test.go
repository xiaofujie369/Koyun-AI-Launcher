package report

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type sink struct {
	mu     sync.Mutex
	down   bool
	bodies []map[string]any
}

func (s *sink) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		w.WriteHeader(502)
		return
	}
	if r.Header.Get("X-Koyun-Key") != "k" || !strings.HasPrefix(r.Header.Get("User-Agent"), "KoyunAI/") {
		w.WriteHeader(401)
		return
	}
	var b map[string]any
	json.NewDecoder(r.Body).Decode(&b)
	b["_path"] = r.URL.Path
	s.bodies = append(s.bodies, b)
}

func TestEventsBatchRetryAndDisable(t *testing.T) {
	sk := &sink{down: true}
	srv := httptest.NewServer(sk)
	defer srv.Close()
	dir := t.TempDir()
	r := New(srv.URL, "k", dir, "0.1.0")
	r.SetEnabled(true)
	r.Event("launcher_start", nil)
	r.Flush(context.Background())
	if _, err := os.Stat(filepath.Join(dir, "pending-events.json")); err != nil {
		t.Fatal("failed batch must be kept on disk")
	}

	// A restart picks the pending events up again and sends them once the server is back.
	r2 := New(srv.URL, "k", dir, "0.1.0")
	r2.SetEnabled(true)
	if r2.device.ID != r.device.ID {
		t.Fatal("device id must persist")
	}
	sk.down = false
	r2.Event("check_done", map[string]any{"passed": true})
	r2.Flush(context.Background())
	if len(sk.bodies) != 1 {
		t.Fatalf("posts: %d", len(sk.bodies))
	}
	evs := sk.bodies[0]["events"].([]any)
	dev := sk.bodies[0]["device"].(map[string]any)
	if len(evs) != 2 || dev["product"] != "launcher" || dev["app_version"] != "0.1.0" {
		t.Fatalf("body: %+v", sk.bodies[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "pending-events.json")); err == nil {
		t.Fatal("pending file must be removed after a successful send")
	}

	r2.SetEnabled(false)
	r2.Event("launcher_start", nil)
	r2.Flush(context.Background())
	if len(sk.bodies) != 1 {
		t.Fatal("disabled reporter sent data")
	}
}

func TestUnconfiguredSendsNothing(t *testing.T) {
	r := New("", "", t.TempDir(), "0.1.0")
	r.SetEnabled(true)
	r.Event("launcher_start", nil)
	if len(r.pending) != 0 {
		t.Fatal("unconfigured reporter queued events")
	}
	if err := r.Feedback(context.Background(), "x", "", "", nil); err == nil {
		t.Fatal("feedback without server must fail")
	}
}

func TestScrub(t *testing.T) {
	in := homeDir + `\.local\bin\claude.exe opened https://claude.ai/oauth/authorize?code=secret&state=x done`
	out := Scrub(in)
	if strings.Contains(out, "secret") || (homeDir != "" && strings.Contains(out, homeDir)) {
		t.Fatalf("not scrubbed: %s", out)
	}
	if !strings.Contains(out, "https://claude.ai/oauth/authorize?…") {
		t.Fatalf("url lost: %s", out)
	}
}
