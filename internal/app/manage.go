package app

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/fw"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/koyun"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/proc"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/profile"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
)

type ProfileView struct {
	profile.Profile
	Exe         string `json:"exe"` // resolved
	ExeBase     string `json:"exeBase"`
	Protectable bool   `json:"protectable"`
	Protected   bool   `json:"protected"`
	LastProject string `json:"lastProject"`
}

func (a *App) Profiles() []ProfileView {
	a.mu.Lock()
	list := a.cfg.Profiles()
	projects := make(map[string]string, len(a.cfg.Projects))
	for k, v := range a.cfg.Projects {
		projects[k] = v
	}
	a.mu.Unlock()
	out := make([]ProfileView, 0, len(list))
	for _, p := range list {
		v := ProfileView{Profile: p, Exe: profile.Resolve(p), LastProject: projects[p.ID]}
		if v.Exe != "" {
			v.ExeBase = filepath.Base(v.Exe)
			if p.Kind == profile.KindCLI || p.Kind == profile.KindApp {
				real := profile.RealExe(v.Exe)
				v.Protectable = profile.Protectable(real)
				v.Protected = v.Protectable && fw.Exists(real)
			}
		}
		out = append(out, v)
	}
	return out
}

func (a *App) SetExe(id, path string) error {
	if p, ok := a.profile(id); ok && p.Kind != profile.KindApp && profile.StoreApp(path) {
		return errors.New(profile.ErrStoreApp)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.cfg.Custom {
		if a.cfg.Custom[i].ID == id {
			a.cfg.Custom[i].Exe = path
			return a.cfg.Save()
		}
	}
	a.cfg.ExePaths[id] = path
	return a.cfg.Save()
}

func (a *App) SaveCustom(p profile.Profile) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" || p.Exe == "" {
		return errors.New("请填写名称和程序路径")
	}
	if p.Kind != profile.KindApp {
		p.Kind = profile.KindCLI
	}
	if p.Kind == profile.KindCLI && profile.StoreApp(p.Exe) {
		return errors.New(profile.ErrStoreApp)
	}
	if p.Kind == profile.KindApp {
		p.NeedsProject = false
	}
	if p.CheckURL != "" && !strings.HasPrefix(p.CheckURL, "https://") {
		return errors.New("检测网址需要以 https:// 开头")
	}
	if len(p.OKCodes) == 0 {
		p.OKCodes = []int{200}
	}
	p.ID = fmt.Sprintf("custom-%d", time.Now().UnixNano())
	p.Builtin = false
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Custom = append(a.cfg.Custom, p)
	return a.cfg.Save()
}

func (a *App) DeleteCustom(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.cfg.Custom[:0]
	for _, p := range a.cfg.Custom {
		if p.ID != id {
			out = append(out, p)
		}
	}
	a.cfg.Custom = out
	return a.cfg.Save()
}

// Protect turns the firewall rule for a profile's program on or off. It may
// show a UAC prompt, so it runs in the background and reports to the log.
func (a *App) Protect(id string, on bool) error {
	p, ok := a.profile(id)
	if !ok {
		return errors.New("找不到该程序配置")
	}
	exe := profile.RealExe(profile.Resolve(p))
	if exe == "" || !profile.Protectable(exe) {
		return errors.New("该程序不能单独开启防火墙保护")
	}
	go func() {
		var err error
		if on {
			err = fw.Add(exe)
		} else {
			err = fw.Remove(exe)
		}
		switch {
		case err != nil:
			a.log("error", "防火墙保护设置失败：%v", err)
		case on:
			a.log("ok", "已开启防火墙保护：%s 只能通过启动器联网", exe)
		default:
			a.log("info", "已关闭防火墙保护：%s", exe)
		}
	}()
	return nil
}

// CloseApp quits a desktop app that is already running outside the launcher,
// then starts a session for it.
func (a *App) CloseApp(id string) error {
	p, ok := a.profile(id)
	if !ok || p.Kind != profile.KindApp {
		return errors.New("只有桌面应用可以这样关闭")
	}
	exe := profile.Resolve(p)
	if exe == "" {
		return errors.New("没有找到该程序")
	}
	root := profile.InstallRoot(exe)
	proc.KillUnder(root)
	for i := 0; i < 30 && len(proc.Under(root)) > 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if n := len(proc.Under(root)); n > 0 {
		return fmt.Errorf("还有 %d 个进程没能结束，请在任务管理器里结束后重试", n)
	}
	a.log("info", "已关闭在启动器外运行的 %s", p.Name)
	return a.Launch(id, "")
}

type Settings struct {
	Lang       string `json:"lang"`
	FollowTZ   bool   `json:"followTZ"`
	APIPath    string `json:"apiPath"`
	APIDefault string `json:"apiDefault"`
	Selected   string `json:"selected"`
}

func (a *App) Settings() Settings {
	a.mu.Lock()
	defer a.mu.Unlock()
	return Settings{Lang: a.cfg.Lang, FollowTZ: a.cfg.FollowTZ, APIPath: a.cfg.APIPath, APIDefault: koyun.DefaultPath(), Selected: a.cfg.Selected}
}

func (a *App) SaveSettings(lang string, followTZ bool, apiPath string) error {
	switch lang {
	case "en-US", "en-GB", "ja-JP", "zh-CN":
	default:
		return errors.New("不支持的语言")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Lang, a.cfg.FollowTZ, a.cfg.APIPath = lang, followTZ, strings.TrimSpace(apiPath)
	return a.cfg.Save()
}

// UpdateProxy returns KoyunVPN's local proxy (current selection) when it is
// connected, so update downloads from GitHub go through the node.
func (a *App) UpdateProxy() string {
	info, err := koyun.Load(a.apiPath())
	if err != nil {
		return ""
	}
	addr := fmt.Sprintf("127.0.0.1:%d", info.TestPort)
	c, err := net.DialTimeout("tcp", addr, 500*time.Millisecond)
	if err != nil {
		return ""
	}
	c.Close()
	return fmt.Sprintf("http://%s:%s@%s", koyun.AppUser, info.TestSecret, addr)
}

// Select remembers the program chosen on the home page.
func (a *App) Select(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Selected = id
	return a.cfg.Save()
}

// JSError records an error from the web interface.
func (a *App) JSError(msg string) {
	msg = report.Scrub(msg)
	if len(msg) > 2000 {
		msg = msg[:2000]
	}
	a.log("error", "%s", msg)
	a.event("launcher_error", map[string]any{"where": "ui", "error": msg})
}
