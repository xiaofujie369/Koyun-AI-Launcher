package proc

import (
	"os"
	"testing"
	"time"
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
