package profile

import "testing"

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
