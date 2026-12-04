package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/check"
)

func TestCleanProject(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KAI_TEST_DIR", dir)
	for _, in := range []string{dir, `"` + dir + `"`, "  '" + dir + "'  ", "“" + dir + "”", "%KAI_TEST_DIR%", "$KAI_TEST_DIR", dir + string(filepath.Separator)} {
		got := CleanProject(in)
		if got != filepath.Clean(dir) {
			t.Errorf("CleanProject(%q) = %q", in, got)
		}
		if it := projectItem(got); it.Status != check.OK {
			t.Errorf("%q: %+v", in, it)
		}
	}
	if it := projectItem(CleanProject(`""`)); it.Status != check.Fail || it.Detail == "" {
		t.Errorf("empty: %+v", it)
	}
	f := filepath.Join(dir, "file.txt")
	os.WriteFile(f, nil, 0o600)
	if it := projectItem(f); it.Status != check.Fail {
		t.Errorf("file accepted as folder")
	}
}
