package profile

import (
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

const ioReparseTagAppExecLink = 0x8000001B

// AliasTarget returns the program a Microsoft Store execution alias
// (%LOCALAPPDATA%\Microsoft\WindowsApps\*.exe) starts, or "" if path is not one.
//
// The alias is a reparse point; its data after the 8-byte header is a version
// (uint32) and NUL-terminated UTF-16 strings: package id, app user model id,
// target exe.
func AliasTarget(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]byte, windows.MAXIMUM_REPARSE_DATA_BUFFER_SIZE)
	var n uint32
	if windows.DeviceIoControl(h, windows.FSCTL_GET_REPARSE_POINT, nil, 0, &buf[0], uint32(len(buf)), &n, nil) != nil || n < 12 {
		return ""
	}
	if binary.LittleEndian.Uint32(buf) != ioReparseTagAppExecLink {
		return ""
	}
	data := buf[12:n]
	u16 := unsafe.Slice((*uint16)(unsafe.Pointer(&data[0])), len(data)/2)
	var parts []string
	start := 0
	for i, c := range u16 {
		if c == 0 {
			parts = append(parts, windows.UTF16ToString(u16[start:i]))
			start = i + 1
		}
	}
	if len(parts) < 3 {
		return ""
	}
	return parts[2]
}
