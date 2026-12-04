//go:build !windows

package main

import (
	"fmt"
	"os"
)

func main() {
	fmt.Fprintln(os.Stderr, "Koyun AI 启动器目前只有 Windows 版。")
	os.Exit(1)
}
