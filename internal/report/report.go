// Package report sends anonymous usage events and user feedback to the Koyun
// admin (same API as KoyunVPN, see koyun_vpn docs/后台接口说明.md).
//
// The server URL and key are injected at build time (GitHub Secrets). Builds
// without them, and users who turn it off in Settings, send nothing.
package report

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

type Event struct {
	Type string         `json:"type"`
	TS   int64          `json:"ts"`
	Data map[string]any `json:"data"`
}

type Device struct {
	ID          string `json:"id"`
	Product     string `json:"product"`
	Platform    string `json:"platform"`
	OSVersion   string `json:"os_version"`
	AppVersion  string `json:"app_version"`
	CoreVersion string `json:"core_version"`
	Locale      string `json:"locale"`
}

type Reporter struct {
	url, key string
	dir      string
	http     *http.Client

	mu      sync.Mutex
	device  Device
	pending []Event
	enabled bool
	kick    chan struct{}
}

const (
	maxPending = 500
	batchSize  = 50
)

// New returns a reporter; Enabled() is false when url/key are empty.
func New(url, key, dataDir, version string) *Reporter {
	r := &Reporter{
		url: strings.TrimRight(url, "/"), key: key, dir: dataDir,
		http: &http.Client{Timeout: 15 * time.Second},
		kick: make(chan struct{}, 1),
	}
	r.device = Device{
		ID: r.deviceID(), Product: "launcher", Platform: platform(),
		OSVersion: osVersion(), AppVersion: version, Locale: locale(),
	}
	r.load()
	return r
}

func (r *Reporter) Configured() bool { return r.url != "" && r.key != "" }

// SetEnabled follows the user's setting.
func (r *Reporter) SetEnabled(on bool) {
	r.mu.Lock()
	r.enabled = on && r.Configured()
	if !r.enabled {
		r.pending = nil
	}
	r.mu.Unlock()
}

func (r *Reporter) SetCoreVersion(v string) {
	r.mu.Lock()
	r.device.CoreVersion = v
	r.mu.Unlock()
}

func (r *Reporter) Event(typ string, data map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.enabled {
		return
	}
	if data == nil {
		data = map[string]any{}
	}
	r.pending = append(r.pending, Event{Type: typ, TS: time.Now().Unix(), Data: data})
	if len(r.pending) > maxPending {
		r.pending = r.pending[len(r.pending)-maxPending:]
	}
	if len(r.pending) >= 20 || typ == "session_end" || typ == "launcher_error" {
		select {
		case r.kick <- struct{}{}:
		default:
		}
	}
}

// Run flushes every minute, or sooner when kicked. Call once in a goroutine.
func (r *Reporter) Run() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-r.kick:
		}
		r.Flush(context.Background())
	}
}

// Flush sends pending events; on failure they stay for the next try.
func (r *Reporter) Flush(ctx context.Context) {
	for {
		r.mu.Lock()
		if !r.enabled || len(r.pending) == 0 {
			r.save()
			r.mu.Unlock()
			return
		}
		n := min(len(r.pending), batchSize)
		batch := append([]Event(nil), r.pending[:n]...)
		dev := r.device
		r.mu.Unlock()

		if err := r.post(ctx, "/api/v1/client/events", map[string]any{"device": dev, "events": batch}); err != nil {
			r.mu.Lock()
			r.save()
			r.mu.Unlock()
			return
		}
		r.mu.Lock()
		if len(r.pending) >= n {
			r.pending = r.pending[n:]
		}
		r.mu.Unlock()
	}
}

// Feedback sends a user report right away.
func (r *Reporter) Feedback(ctx context.Context, content, contact, logs string, extra map[string]any) error {
	if !r.Configured() {
		return fmt.Errorf("这个版本没有配置反馈服务器")
	}
	r.mu.Lock()
	dev := r.device
	r.mu.Unlock()
	body := map[string]any{"device": dev, "content": content, "contact": contact, "email": nil, "extra": extra}
	if logs != "" {
		body["logs"] = logs
	} else {
		body["logs"] = nil
	}
	return r.post(ctx, "/api/v1/client/feedback", body)
}

func (r *Reporter) post(ctx context.Context, path string, body any) error {
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Koyun-Key", r.key)
	req.Header.Set("X-Koyun-Device", r.device.ID)
	req.Header.Set("User-Agent", "KoyunAI/"+r.device.AppVersion)
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("服务器返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (r *Reporter) deviceID() string {
	path := filepath.Join(r.dir, "device.id")
	if b, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(b))) == 32 {
		return strings.TrimSpace(string(b))
	}
	b := make([]byte, 16)
	rand.Read(b)
	id := hex.EncodeToString(b)
	os.MkdirAll(r.dir, 0o700)
	os.WriteFile(path, []byte(id), 0o600)
	return id
}

func (r *Reporter) pendingPath() string { return filepath.Join(r.dir, "pending-events.json") }

func (r *Reporter) load() {
	if b, err := os.ReadFile(r.pendingPath()); err == nil {
		json.Unmarshal(b, &r.pending)
	}
}

// save must be called with r.mu held.
func (r *Reporter) save() {
	if len(r.pending) == 0 {
		os.Remove(r.pendingPath())
		return
	}
	b, _ := json.Marshal(r.pending)
	os.WriteFile(r.pendingPath(), b, 0o600)
}

var (
	urlQuery = regexp.MustCompile(`(https?://[^\s?#]+)[?#][^\s]*`)
	homeDir  = func() string { h, _ := os.UserHomeDir(); return h }()
)

// Scrub removes things that identify the user from text sent to the server:
// the home folder (contains the Windows user name) and URL query strings
// (login links carry one-time codes).
func Scrub(s string) string {
	if homeDir != "" {
		s = strings.ReplaceAll(s, homeDir, "%USERPROFILE%")
	}
	return urlQuery.ReplaceAllString(s, "$1?…")
}

// Pending returns a copy of the unsent events (for tests and diagnostics).
func (r *Reporter) Pending() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.pending...)
}
