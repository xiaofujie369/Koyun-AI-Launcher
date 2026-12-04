// Package testkit starts a fake KoyunVPN for tests: a real sing-box with the
// same password-protected mixed inbound KoyunVPN uses, plus a fake Clash API.
// Set SINGBOX to the sing-box binary; tests are skipped without it.
package testkit

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type Koyun struct {
	t          *testing.T
	Dir        string
	APIPath    string
	TestPort   int
	TestSecret string
	Secret     string
	Node       atomic.Value // current "proxy" selection
	API        *httptest.Server
	core       *exec.Cmd
}

func freePort(t *testing.T) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Start runs sing-box with users n0 (node "JP-01") and n1 (node "US-02"), both direct.
func Start(t *testing.T) *Koyun {
	bin := os.Getenv("SINGBOX")
	if bin == "" {
		t.Skip("SINGBOX not set")
	}
	k := &Koyun{t: t, Dir: t.TempDir(), TestSecret: "test-secret-1", Secret: "api-secret-1"}
	k.Node.Store("auto")
	k.API = httptest.NewServer(http.HandlerFunc(k.serveAPI))
	t.Cleanup(k.API.Close)
	k.startCore()
	k.write()
	t.Cleanup(k.StopCore)
	return k
}

func (k *Koyun) startCore() {
	k.TestPort = freePort(k.t)
	cfg := map[string]any{
		"log": map[string]any{"level": "warn"},
		"inbounds": []any{map[string]any{
			"type": "mixed", "tag": "test-in", "listen": "127.0.0.1", "listen_port": k.TestPort,
			"users": []any{
				map[string]any{"username": "n0", "password": k.TestSecret},
				map[string]any{"username": "n1", "password": k.TestSecret},
			},
		}},
		"outbounds": []any{map[string]any{"type": "direct", "tag": "direct"}},
	}
	path := filepath.Join(k.Dir, "sb.json")
	data, _ := json.Marshal(cfg)
	os.WriteFile(path, data, 0o600)
	k.core = exec.Command(os.Getenv("SINGBOX"), "run", "-c", path)
	k.core.Stderr = os.Stderr
	if err := k.core.Start(); err != nil {
		k.t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", k.TestPort)); err == nil {
			c.Close()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	k.t.Fatal("sing-box did not start")
}

func (k *Koyun) StopCore() {
	if k.core != nil && k.core.Process != nil {
		k.core.Process.Kill()
		k.core.Wait()
	}
}

// Reconnect simulates KoyunVPN reconnecting: new core, new secrets.
func (k *Koyun) Reconnect() {
	k.StopCore()
	k.TestSecret += "x"
	k.Secret += "x"
	k.startCore()
	k.write()
}

func (k *Koyun) write() {
	port := k.API.Listener.Addr().(*net.TCPAddr).Port
	info := map[string]any{
		"port": port, "secret": k.Secret, "testPort": k.TestPort, "testSecret": k.TestSecret,
		"testUsers": map[string]string{"JP-01": "n0", "US-02": "n1"},
	}
	data, _ := json.Marshal(info)
	k.APIPath = filepath.Join(k.Dir, "api.json")
	if err := os.WriteFile(k.APIPath, data, 0o600); err != nil {
		k.t.Fatal(err)
	}
}

func (k *Koyun) serveAPI(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+k.Secret {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	switch {
	case r.URL.Path == "/version":
		fmt.Fprint(w, `{"version":"sing-box 1.14.4","premium":false}`)
	case r.URL.Path == "/proxies/proxy":
		fmt.Fprintf(w, `{"type":"Selector","now":%q}`, k.Node.Load())
	case r.URL.Path == "/proxies/auto":
		fmt.Fprint(w, `{"type":"URLTest","now":"US-02"}`)
	case strings.HasPrefix(r.URL.Path, "/proxies/"):
		http.NotFound(w, r)
	default:
		http.NotFound(w, r)
	}
}
