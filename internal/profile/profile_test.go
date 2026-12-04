package profile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStoreApp(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\Users\a\AppData\Local\Microsoft\WindowsApps\claude.exe`:                          true,
		`C:\Program Files\WindowsApps\Claude_18.19841.1.0_x64__pzs8sxrjxfjjc\app\claude.exe`: true,
		`C:\Users\a\.local\bin\claude.exe`:                                                   false,
		`C:\Users\a\AppData\Roaming\npm\claude.cmd`:                                          false,
	} {
		if StoreApp(p) != want {
			t.Errorf("StoreApp(%q) != %v", p, want)
		}
	}
	if Resolve(Profile{ID: "claude-code", Exe: `C:\Program Files\WindowsApps\x\claude.exe`}) != "" {
		t.Error("store app accepted")
	}
}

func TestStoreAppKinds(t *testing.T) {
	dir := t.TempDir()
	exe := dir + "/WindowsApps/Claude_1_x64__id/app/claude.exe"
	os.MkdirAll(dir+"/WindowsApps/Claude_1_x64__id/app", 0o755)
	os.WriteFile(exe, nil, 0o755)
	if Resolve(Profile{ID: "x", Kind: KindCLI, Exe: exe}) != "" {
		t.Error("store app accepted as CLI")
	}
	if Resolve(Profile{ID: "x", Kind: KindApp, Exe: exe}) != exe {
		t.Error("store app rejected as desktop app")
	}
	if got := InstallRoot(exe); got != filepath.FromSlash(dir+"/WindowsApps/Claude_1_x64__id") {
		t.Errorf("InstallRoot = %q", got)
	}
	if got := InstallRoot(filepath.FromSlash("/opt/x/bin/app")); got != filepath.FromSlash("/opt/x/bin") {
		t.Errorf("InstallRoot plain = %q", got)
	}
}
