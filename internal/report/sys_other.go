//go:build !windows

package report

import (
	"os"
	"runtime"
	"strings"
)

func platform() string  { return runtime.GOOS }
func osVersion() string { return runtime.GOOS + " " + runtime.GOARCH }

func locale() string {
	l, _, _ := strings.Cut(os.Getenv("LANG"), ".")
	return strings.ReplaceAll(l, "_", "-")
}
