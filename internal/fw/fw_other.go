//go:build !windows

package fw

import "errors"

var errUnsupported = errors.New("防火墙保护目前只支持 Windows")

func Exists(string) bool        { return false }
func Add(string) error          { return errUnsupported }
func Remove(string) error       { return errUnsupported }
func AddDirect(string) error    { return errUnsupported }
func RemoveDirect(string) error { return errUnsupported }
