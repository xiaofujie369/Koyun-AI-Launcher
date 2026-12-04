package proc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Group struct {
	mu    sync.Mutex
	job   windows.Handle
	pids  []int
	roots []string // install folders whose processes belong to the session
}

// Track adds an install folder: every process running from it counts as part
// of the group and is killed with it. Used for Microsoft Store apps, which may
// run outside the job.
func (g *Group) Track(root string) {
	g.mu.Lock()
	g.roots = append(g.roots, root)
	g.mu.Unlock()
}

// Process is a running program found by Find.
type Process struct {
	PID  int    `json:"pid"`
	Path string `json:"path"`
}

// Under lists the processes whose executable lies inside root.
func Under(root string) []int {
	var pids []int
	for _, p := range Find(root) {
		pids = append(pids, p.PID)
	}
	return pids
}

// Find lists the processes in the user's own logon session whose executable
// lies inside root. Services from the same folder (session 0, e.g. the Claude
// desktop app's background service) are not part of the app the user starts
// and are skipped: they keep running after the app quits.
func Find(root string) []Process {
	root = strings.TrimRight(strings.ToLower(root), `\`) + `\`
	var mySession uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &mySession) != nil {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []Process
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		if pe.ProcessID == 0 || pe.ProcessID == uint32(os.Getpid()) {
			continue
		}
		var sess uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &sess) != nil || sess != mySession {
			continue
		}
		if path := imagePath(pe.ProcessID); strings.HasPrefix(strings.ToLower(path), root) {
			out = append(out, Process{PID: int(pe.ProcessID), Path: path})
		}
	}
	return out
}

func imagePath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n := uint32(len(buf))
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// KillUnder terminates every process running from root.
func KillUnder(root string) {
	for _, pid := range Under(root) {
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
			windows.TerminateProcess(h, 1)
			windows.CloseHandle(h)
		}
	}
}

func NewGroup() (*Group, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	// No BREAKAWAY_OK flags: children cannot leave the job.
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	return &Group{job: job}, nil
}

func commandLine(s Spec) (exe string, cmdline string) {
	ext := strings.ToLower(filepath.Ext(s.Exe))
	if ext == ".cmd" || ext == ".bat" {
		comspec := os.Getenv("ComSpec")
		if comspec == "" {
			comspec = `C:\Windows\System32\cmd.exe`
		}
		parts := []string{windows.EscapeArg(s.Exe)}
		for _, a := range s.Args {
			parts = append(parts, windows.EscapeArg(a))
		}
		// /s strips the outer quotes and keeps the rest verbatim.
		return comspec, `cmd.exe /d /s /c "` + strings.Join(parts, " ") + `"`
	}
	return s.Exe, windows.ComposeCommandLine(append([]string{s.Exe}, s.Args...))
}

func envBlock(env []string) *uint16 {
	sorted := append([]string(nil), env...)
	sort.Slice(sorted, func(i, j int) bool { return strings.ToUpper(sorted[i]) < strings.ToUpper(sorted[j]) })
	var b []uint16
	for _, kv := range sorted {
		if strings.IndexByte(kv, 0) >= 0 {
			continue
		}
		u, _ := windows.UTF16FromString(kv)
		b = append(b, u...)
	}
	b = append(b, 0)
	return &b[0]
}

// Start launches one program inside the group and returns its PID.
func (g *Group) Start(s Spec) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return 0, errors.New("session ended")
	}
	exe, cmdline := commandLine(s)
	exeP, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	cmdP, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return 0, err
	}
	var dirP *uint16
	if s.Dir != "" {
		if dirP, err = windows.UTF16PtrFromString(s.Dir); err != nil {
			return 0, err
		}
	}
	si := windows.StartupInfo{Cb: uint32(unsafe.Sizeof(windows.StartupInfo{}))}
	if s.Title != "" {
		si.Title, _ = windows.UTF16PtrFromString(s.Title)
	}
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_UNICODE_ENVIRONMENT)
	if s.NewConsole {
		flags |= windows.CREATE_NEW_CONSOLE
	}
	var pi windows.ProcessInformation
	err = windows.CreateProcess(exeP, cmdP, nil, nil, false, flags, envBlock(s.Env), dirP, &si, &pi)
	suspended := err == nil
	if err != nil && s.Loose {
		// Some Store aliases refuse CREATE_SUSPENDED; start normally and
		// rely on Track for the rest.
		err = windows.CreateProcess(exeP, cmdP, nil, nil, false, flags&^windows.CREATE_SUSPENDED, envBlock(s.Env), dirP, &si, &pi)
	}
	if err != nil {
		return 0, fmt.Errorf("启动 %s 失败：%w", filepath.Base(s.Exe), err)
	}
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	if err := windows.AssignProcessToJobObject(g.job, pi.Process); err != nil && !s.Loose {
		windows.TerminateProcess(pi.Process, 1)
		return 0, fmt.Errorf("无法把程序放进受管进程组：%w", err)
	}
	if suspended {
		if _, err := windows.ResumeThread(pi.Thread); err != nil {
			windows.TerminateProcess(pi.Process, 1)
			return 0, err
		}
	}
	g.pids = append(g.pids, int(pi.ProcessId))
	return int(pi.ProcessId), nil
}

type jobAccounting struct {
	TotalUserTime, TotalKernelTime, ThisPeriodUserTime, ThisPeriodKernelTime int64
	TotalPageFaults, TotalProcesses, ActiveProcesses, TotalTerminated        uint32
}

// Active is the number of live processes in the group.
func (g *Group) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return 0
	}
	n := 0
	var info jobAccounting
	if err := windows.QueryInformationJobObject(g.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err == nil {
		n = int(info.ActiveProcesses)
	}
	for _, r := range g.roots {
		n += len(Under(r))
	}
	return n
}

// Kill terminates every process in the group. Safe to call more than once.
func (g *Group) Kill() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.job == 0 {
		return
	}
	windows.TerminateJobObject(g.job, 1)
	windows.CloseHandle(g.job)
	g.job = 0
	for _, r := range g.roots {
		KillUnder(r)
	}
}

// PIDs lists the programs started directly (not their children).
func (g *Group) PIDs() []int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]int(nil), g.pids...)
}
