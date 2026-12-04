package fw

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// Needs an elevated shell with Windows Firewall on (GitHub Actions runners are admin).
func TestRuleBlocksDirectButAllowsLoopback(t *testing.T) {
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("not elevated")
	}
	// Copy curl so the rule cannot touch the system copy.
	exe := filepath.Join(t.TempDir(), "curl-test.exe")
	src, _ := os.ReadFile(filepath.Join(os.Getenv("SystemRoot"), "System32", "curl.exe"))
	os.WriteFile(exe, src, 0o755)

	run := func(url string) error {
		return exec.Command(exe, "-s", "-o", "NUL", "-m", "8", url).Run()
	}
	if err := run("https://www.cloudflare.com/cdn-cgi/trace"); err != nil {
		t.Skipf("no direct internet on this runner: %v", err)
	}
	if err := AddDirect(exe); err != nil {
		t.Fatal(err)
	}
	defer RemoveDirect(exe)
	if !Exists(exe) {
		t.Fatal("rule not found after add")
	}
	if err := run("https://www.cloudflare.com/cdn-cgi/trace"); err == nil {
		t.Fatal("direct connection still allowed with the rule on")
	}

	srv := &http.Server{Addr: "127.0.0.1:18765", Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") })}
	go srv.ListenAndServe()
	defer srv.Close()
	out, err := exec.Command(exe, "-s", "-m", "5", "http://127.0.0.1:18765/").Output()
	if err != nil || strings.TrimSpace(string(out)) != "ok" {
		t.Fatalf("loopback blocked: %q %v", out, err)
	}

	if err := RemoveDirect(exe); err != nil {
		t.Fatal(err)
	}
	if err := run("https://www.cloudflare.com/cdn-cgi/trace"); err != nil {
		t.Fatalf("still blocked after remove: %v", err)
	}
}
