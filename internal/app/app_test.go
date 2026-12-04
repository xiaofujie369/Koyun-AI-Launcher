package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/check"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/profile"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/testkit"
)

// These tests reach claude.ai / api.anthropic.com through a direct sing-box
// outbound, so they need internet access from a supported region.

func TestMain(m *testing.M) {
	GuardTick, TraceInterval = 300*time.Millisecond, 2*time.Second
	// CI runners sit on flagged datacenter IPs; IP quality is not what these tests check.
	check.RiskAPI = ""
	os.Exit(m.Run())
}

func setup(t *testing.T) (*testkit.Koyun, *App, string) {
	if os.Getenv("KOYUN_NET_TESTS") == "" {
		t.Skip("KOYUN_NET_TESTS not set")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("LOCALAPPDATA", t.TempDir())
	k := testkit.Start(t)
	events := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(events.Close)
	envFile := filepath.Join(t.TempDir(), "env.txt")
	cfg := &Config{APIPath: k.APIPath, Lang: "en-US", FollowTZ: true, Projects: map[string]string{}, ExePaths: map[string]string{}}
	exe, args := "/bin/sh", []string{"-c", "env > " + envFile + "; sleep 300"}
	if runtime.GOOS == "windows" {
		bat := filepath.Join(t.TempDir(), "fake.cmd")
		os.WriteFile(bat, []byte("@set > \""+envFile+"\"\r\n@ping -n 300 127.0.0.1 > nul\r\n"), 0o644)
		exe, args = bat, nil
	}
	cfg.Custom = []profile.Profile{{
		ID: "fake", Name: "Fake CLI", Kind: profile.KindCLI, Exe: exe, Args: args,
		CheckURL: "https://api.anthropic.com/v1/models", CheckHeaders: map[string]string{"anthropic-version": "2023-06-01"},
		OKCodes: []int{200, 401},
	}}
	a := &App{cfg: cfg, view: View{Phase: Idle}, rep: report.New(events.URL, "k", t.TempDir(), "test")}
	a.rep.SetEnabled(true)
	return k, a, envFile
}

func waitPhase(t *testing.T, a *App, want Phase, d time.Duration) View {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if v := a.State(); v.Phase == want {
			return v
		}
		time.Sleep(100 * time.Millisecond)
	}
	v := a.State()
	t.Fatalf("phase %s, want %s; report=%+v logs=%+v", v.Phase, want, v.Report, v.Logs)
	return v
}

func launch(t *testing.T, a *App) (View, int) {
	t.Helper()
	if err := a.Launch("fake", ""); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, Checking, time.Second)
	v := waitPhase(t, a, Running, 40*time.Second)
	a.mu.Lock()
	pid := a.sess.group.PIDs()[0]
	a.mu.Unlock()
	return v, pid
}

func TestLaunchAndReconnectEndsSession(t *testing.T) {
	k, a, envFile := setup(t)
	v, pid := launch(t, a)
	if !v.Report.Passed() || v.Report.ExitIP == "" {
		t.Fatalf("report: %+v", v.Report)
	}
	time.Sleep(300 * time.Millisecond)
	env, _ := os.ReadFile(envFile)
	for _, want := range []string{"HTTPS_PROXY=http://127.0.0.1:", "TZ=" + v.Report.Timezone, "LANG=en_US.UTF-8"} {
		if !strings.Contains(string(env), want) {
			t.Errorf("child env lacks %q", want)
		}
	}
	if strings.Contains(string(env), k.TestSecret) {
		t.Error("KoyunVPN secret leaked into the child environment")
	}
	if !alive(pid) {
		t.Fatal("program not running")
	}

	start := time.Now()
	k.Reconnect()
	v = waitPhase(t, a, Idle, 5*time.Second)
	t.Logf("session ended %v after reconnect: %s", time.Since(start), v.EndReason)
	if v.EndOK || !strings.Contains(v.EndReason, "KoyunVPN") {
		t.Fatalf("end reason: %q ok=%v", v.EndReason, v.EndOK)
	}
	time.Sleep(200 * time.Millisecond)
	if alive(pid) {
		t.Fatal("program still running after session end")
	}
	var types []string
	for _, e := range a.rep.Pending() {
		types = append(types, e.Type)
		if e.Type == "check_done" {
			for _, it := range e.Data["items"].([]map[string]string) {
				if it["id"] == "exe" && it["detail"] != "" {
					t.Error("program path reported")
				}
			}
		}
	}
	if strings.Join(types, ",") != "check_done,session_start,session_end" {
		t.Fatalf("events: %v", types)
	}
}

func TestCoreDownEndsSession(t *testing.T) {
	k, a, _ := setup(t)
	_, pid := launch(t, a)
	k.API.Close() // kernel gone, api.json left behind (KoyunVPN does not delete it)
	k.StopCore()
	v := waitPhase(t, a, Idle, 5*time.Second)
	if v.EndOK || !strings.Contains(v.EndReason, "没有响应") {
		t.Fatalf("end reason: %q", v.EndReason)
	}
	time.Sleep(200 * time.Millisecond)
	if alive(pid) {
		t.Fatal("program still running")
	}
}

func TestShutdownKillsProgram(t *testing.T) {
	_, a, _ := setup(t)
	_, pid := launch(t, a)
	time.Sleep(2500 * time.Millisecond) // one exit-IP re-check passes
	if a.State().Phase != Running {
		t.Fatalf("session ended early: %+v", a.State().EndReason)
	}
	a.Shutdown()
	time.Sleep(200 * time.Millisecond)
	if alive(pid) || a.State().Phase != Idle {
		t.Fatal("shutdown did not end the session")
	}
}

func TestFailedCheckBlocksLaunch(t *testing.T) {
	_, a, _ := setup(t)
	a.cfg.Custom[0].CheckURL = "https://127.0.0.1:1/"
	if err := a.Launch("fake", ""); err != nil {
		t.Fatal(err)
	}
	waitPhase(t, a, Checking, time.Second)
	v := waitPhase(t, a, Idle, 40*time.Second)
	if v.Report == nil || v.Report.Passed() || a.sess != nil {
		t.Fatalf("launch must be blocked: %+v", v.Report)
	}
}
