// Package update checks GitHub Releases for a newer launcher and replaces the
// running executable with it.
//
// Releases are published by CI from a v* tag with KoyunAI-<ver>-windows-x64.zip
// and SHA256SUMS. The download is verified against SHA256SUMS before install.
// On Windows a running .exe can be renamed but not overwritten, so install
// renames the current file to .old (removed at the next start) and moves the
// new one into its place.
package update

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const Repo = "xiaofujie369/Koyun-AI-Launcher"

var API = "https://api.github.com/repos/" + Repo + "/releases?per_page=10"

type Release struct {
	Version string `json:"version"`
	Notes   string `json:"notes"`
	Page    string `json:"page"`
	zipURL  string
	zipName string
	sumsURL string
}

// Newer reports whether version a is newer than b ("0.1.10" > "0.1.9";
// a release beats a dev/prerelease of the same number).
func Newer(a, b string) bool {
	na, pa := parse(a)
	nb, pb := parse(b)
	for i := 0; i < 3; i++ {
		if na[i] != nb[i] {
			return na[i] > nb[i]
		}
	}
	return pa == "" && pb != ""
}

func parse(v string) ([3]int, string) {
	v = strings.TrimPrefix(v, "v")
	main, pre, _ := strings.Cut(v, "-")
	var n [3]int
	for i, p := range strings.SplitN(main, ".", 3) {
		n[i], _ = strconv.Atoi(p)
	}
	return n, pre
}

// Latest returns the newest published release (prereleases included: the
// launcher is in testing) that has a Windows zip.
func Latest(ctx context.Context, c *http.Client) (*Release, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, API, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "KoyunAI-updater")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	var list []struct {
		Tag    string `json:"tag_name"`
		Body   string `json:"body"`
		URL    string `json:"html_url"`
		Draft  bool   `json:"draft"`
		Assets []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, err
	}
	var best *Release
	for _, r := range list {
		if r.Draft {
			continue
		}
		rel := &Release{Version: strings.TrimPrefix(r.Tag, "v"), Notes: r.Body, Page: r.URL}
		for _, a := range r.Assets {
			switch {
			case strings.HasSuffix(a.Name, "-windows-x64.zip"):
				rel.zipURL, rel.zipName = a.URL, a.Name
			case a.Name == "SHA256SUMS":
				rel.sumsURL = a.URL
			}
		}
		if rel.zipURL == "" || rel.sumsURL == "" {
			continue
		}
		if best == nil || Newer(rel.Version, best.Version) {
			best = rel
		}
	}
	if best == nil {
		return nil, errors.New("还没有发布版本")
	}
	return best, nil
}

func get(ctx context.Context, c *http.Client, u string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "KoyunAI-updater")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("下载返回 HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

// Download fetches and verifies the release, and unpacks KoyunAI.exe next to
// the running executable as KoyunAI.new.exe. progress gets 0..100.
func Download(ctx context.Context, c *http.Client, rel *Release, exe string, progress func(int)) (string, error) {
	resp, err := get(ctx, c, rel.sumsURL)
	if err != nil {
		return "", err
	}
	want := ""
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 64<<10))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == rel.zipName {
			want = strings.ToLower(f[0])
		}
	}
	resp.Body.Close()
	if want == "" {
		return "", errors.New("校验文件里没有这个安装包")
	}

	dir := filepath.Dir(exe)
	zipPath := filepath.Join(dir, "KoyunAI.update.zip")
	defer os.Remove(zipPath)
	f, err := os.Create(zipPath)
	if err != nil {
		return "", fmt.Errorf("程序所在文件夹不可写，请手动下载：%w", err)
	}
	resp, err = get(ctx, c, rel.zipURL)
	if err != nil {
		f.Close()
		return "", err
	}
	h := sha256.New()
	pr := &progressReader{r: resp.Body, total: resp.ContentLength, fn: progress}
	_, err = io.Copy(io.MultiWriter(f, h), pr)
	resp.Body.Close()
	f.Close()
	if err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != want {
		return "", errors.New("安装包校验失败（SHA256 不一致），已放弃")
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if !strings.EqualFold(filepath.Base(zf.Name), "KoyunAI.exe") {
			continue
		}
		src, err := zf.Open()
		if err != nil {
			return "", err
		}
		out := filepath.Join(dir, "KoyunAI.new.exe")
		dst, err := os.Create(out)
		if err != nil {
			src.Close()
			return "", err
		}
		_, err = io.Copy(dst, src)
		src.Close()
		if cerr := dst.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			os.Remove(out)
			return "", err
		}
		return out, nil
	}
	return "", errors.New("安装包里没有 KoyunAI.exe")
}

type progressReader struct {
	r     io.Reader
	total int64
	done  int64
	last  int
	fn    func(int)
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	p.done += int64(n)
	if p.total > 0 && p.fn != nil {
		if pct := int(p.done * 100 / p.total); pct != p.last {
			p.last = pct
			p.fn(pct)
		}
	}
	return n, err
}

// Install swaps newExe into exe's place; the old file becomes exe+".old".
func Install(exe, newExe string) error {
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(newExe, exe); err != nil {
		os.Rename(old, exe)
		return err
	}
	return nil
}

// Cleanup removes leftovers of a previous update. Call at start.
func Cleanup(exe string) {
	os.Remove(exe + ".old")
	os.Remove(filepath.Join(filepath.Dir(exe), "KoyunAI.new.exe"))
	os.Remove(filepath.Join(filepath.Dir(exe), "KoyunAI.update.zip"))
}

// ---- state machine used by the UI ----

type State struct {
	Current  string   `json:"current"`
	Status   string   `json:"status"` // idle, checking, latest, available, downloading, ready, error
	Latest   *Release `json:"latest"`
	Progress int      `json:"progress"`
	Error    string   `json:"error"`
	Checked  int64    `json:"checked"`
}

type Updater struct {
	current string
	exe     string
	proxy   func() string // KoyunVPN proxy URL, or "" to go direct

	mu    sync.Mutex
	state State
	rel   *Release
}

func NewUpdater(current, exe string, proxy func() string) *Updater {
	return &Updater{current: current, exe: exe, proxy: proxy, state: State{Current: current, Status: "idle"}}
}

func (u *Updater) State() State {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.state
}

func (u *Updater) set(f func(*State)) {
	u.mu.Lock()
	f(&u.state)
	u.mu.Unlock()
}

// client goes through KoyunVPN when it is connected (GitHub is slow or blocked
// from some networks), otherwise direct.
func (u *Updater) client() *http.Client {
	tr := &http.Transport{Proxy: nil}
	if p := u.proxy(); p != "" {
		if pu, err := url.Parse(p); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Timeout: 10 * time.Minute, Transport: tr}
}

// Check looks for a newer release in the background.
func (u *Updater) Check() {
	u.mu.Lock()
	if s := u.state.Status; s == "checking" || s == "downloading" || s == "ready" {
		u.mu.Unlock()
		return
	}
	u.state.Status, u.state.Error = "checking", ""
	u.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rel, err := Latest(ctx, u.client())
		u.mu.Lock()
		defer u.mu.Unlock()
		u.state.Checked = time.Now().UnixMilli()
		switch {
		case err != nil:
			u.state.Status, u.state.Error = "error", "检查更新失败："+err.Error()
		case Newer(rel.Version, u.current):
			u.rel, u.state.Latest, u.state.Status = rel, rel, "available"
		default:
			u.state.Latest, u.state.Status = rel, "latest"
		}
	}()
}

// Download fetches the available release in the background.
func (u *Updater) Download() error {
	u.mu.Lock()
	rel := u.rel
	if u.state.Status != "available" && u.state.Status != "error" || rel == nil {
		u.mu.Unlock()
		return errors.New("没有可下载的新版本")
	}
	u.state.Status, u.state.Progress, u.state.Error = "downloading", 0, ""
	u.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		newExe, err := Download(ctx, u.client(), rel, u.exe, func(p int) { u.set(func(s *State) { s.Progress = p }) })
		if err == nil {
			err = Install(u.exe, newExe)
		}
		if err != nil {
			u.set(func(s *State) { s.Status, s.Error = "error", "更新失败："+err.Error() })
			return
		}
		u.set(func(s *State) { s.Status, s.Progress = "ready", 100 })
	}()
	return nil
}

// Ready reports whether the new version is installed and a restart is due.
func (u *Updater) Ready() bool { return u.State().Status == "ready" }
