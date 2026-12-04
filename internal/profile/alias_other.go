//go:build !windows

package profile

// AliasTarget is Windows only.
func AliasTarget(path string) string { return "" }
