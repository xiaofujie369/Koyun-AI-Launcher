// Package profile describes the programs the launcher can start.
package profile

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	KindCLI     = "cli"
	KindBrowser = "browser"
)

type Profile struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Kind         string            `json:"kind"`
	Exe          string            `json:"exe"` // empty: auto-detect (built-ins only)
	Args         []string          `json:"args"`
	Env          map[string]string `json:"env"`
	CheckURL     string            `json:"checkURL"`
	CheckHeaders map[string]string `json:"checkHeaders,omitempty"`
	OKCodes      []int             `json:"okCodes"`
	NeedsProject bool              `json:"needsProject"`
	Builtin      bool              `json:"builtin"`
	Note         string            `json:"note,omitempty"`
}

const BrowserID = "browser"

func Builtins() []Profile {
	return []Profile{
		{
			ID: "claude-code", Name: "Claude Code", Kind: KindCLI, Builtin: true, NeedsProject: true,
			CheckURL:     "https://api.anthropic.com/v1/models",
			CheckHeaders: map[string]string{"anthropic-version": "2023-06-01"},
			OKCodes:      []int{200, 401},
			Note:         "推荐官方原生安装（claude.exe）。npm 安装的版本运行在 node.exe 上，无法开启防火墙保护",
		},
		{
			ID: "codex", Name: "Codex CLI", Kind: KindCLI, Builtin: true, NeedsProject: true,
			CheckURL: "https://api.openai.com/v1/models",
			OKCodes:  []int{200, 401},
		},
		{
			ID: BrowserID, Name: "AI 浏览器", Kind: KindBrowser, Builtin: true,
			CheckURL:     "https://api.anthropic.com/v1/models",
			CheckHeaders: map[string]string{"anthropic-version": "2023-06-01"},
			OKCodes:      []int{200, 401},
			Note:         "本机 Chrome（没有则用 Edge）的独立配置，只走节点；用于登录、查看检测页",
		},
	}
}

// Resolve returns the executable to run for p, or "" when it cannot be found.
func Resolve(p Profile) string {
	if p.Exe != "" {
		if !StoreApp(p.Exe) && fileExists(p.Exe) {
			return p.Exe
		}
		return ""
	}
	if runtime.GOOS != "windows" {
		return ""
	}
	switch p.ID {
	case "claude-code":
		return first(
			filepath.Join(home(), ".local", "bin", "claude.exe"),
			lookPath("claude.exe"),
			filepath.Join(os.Getenv("APPDATA"), "npm", "claude.cmd"),
			lookPath("claude.cmd"),
		)
	case "codex":
		// Run the native binary behind the npm shim, so the firewall rule can target it.
		npm := filepath.Join(os.Getenv("APPDATA"), "npm")
		return first(
			findCodexNative(filepath.Join(npm, "node_modules", "@openai")),
			lookPath("codex.exe"),
			filepath.Join(npm, "codex.cmd"),
			lookPath("codex.cmd"),
		)
	case BrowserID:
		path, _ := FindBrowser()
		return path
	}
	return ""
}

// FindBrowser prefers Google Chrome, then Microsoft Edge (present on every Windows 10/11).
func FindBrowser() (path, name string) {
	pf, pf86, local := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")
	if p := first(
		filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(local, "Google", "Chrome", "Application", "chrome.exe"),
	); p != "" {
		return p, "chrome"
	}
	if p := first(
		filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
	); p != "" {
		return p, "edge"
	}
	return "", ""
}

// BrowserArgs starts an isolated browser profile that only uses the session proxy.
func BrowserArgs(dataDir, proxyURL, lang string, urls []string) []string {
	args := []string{
		"--user-data-dir=" + dataDir,
		"--proxy-server=" + proxyURL,
		"--lang=" + lang,
		"--accept-lang=" + lang + "," + strings.SplitN(lang, "-", 2)[0],
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic",
		"--no-first-run",
		"--no-default-browser-check",
		"--new-window",
	}
	return append(args, urls...)
}

// Protectable reports whether a firewall rule on exe would only affect this program.
func Protectable(exe string) bool {
	base := strings.ToLower(filepath.Base(exe))
	if !strings.HasSuffix(base, ".exe") {
		return false
	}
	switch base {
	case "node.exe", "cmd.exe", "powershell.exe", "pwsh.exe", "bun.exe", "python.exe", "chrome.exe", "msedge.exe":
		return false
	}
	return true
}

func findCodexNative(root string) string {
	var found string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return filepath.SkipDir
		}
		if strings.Count(strings.TrimPrefix(path, root), string(os.PathSeparator)) > 7 {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.EqualFold(d.Name(), "codex.exe") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func home() string { h, _ := os.UserHomeDir(); return h }

func lookPath(name string) string {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		dir = strings.Trim(dir, `"`)
		if !filepath.IsAbs(dir) {
			continue
		}
		if p := filepath.Join(dir, name); !StoreApp(p) && fileExists(p) {
			return p
		}
	}
	return ""
}

// StoreApp reports whether path is a Microsoft Store app or its execution alias
// (%LOCALAPPDATA%\Microsoft\WindowsApps\claude.exe starts the Claude desktop
// app, not Claude Code). Store apps run in their own container and cannot be
// managed by the launcher.
func StoreApp(path string) bool {
	return strings.Contains(strings.ToLower(strings.ReplaceAll(path, `\`, "/")), "/windowsapps/")
}

// ErrStoreApp explains why a Store app cannot be used.
const ErrStoreApp = "这是微软商店应用（例如 Claude 桌面版），不是命令行程序，启动器无法接管它的网络。Claude Code 请安装官方命令行版：在 PowerShell 运行 irm https://claude.ai/install.ps1 | iex，装好后的路径是 %USERPROFILE%\\.local\\bin\\claude.exe"

func first(paths ...string) string {
	for _, p := range paths {
		if p != "" && !StoreApp(p) && fileExists(p) {
			return p
		}
	}
	return ""
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
