package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	webview2 "github.com/jchv/go-webview2"
	"github.com/sqweek/dialog"
	"golang.org/x/sys/windows"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/app"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/fw"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
	"github.com/xiaofujie369/koyun-ai-launcher/ui"
)

// Set with -ldflags -X at release builds (GitHub Secrets); empty = no reporting.
var (
	version  = "dev"
	statsURL = ""
	statsKey = ""
)

func main() {
	// Elevated helper: koyun-ai.exe --fw add|remove <exe>
	if len(os.Args) == 4 && os.Args[1] == "--fw" {
		var err error
		if os.Args[2] == "add" {
			err = fw.AddDirect(os.Args[3])
		} else {
			err = fw.RemoveDirect(os.Args[3])
		}
		if err != nil {
			os.Exit(1)
		}
		return
	}

	// One launcher at a time: a second one could not own the session.
	name, _ := windows.UTF16PtrFromString("Local\\KoyunAILauncher")
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		dialog.Message("Koyun AI 启动器已经在运行。").Title("Koyun AI").Info()
		return
	}

	rep := report.New(statsURL, statsKey, app.DataDir(), version)
	core := app.New(app.LoadConfig(), rep)
	defer func() {
		core.Shutdown()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		rep.Flush(ctx)
	}()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(app.DataDir(), "webview"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "Koyun AI 启动器", Width: 980, Height: 680, IconId: 1, Center: true,
		},
	})
	if w == nil {
		dialog.Message("无法创建窗口：需要 Microsoft Edge WebView2 运行时。\n请从 https://developer.microsoft.com/microsoft-edge/webview2/ 安装后重试。").Title("Koyun AI").Error()
		return
	}
	defer w.Destroy()
	w.SetSize(880, 600, webview2.HintMin)

	w.Bind("kInfo", func() map[string]string { return map[string]string{"version": version} })
	w.Bind("kState", core.State)
	w.Bind("kProfiles", core.Profiles)
	w.Bind("kCheck", core.Check)
	w.Bind("kLaunch", core.Launch)
	w.Bind("kStop", func() { go core.Stop() })
	w.Bind("kOpenBrowser", core.OpenBrowser)
	w.Bind("kProtect", core.Protect)
	w.Bind("kSetExe", core.SetExe)
	w.Bind("kSaveProfile", core.SaveCustom)
	w.Bind("kDeleteProfile", core.DeleteCustom)
	w.Bind("kSettings", core.Settings)
	w.Bind("kSaveSettings", core.SaveSettings)
	w.Bind("kFeedback", core.SendFeedback)
	w.Bind("kTelemetry", func() map[string]bool {
		available, on := core.Telemetry()
		return map[string]bool{"available": available, "on": on}
	})
	w.Bind("kSetTelemetry", core.SetTelemetry)
	w.Bind("kPickFolder", func() string {
		dir, err := dialog.Directory().Title("选择项目文件夹").Browse()
		if err != nil {
			return ""
		}
		return dir
	})
	w.Bind("kPickExe", func() string {
		f, err := dialog.File().Title("选择程序").Filter("程序", "exe", "cmd", "bat").Load()
		if err != nil {
			return ""
		}
		return f
	})
	w.SetHtml(strings.Replace(ui.Index, "</head>", "<script>window.KOYUN_VERSION='"+version+"'</script></head>", 1))
	w.Run()
}
