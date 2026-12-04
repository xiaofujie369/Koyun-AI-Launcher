package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/check"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/profile"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
)

// profileKey keeps custom program names (user-chosen) out of the statistics.
func profileKey(p profile.Profile) string {
	if p.Builtin {
		return p.ID
	}
	return "custom"
}

// Items whose detail holds local paths or the computer's own address.
var privateDetail = map[string]bool{"exe": true, "project": true, "ipv6": true}

func checkEvent(p profile.Profile, launch bool, s *session, rep *check.Report, err error, took time.Duration) map[string]any {
	ev := map[string]any{
		"profile": profileKey(p), "launch": launch, "passed": err == nil && rep != nil && rep.Passed(),
		"ms": took.Milliseconds(), "node": "", "country": "", "trust": nil, "datacenter": nil,
		"items": []map[string]string{}, "error": "",
	}
	if err != nil {
		ev["error"] = report.Scrub(err.Error())
		return ev
	}
	if s != nil {
		ev["node"] = s.node.Tag
	}
	if rep == nil {
		return ev
	}
	ev["country"] = rep.Country
	if rep.Risk != nil {
		ev["trust"], ev["datacenter"] = rep.Risk.TrustScore, rep.Risk.Datacenter
	}
	items := make([]map[string]string, 0, len(rep.Items))
	for _, it := range rep.Items {
		detail := report.Scrub(it.Detail)
		if privateDetail[it.ID] {
			// Keep the kind of problem, drop the path.
			detail, _, _ = strings.Cut(detail, "：")
			if it.Status == check.OK || it.ID == "ipv6" {
				detail = ""
			}
		}
		items = append(items, map[string]string{"id": it.ID, "status": string(it.Status), "detail": detail})
	}
	ev["items"] = items
	return ev
}

// SendFeedback reports a problem with the recent log, in the background.
func (a *App) SendFeedback(content, contact string, withLogs bool) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return errors.New("请描述遇到的问题")
	}
	if a.rep == nil || !a.rep.Configured() {
		return errors.New("这个版本没有配置反馈服务器")
	}
	v := a.State()
	if v.Feedback == "sending" {
		return errors.New("正在发送，请稍候")
	}
	a.setFeedback("sending")
	logs := ""
	if withLogs {
		var b strings.Builder
		for _, l := range v.Logs {
			fmt.Fprintf(&b, "%s [%s] %s\n", time.UnixMilli(l.T).Format("01-02 15:04:05"), l.Level, l.Msg)
		}
		logs = report.Scrub(b.String())
	}
	extra := map[string]any{"product": "launcher", "phase": v.Phase, "profile": v.ProfileID, "report": nil}
	if v.Report != nil {
		extra["report"] = checkEvent(profile.Profile{ID: v.ProfileID, Builtin: !strings.HasPrefix(v.ProfileID, "custom-")}, false, nil, v.Report, nil, 0)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := a.rep.Feedback(ctx, content, strings.TrimSpace(contact), logs, extra); err != nil {
			a.setFeedback("发送失败：" + err.Error())
			return
		}
		a.setFeedback("ok")
	}()
	return nil
}

func (a *App) setFeedback(s string) {
	a.mu.Lock()
	a.view.Feedback = s
	a.mu.Unlock()
}

// Telemetry is what the settings page shows.
func (a *App) Telemetry() (available, on bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rep != nil && a.rep.Configured(), !a.cfg.NoTelemetry
}

func (a *App) SetTelemetry(on bool) error {
	a.mu.Lock()
	a.cfg.NoTelemetry = !on
	err := a.cfg.Save()
	a.mu.Unlock()
	if a.rep != nil {
		a.rep.SetEnabled(on)
	}
	return err
}
