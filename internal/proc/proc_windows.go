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
	mu   sync.Mutex
	job  windows.Handle
	pids []int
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
	if err := windows.CreateProcess(exeP, cmdP, nil, nil, false, flags, envBlock(s.Env), dirP, &si, &pi); err != nil {
		return 0, fmt.Errorf("启动 %s 失败：%w", filepath.Base(s.Exe), err)
	}
	defer windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	if err := windows.AssignProcessToJobObject(g.job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return 0, fmt.Errorf("无法把程序放进受管进程组：%w", err)
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		return 0, err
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
	var info jobAccounting
	if err := windows.QueryInformationJobObject(g.job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return 0
	}
	return int(info.ActiveProcesses)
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
}

// PIDs lists the programs started directly (not their children).
func (g *Group) PIDs() []int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]int(nil), g.pids...)
}
