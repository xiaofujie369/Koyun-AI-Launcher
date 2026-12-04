// Package app is the launcher core: pre-launch checks, launching, guarding and
// ending a session. The UI only reads State() and calls the action methods.
package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/check"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/fw"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/koyun"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/proc"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/profile"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/relay"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
)

type Phase string

const (
	Idle     Phase = "idle"
	Checking Phase = "checking"
	Running  Phase = "running"
)

// Guard timing. Variables so tests can shorten them.
var (
	GuardTick     = 1500 * time.Millisecond
	TraceInterval = 30 * time.Second
	SleepJump     = 10 * time.Second
)

type LogLine struct {
	T     int64  `json:"t"`
	Level string `json:"level"`
	Msg   string `json:"msg"`
}

type KoyunView struct {
	Connected bool   `json:"connected"`
	Version   string `json:"version"`
	Node      string `json:"node"`
	Error     string `json:"error"`
}

type View struct {
	Phase       Phase            `json:"phase"`
	ProfileID   string           `json:"profileID"`
	ProfileName string           `json:"profileName"`
	Project     string           `json:"project"`
	Koyun       KoyunView        `json:"koyun"`
	Report      *check.Report    `json:"report"`
	ReportFor   string           `json:"reportFor"`
	StartedAt   int64            `json:"startedAt"`
	Protected   bool             `json:"protected"`
	EndReason   string           `json:"endReason"`
	EndOK       bool             `json:"endOK"`
	Hosts       []relay.HostStat `json:"hosts"`
	Logs        []LogLine        `json:"logs"`
	Recent      []string         `json:"recent"`
	Feedback    string           `json:"feedback"` // "", "sending", "ok", or an error message
}

type session struct {
	profile profile.Profile
	info    *koyun.Info
	client  *koyun.Client
	node    koyun.Node
	relay   *relay.Relay
	group   *proc.Group
	exitIP  string
	country string
	tz      string
	started time.Time
	cancel  context.CancelFunc
}

type App struct {
	rep  *report.Reporter // nil: reporting not built in
	mu   sync.Mutex
	cfg  *Config
	view View
	logs []LogLine
	sess *session
	busy bool
}

func New(cfg *Config, rep *report.Reporter) *App {
	a := &App{cfg: cfg, rep: rep, view: View{Phase: Idle}}
	if rep != nil {
		rep.SetEnabled(!cfg.NoTelemetry)
		go rep.Run()
		rep.Event("launcher_start", nil)
	}
	go a.pollKoyun()
	return a
}

func (a *App) event(typ string, data map[string]any) {
	if a.rep != nil {
		a.rep.Event(typ, data)
	}
}

func (a *App) Config() *Config { return a.cfg }

func (a *App) apiPath() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.APIPath != "" {
		return a.cfg.APIPath
	}
	return koyun.DefaultPath()
}

func (a *App) lang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Lang
}

func (a *App) profile(id string) (profile.Profile, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Profile(id)
}

func (a *App) log(level, format string, args ...any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.logs = append(a.logs, LogLine{T: time.Now().UnixMilli(), Level: level, Msg: fmt.Sprintf(format, args...)})
	if len(a.logs) > 300 {
		a.logs = a.logs[len(a.logs)-300:]
	}
}

func (a *App) State() View {
	a.mu.Lock()
	v := a.view
	v.Logs = append([]LogLine(nil), a.logs...)
	v.Recent = append([]string(nil), a.cfg.Recent...)
	s := a.sess
	a.mu.Unlock()
	if s != nil {
		v.Hosts = s.relay.Hosts(40)
	}
	return v
}

func (a *App) pollKoyun() {
	for {
		a.mu.Lock()
		idle := a.sess == nil && !a.busy
		a.mu.Unlock()
		if idle {
			kv := a.koyunStatus()
			a.mu.Lock()
			if a.sess == nil && !a.busy {
				a.view.Koyun = kv
			}
			a.mu.Unlock()
		}
		time.Sleep(3 * time.Second)
	}
}

func (a *App) koyunStatus() KoyunView {
	info, err := koyun.Load(a.apiPath())
	if err != nil {
		return KoyunView{Error: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := koyun.NewClient(info)
	ver, err := c.Version(ctx)
	if err != nil {
		return KoyunView{Error: "KoyunVPN 未连接"}
	}
	if a.rep != nil {
		a.rep.SetCoreVersion(ver)
	}
	node, err := c.CurrentNode(ctx)
	if err != nil {
		return KoyunView{Connected: true, Version: ver, Error: err.Error()}
	}
	return KoyunView{Connected: true, Version: ver, Node: node.Tag}
}

// Check runs the pre-launch checks for a profile without launching.
func (a *App) Check(id, project string) error { return a.begin(id, project, false) }

// Launch runs the checks and, if all pass, starts the program.
func (a *App) Launch(id, project string) error { return a.begin(id, project, true) }

// CleanProject accepts what users paste: Explorer's "Copy as path" adds
// quotes, and paths may contain %USERPROFILE% style variables.
func CleanProject(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"'“”`)
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = os.ExpandEnv(expandWinVars(p))
	return filepath.Clean(p)
}

// expandWinVars turns %NAME% into ${NAME} for os.ExpandEnv.
func expandWinVars(p string) string {
	var b strings.Builder
	for {
		i := strings.IndexByte(p, '%')
		if i < 0 {
			break
		}
		j := strings.IndexByte(p[i+1:], '%')
		if j <= 0 {
			break
		}
		b.WriteString(p[:i])
		b.WriteString("${" + p[i+1:i+1+j] + "}")
		p = p[i+2+j:]
	}
	b.WriteString(p)
	return b.String()
}

func projectItem(project string) check.Item {
	it := check.Item{ID: "project", Name: "项目文件夹", Status: check.Fail}
	if project == "" {
		it.Detail = "还没有选择项目文件夹：点「浏览…」选择，或粘贴文件夹路径"
		return it
	}
	st, err := os.Stat(project)
	switch {
	case err != nil:
		it.Detail = "找不到这个文件夹：" + project
	case !st.IsDir():
		it.Detail = "这是一个文件，不是文件夹：" + project
	default:
		it.Status, it.Detail = check.OK, project
	}
	return it
}

func (a *App) begin(id, project string, launch bool) error {
	project = CleanProject(project)
	p, ok := a.profile(id)
	if !ok {
		return errors.New("找不到该程序配置")
	}
	a.mu.Lock()
	if a.sess != nil || a.busy {
		a.mu.Unlock()
		return errors.New("已有会话在运行，请先结束")
	}
	a.busy = true
	a.view.Phase = Checking
	a.view.ProfileID, a.view.ProfileName, a.view.Project = p.ID, p.Name, project
	a.view.Report, a.view.ReportFor, a.view.EndReason = nil, p.ID, ""
	a.mu.Unlock()
	go a.run(p, project, launch)
	return nil
}

func (a *App) setIdle() {
	a.mu.Lock()
	a.busy = false
	a.view.Phase = Idle
	a.mu.Unlock()
}

func (a *App) run(p profile.Profile, project string, launch bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	a.log("info", "开始检测：%s", p.Name)
	began := time.Now()
	s, rep, err := a.prepare(ctx, p, project)
	a.event("check_done", checkEvent(p, launch, s, rep, err, time.Since(began)))
	a.mu.Lock()
	a.view.Report = rep
	if s != nil {
		a.view.Koyun = KoyunView{Connected: true, Node: s.node.Tag}
	}
	a.mu.Unlock()
	if err != nil {
		a.log("error", "%v", err)
		a.setIdle()
		return
	}
	if !rep.Passed() {
		s.relay.Close()
		a.log("error", "检测未通过，没有启动 %s", p.Name)
		a.setIdle()
		return
	}
	if !launch {
		s.relay.Close()
		a.log("ok", "检测全部通过")
		a.setIdle()
		return
	}
	if err := a.start(s, project); err != nil {
		s.relay.Close()
		a.log("error", "%v", err)
		a.event("launcher_error", map[string]any{"where": "start:" + profileKey(p), "error": report.Scrub(err.Error())})
		a.setIdle()
		return
	}
}

// prepare resolves KoyunVPN, pins the node, opens the relay and runs the checks.
func (a *App) prepare(ctx context.Context, p profile.Profile, project string) (*session, *check.Report, error) {
	info, err := koyun.Load(a.apiPath())
	if err != nil {
		return nil, nil, err
	}
	client := koyun.NewClient(info)
	if _, err := client.Version(ctx); err != nil {
		return nil, nil, errors.New("KoyunVPN 内核没有响应，请在 KoyunVPN 里重新连接")
	}
	node, err := client.CurrentNode(ctx)
	if err != nil {
		return nil, nil, err
	}
	a.log("info", "锁定节点：%s", node.Tag)
	r, err := relay.Start(relay.Upstream{Addr: fmt.Sprintf("127.0.0.1:%d", info.TestPort), User: node.User, Pass: info.TestSecret})
	if err != nil {
		return nil, nil, err
	}
	s := &session{profile: p, info: info, client: client, node: node, relay: r, started: time.Now()}

	var target *check.Target
	if p.CheckURL != "" {
		target = &check.Target{URL: p.CheckURL, Headers: p.CheckHeaders, OKCodes: p.OKCodes}
	}
	rep := check.Run(ctx, r.URL(), target)
	s.exitIP, s.country = rep.ExitIP, rep.Country
	a.mu.Lock()
	followTZ := a.cfg.FollowTZ
	a.mu.Unlock()
	if followTZ {
		s.tz = rep.Timezone
	}

	items := []check.Item{{ID: "node", Name: "KoyunVPN 节点", Status: check.OK, Detail: node.Tag + "（本次会话锁定，不随自动选择切换）"}}
	exe := profile.Resolve(p)
	if exe == "" {
		detail := "没有找到 " + p.Name + "，请在「程序」页指定路径"
		switch {
		case profile.StoreApp(p.Exe):
			detail = profile.ErrStoreApp
		case p.ID == profile.ChatGPTDesktopID:
			detail = "没有找到 ChatGPT 桌面版。请从微软商店安装；已安装仍找不到时，请在「反馈问题」页提交"
		case p.ID == profile.ClaudeDesktopID:
			detail = "没有找到 Claude 桌面版。可从微软商店或 claude.ai/download 安装"
		}
		items = append(items, check.Item{ID: "exe", Name: "程序", Status: check.Fail, Detail: detail})
	} else {
		items = append(items, check.Item{ID: "exe", Name: "程序", Status: check.OK, Detail: exe})
		if p.Kind == profile.KindCLI || p.Kind == profile.KindApp {
			items = append(items, protectionItem(profile.RealExe(exe)))
		}
		if p.Kind == profile.KindApp {
			root := profile.InstallRoot(exe)
			if procs := proc.Find(root); len(procs) > 0 {
				names := map[string]int{}
				var order []string
				for _, pr := range procs {
					n := filepath.Base(pr.Path)
					if names[n] == 0 {
						order = append(order, n)
					}
					names[n]++
				}
				var list []string
				for _, n := range order {
					list = append(list, fmt.Sprintf("%s ×%d", n, names[n]))
				}
				a.log("info", "安装目录 %s 下仍在运行：%v", root, procs)
				items = append(items, check.Item{ID: "running", Name: "程序状态", Status: check.Fail,
					Detail: fmt.Sprintf("%s 已经在运行（%s），新启动的会交给它、不走启动器的网络。请先完全退出：右键右下角托盘图标 →「退出」，或点下方「关闭并重试」", p.Name, strings.Join(list, "、"))})
			}
		}
	}
	if p.NeedsProject {
		if it := projectItem(project); it.Status != check.OK {
			items = append(items, it)
		}
	}
	if s.tz != "" {
		items = append(items, check.Item{ID: "tz", Name: "时区 / 语言", Status: check.OK, Detail: fmt.Sprintf("程序将使用 %s · %s", s.tz, a.lang())})
	}
	rep.Items = append(items, rep.Items...)
	return s, rep, nil
}

func protectionItem(exe string) check.Item {
	it := check.Item{ID: "firewall", Name: "防火墙保护"}
	switch {
	case !profile.Protectable(exe):
		it.Status, it.Detail = check.Warn, filepath.Base(exe)+" 是通用运行环境，不能单独加防火墙规则；只靠代理保护"
	case fw.Exists(exe):
		it.Status, it.Detail = check.OK, "已开启：该程序只能通过启动器联网"
	default:
		it.Status, it.Detail = check.Warn, "未开启：程序忽略代理设置时可能直连。可在「程序」页开启"
	}
	return it
}

func (a *App) start(s *session, project string) error {
	p := s.profile
	exe := profile.Resolve(p)
	group, err := proc.NewGroup()
	if err != nil {
		return err
	}
	s.group = group
	env := BuildEnv(os.Environ(), s.relay.URL(), s.tz, a.lang(), p.Env)
	spec := proc.Spec{Exe: exe, Args: p.Args, Env: env}
	switch p.Kind {
	case profile.KindBrowser:
		spec.Args = a.browserArgs(s, []string{check.CheckPage, "https://claude.ai/"})
	case profile.KindApp:
		spec.Args = append(append([]string(nil), p.Args...), profile.AppArgs(s.relay.URL(), a.lang())...)
		spec.Loose = true
		// WebView2-based apps ignore their command line but read this variable.
		spec.Env = setEnv(spec.Env, "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", strings.Join(profile.AppArgs(s.relay.URL(), a.lang()), " "))
		group.Track(profile.InstallRoot(exe))
	default:
		spec.Dir, spec.NewConsole, spec.Title = project, true, "Koyun AI · "+p.Name
	}
	if _, err := group.Start(spec); err != nil {
		group.Kill()
		return err
	}
	real := profile.RealExe(exe)
	protected := (p.Kind == profile.KindCLI || p.Kind == profile.KindApp) && profile.Protectable(real) && fw.Exists(real)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	a.mu.Lock()
	a.sess = s
	a.busy = false
	a.view.Phase = Running
	a.view.StartedAt = time.Now().UnixMilli()
	a.view.Protected = protected
	if p.NeedsProject {
		a.cfg.Projects[p.ID] = project
		a.cfg.addRecent(project)
	}
	a.cfg.Save()
	a.mu.Unlock()
	a.log("ok", "已启动 %s（出口 %s）", p.Name, s.exitIP)
	s.started = time.Now()
	a.event("session_start", map[string]any{
		"profile": profileKey(p), "node": s.node.Tag, "country": s.country,
		"timezone": s.tz, "protected": protected,
	})
	go a.guard(ctx, s)
	return nil
}

func (a *App) browserArgs(s *session, urls []string) []string {
	_, name := profile.FindBrowser()
	if name == "" {
		name = "browser"
	}
	return profile.BrowserArgs(filepath.Join(DataDir(), "browser", name), s.relay.URL(), a.lang(), urls)
}

// OpenBrowser opens url in the AI browser: inside the running session if there
// is one, otherwise as a new browser session.
func (a *App) OpenBrowser(url string) error {
	if url != "" && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return errors.New("链接需要以 https:// 开头")
	}
	a.mu.Lock()
	s := a.sess
	a.mu.Unlock()
	if s == nil {
		return a.Launch(profile.BrowserID, "")
	}
	exe, _ := profile.FindBrowser()
	if exe == "" {
		return errors.New("没有找到 Chrome 或 Edge")
	}
	urls := []string{check.CheckPage}
	if url != "" {
		urls = []string{url}
	}
	env := BuildEnv(os.Environ(), s.relay.URL(), s.tz, a.lang(), nil)
	if _, err := s.group.Start(proc.Spec{Exe: exe, Args: a.browserArgs(s, urls), Env: env}); err != nil {
		return err
	}
	a.log("info", "已在 AI 浏览器中打开 %s", strings.Join(urls, " "))
	return nil
}

// Stop ends the running session on user request.
func (a *App) Stop() {
	a.mu.Lock()
	s := a.sess
	a.mu.Unlock()
	if s != nil {
		a.end(s, "已手动结束", true)
	}
}

// Shutdown is called when the launcher window closes.
func (a *App) Shutdown() {
	a.mu.Lock()
	s := a.sess
	a.mu.Unlock()
	if s != nil {
		a.end(s, "启动器已关闭", true)
	}
}

// end cuts the network first, then kills every process of the session.
func (a *App) end(s *session, reason string, ok bool) {
	a.mu.Lock()
	if a.sess != s {
		a.mu.Unlock()
		return
	}
	a.sess = nil
	a.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
	hosts := s.relay.Hosts(20)
	s.relay.Close()
	s.group.Kill()
	a.event("session_end", map[string]any{
		"profile": profileKey(s.profile), "node": s.node.Tag, "reason": reason, "ok": ok,
		"duration_s": int(time.Since(s.started).Seconds()), "hosts": hosts,
	})
	a.mu.Lock()
	a.view.Phase = Idle
	a.view.EndReason, a.view.EndOK = reason, ok
	a.mu.Unlock()
	if ok {
		a.log("info", "会话结束：%s", reason)
	} else {
		a.log("error", "会话已强制结束：%s", reason)
	}
}

func (a *App) guard(ctx context.Context, s *session) {
	// Probe KoyunVPN's inbound directly with the pinned credentials, so checks
	// still work while the relay is paused.
	up := fmt.Sprintf("http://%s:%s@127.0.0.1:%d", s.node.User, s.info.TestSecret, s.info.TestPort)
	traceClient := check.Client(up, 8*time.Second)
	trace := func() (string, error) {
		t, err := check.GetTrace(ctx, traceClient, check.TraceClaude)
		return t.IP, err
	}
	last, lastTrace := time.Now(), time.Now()
	apiFails, traceFails := 0, 0
	tick := time.NewTicker(GuardTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		if time.Since(last) > SleepJump {
			s.relay.Pause()
			a.log("warn", "检测到电脑休眠或卡顿，暂停联网并重新验证出口")
			ip, err := trace()
			if err != nil || ip != s.exitIP {
				a.end(s, "唤醒后出口验证失败", false)
				return
			}
			s.relay.Resume()
			lastTrace = time.Now()
		}

		if s.group.Active() == 0 {
			a.end(s, s.profile.Name+" 已退出", true)
			return
		}
		info, err := koyun.Load(a.apiPath())
		if err == nil && !s.info.Same(info) {
			a.end(s, "KoyunVPN 已重新连接或断开（凭据已更换）", false)
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, verr := s.client.Version(cctx)
		cancel()
		if err != nil || verr != nil {
			apiFails++
		} else {
			apiFails = 0
		}
		if apiFails >= 2 {
			a.end(s, "KoyunVPN 内核没有响应（可能已断开）", false)
			return
		}
		if time.Since(lastTrace) >= TraceInterval {
			ip, err := trace()
			lastTrace = time.Now()
			switch {
			case err != nil:
				traceFails++
				a.log("warn", "出口检测失败：%v", err)
				if traceFails >= 2 {
					a.end(s, "通过节点访问外网连续失败", false)
					return
				}
			case ip != s.exitIP:
				a.end(s, fmt.Sprintf("出口 IP 变了：%s → %s", s.exitIP, ip), false)
				return
			default:
				traceFails = 0
			}
		}
		last = time.Now()
	}
}
