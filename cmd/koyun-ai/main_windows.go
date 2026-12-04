package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	webview2 "github.com/jchv/go-webview2"
	"github.com/sqweek/dialog"
	"golang.org/x/sys/windows"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/app"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/fw"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/report"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/update"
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

	exe, _ := os.Executable()
	update.Cleanup(exe)

	// One launcher at a time: a second one could not own the session. Right
	// after an update the old process may still be exiting, so wait for it.
	name, _ := windows.UTF16PtrFromString("Local\\KoyunAILauncher")
	afterUpdate := len(os.Args) > 1 && os.Args[1] == "--after-update"
	for i := 0; ; i++ {
		h, err := windows.CreateMutex(nil, false, name)
		if err != windows.ERROR_ALREADY_EXISTS {
			break
		}
		windows.CloseHandle(h)
		if !afterUpdate || i >= 40 {
			dialog.Message("Koyun AI 启动器已经在运行。").Title("Koyun AI").Info()
			return
		}
		time.Sleep(250 * time.Millisecond)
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
	w.Bind("kSelect", core.Select)
	w.Bind("kCloseApp", core.CloseApp)
	w.Bind("kJSError", core.JSError)
	w.Bind("kTelemetry", func() map[string]bool {
		available, on := core.Telemetry()
		return map[string]bool{"available": available, "on": on}
	})
	w.Bind("kSetTelemetry", core.SetTelemetry)

	up := update.NewUpdater(version, exe, core.UpdateProxy)
	go func() {
		time.Sleep(5 * time.Second)
		for {
			up.Check()
			time.Sleep(6 * time.Hour)
		}
	}()
	w.Bind("kUpdateState", up.State)
	w.Bind("kCheckUpdate", up.Check)
	w.Bind("kDownloadUpdate", up.Download)
	w.Bind("kRestart", func() error {
		if !up.Ready() {
			return errors.New("新版本还没有准备好")
		}
		go func() {
			core.Shutdown()
			cmd := exec.Command(exe, "--after-update")
			if err := cmd.Start(); err != nil {
				return
			}
			w.Dispatch(w.Terminate)
		}()
		return nil
	})
	w.Bind("kPickFolder", func() (string, error) {
		dir, err := dialog.Directory().Title("选择项目文件夹").Browse()
		if errors.Is(err, dialog.ErrCancelled) {
			return "", nil
		}
		if err != nil {
			core.JSError("选择文件夹失败：" + err.Error())
			return "", fmt.Errorf("打开文件夹选择窗口失败：%v。可以直接把文件夹路径粘贴到输入框", err)
		}
		if dir == "" {
			return "", errors.New("选中的是「此电脑」「库」或网络位置这类虚拟位置，没有实际路径。请选择磁盘上的文件夹，例如 D:\\code\\项目")
		}
		return dir, nil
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
