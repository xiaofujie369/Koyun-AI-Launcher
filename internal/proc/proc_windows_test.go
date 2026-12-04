package proc

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// A child started by the program must die with the group too.
func TestJobKillsWholeTree(t *testing.T) {
	g, err := NewGroup()
	if err != nil {
		t.Fatal(err)
	}
	comspec := os.Getenv("ComSpec")
	if _, err := g.Start(Spec{Exe: comspec, Args: []string{"/c", "ping -n 120 127.0.0.1 > nul"}, Env: os.Environ()}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := g.Active(); n < 2 {
		t.Fatalf("want cmd.exe + ping.exe in the job, got %d", n)
	}
	g.Kill()
	if n := g.Active(); n != 0 {
		t.Fatalf("after Kill: %d processes", n)
	}
}

func TestCmdShimRunsInJob(t *testing.T) {
	dir := t.TempDir()
	bat := dir + `\a b.cmd`
	os.WriteFile(bat, []byte("@echo %1> \""+dir+"\\out.txt\"\r\n"), 0o644)
	g, _ := NewGroup()
	defer g.Kill()
	if _, err := g.Start(Spec{Exe: bat, Args: []string{"hello"}, Env: os.Environ()}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50 && g.Active() > 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	out, _ := os.ReadFile(dir + `\out.txt`)
	if string(out) != "hello\r\n" {
		t.Fatalf("shim output %q", out)
	}
}

// A program started outside the job (as a Store app may be) is still counted
// and killed through its tracked install folder.
func TestTrackedFolder(t *testing.T) {
	dir := t.TempDir()
	src, _ := os.ReadFile(os.Getenv("SystemRoot") + `\System32\ping.exe`)
	exe := dir + `\ping.exe`
	if err := os.WriteFile(exe, src, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-n", "120", "127.0.0.1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	time.Sleep(500 * time.Millisecond)
	if pids := Under(dir); len(pids) != 1 || pids[0] != cmd.Process.Pid {
		t.Fatalf("Under = %v, want [%d]", pids, cmd.Process.Pid)
	}
	g, _ := NewGroup()
	g.Track(dir)
	if g.Active() != 1 {
		t.Fatalf("Active = %d", g.Active())
	}
	g.Kill()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("tracked process survived Kill")
	}
}

// Services (session 0) are never reported: only the user's own processes.
func TestFindSkipsOtherSessions(t *testing.T) {
	for _, p := range Find(os.Getenv("SystemRoot") + `\System32`) {
		var s, mine uint32
		windows.ProcessIdToSessionId(uint32(p.PID), &s)
		windows.ProcessIdToSessionId(uint32(os.Getpid()), &mine)
		if s != mine {
			t.Fatalf("%v is in session %d, mine %d", p, s, mine)
		}
	}
}
