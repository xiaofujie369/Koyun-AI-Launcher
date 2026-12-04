package fw

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

const (
	seeMaskNoCloseProcess = 0x40
	seeMaskNoAsync        = 0x100
)

type shellExecuteInfo struct {
	cbSize        uint32
	fMask         uint32
	hwnd          uintptr
	verb          *uint16
	file          *uint16
	parameters    *uint16
	directory     *uint16
	show          int32
	instApp       uintptr
	idList        uintptr
	class         *uint16
	keyClass      uintptr
	hotKey        uint32
	iconOrMonitor uintptr
	process       windows.Handle
}

// netsh takes key=value tokens; a value with spaces must be written as
// key="value", which Go's own argument quoting cannot produce.
func netsh(args ...string) error {
	line := `netsh advfirewall firewall`
	for _, a := range args {
		if k, v, ok := strings.Cut(a, "="); ok && strings.ContainsAny(v, " \t") {
			a = k + `="` + v + `"`
		}
		line += " " + a
	}
	cmd := exec.Command("netsh")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW, CmdLine: line}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("netsh %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// longPath expands 8.3 short names (C:\Users\RUNNER~1\...), which netsh rejects.
func longPath(exe string) string {
	p, err := windows.UTF16FromString(exe)
	if err != nil {
		return exe
	}
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(&p[0], &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return exe
	}
	return windows.UTF16ToString(buf[:n])
}

// Exists reports whether the protection rule for exe is installed.
func Exists(exe string) bool {
	return netsh("show", "rule", "name="+RuleName(longPath(exe))) == nil
}

// AddDirect / RemoveDirect need administrator rights (used by the elevated helper).
func AddDirect(exe string) error {
	exe = longPath(exe)
	name := RuleName(exe)
	netsh("delete", "rule", "name="+name)
	return netsh("add", "rule", "name="+name, "dir=out", "action=block", "enable=yes", "profile=any",
		"program="+exe, "remoteip="+RemoteNonLoopback, "description=Koyun AI launcher: this program may only connect to 127.0.0.1")
}

func RemoveDirect(exe string) error {
	return netsh("delete", "rule", "name="+RuleName(longPath(exe)))
}

// Add installs the rule, asking for administrator rights through UAC.
func Add(exe string) error { return elevated("add", exe) }

// Remove deletes the rule, asking for administrator rights through UAC.
func Remove(exe string) error { return elevated("remove", exe) }

func elevated(op, exe string) error {
	if windows.GetCurrentProcessToken().IsElevated() {
		if op == "add" {
			return AddDirect(exe)
		}
		return RemoveDirect(exe)
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(self)
	params, _ := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{"--fw", op, exe}))
	info := &shellExecuteInfo{
		fMask:      seeMaskNoCloseProcess | seeMaskNoAsync,
		verb:       verb,
		file:       file,
		parameters: params,
		show:       windows.SW_HIDE,
	}
	info.cbSize = uint32(unsafe.Sizeof(*info))
	if r, _, err := procShellExecuteEx.Call(uintptr(unsafe.Pointer(info))); r == 0 {
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return errors.New("已取消管理员授权")
		}
		return err
	}
	defer windows.CloseHandle(info.process)
	windows.WaitForSingleObject(info.process, 60_000)
	var code uint32
	windows.GetExitCodeProcess(info.process, &code)
	if code != 0 {
		return fmt.Errorf("防火墙规则操作失败（代码 %d）", code)
	}
	return nil
}
