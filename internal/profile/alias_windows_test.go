package profile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Runners usually have some Store alias (winget, python…); skip if not.
func TestAliasTarget(t *testing.T) {
	aliases, _ := filepath.Glob(filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "WindowsApps", "*.exe"))
	if len(aliases) == 0 {
		t.Skip("no execution alias on this machine")
	}
	found := false
	for _, a := range aliases {
		tgt := AliasTarget(a)
		t.Logf("%s -> %s", a, tgt)
		if tgt != "" {
			found = true
			if !strings.Contains(strings.ToLower(tgt), ".exe") {
				t.Errorf("odd target %q", tgt)
			}
			if !appExists(a) {
				t.Errorf("appExists(%q) = false", a)
			}
		}
	}
	if !found {
		t.Error("no alias resolved")
	}
	if AliasTarget(os.Getenv("ComSpec")) != "" {
		t.Error("cmd.exe reported as alias")
	}
}
