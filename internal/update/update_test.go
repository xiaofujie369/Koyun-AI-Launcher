package update

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.1.10", "0.1.9", true}, {"0.1.9", "0.1.10", false}, {"0.2.0", "0.1.99", true},
		{"0.1.0", "0.1.0", false}, {"0.1.0", "0.0.0-dev.abc1234", true}, {"0.1.1", "dev", true},
		{"0.1.0", "0.1.0-test1", true}, {"0.1.0-test1", "0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q,%q)=%v", c.a, c.b, got)
		}
	}
}

// Full path: list releases, download, verify, install, keep the old file aside.
func TestCheckDownloadInstall(t *testing.T) {
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	w, _ := zw.Create("KoyunAI.exe")
	w.Write([]byte("new-binary"))
	zw.Close()
	sum := sha256.Sum256(zbuf.Bytes())
	tamper := false

	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/releases", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `[
		 {"tag_name":"v0.3.0","draft":true,"assets":[{"name":"KoyunAI-0.3.0-windows-x64.zip","browser_download_url":"%[1]s/x"},{"name":"SHA256SUMS","browser_download_url":"%[1]s/x"}]},
		 {"tag_name":"v0.2.0","draft":false,"html_url":"p","body":"notes","assets":[{"name":"KoyunAI-0.2.0-windows-x64.zip","browser_download_url":"%[1]s/zip"},{"name":"SHA256SUMS","browser_download_url":"%[1]s/sums"}]},
		 {"tag_name":"v0.1.5","draft":false,"assets":[]}]`, srv.URL)
	})
	mux.HandleFunc("/sums", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  KoyunAI-0.2.0-windows-x64.zip\n%s  KoyunAI.exe\n", hex.EncodeToString(sum[:]), "00")
	})
	mux.HandleFunc("/zip", func(w http.ResponseWriter, r *http.Request) {
		b := zbuf.Bytes()
		if tamper {
			b = append([]byte{}, b...)
			b[len(b)-1] ^= 1
		}
		w.Write(b)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	API = srv.URL + "/releases"

	dir := t.TempDir()
	exe := filepath.Join(dir, "KoyunAI.exe")
	os.WriteFile(exe, []byte("old-binary"), 0o755)
	u := NewUpdater("0.1.0", exe, func() string { return "" })

	wait := func(want string) State {
		for i := 0; i < 100; i++ {
			if s := u.State(); s.Status == want {
				return s
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("status %+v, want %s", u.State(), want)
		return State{}
	}
	u.Check()
	s := wait("available")
	if s.Latest.Version != "0.2.0" {
		t.Fatalf("picked %+v (drafts must be skipped)", s.Latest)
	}

	tamper = true
	u.Download()
	if s := wait("error"); s.Error == "" {
		t.Fatal("tampered download must fail")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old-binary" {
		t.Fatal("exe replaced by a tampered download")
	}

	tamper = false
	u.Download()
	wait("ready")
	if b, _ := os.ReadFile(exe); string(b) != "new-binary" {
		t.Fatalf("exe = %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old-binary" {
		t.Fatal("old exe not kept aside")
	}
	Cleanup(exe)
	if _, err := os.Stat(exe + ".old"); err == nil {
		t.Fatal("cleanup left .old")
	}

	u2 := NewUpdater("0.2.0", exe, func() string { return "" })
	u2.Check()
	for i := 0; i < 100 && u2.State().Status == "checking"; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if u2.State().Status != "latest" {
		t.Fatalf("same version: %+v", u2.State())
	}
}
