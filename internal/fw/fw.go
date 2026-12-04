// Package fw manages the Windows Firewall rule that stops a protected program
// from reaching anything but 127.0.0.1 / ::1. With the rule on, the program can
// only go out through the launcher's relay; if the relay or KoyunVPN is gone it
// cannot connect at all, and it also cannot go direct when started without the
// launcher.
package fw

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// RemoteNonLoopback is every address except 127.0.0.0/8 and ::1.
const RemoteNonLoopback = "0.0.0.0-126.255.255.255,128.0.0.0-255.255.255.255,::2-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"

// RuleName is stable per executable path.
func RuleName(exe string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(exe)))
	return "KoyunAI-Protect-" + hex.EncodeToString(sum[:])[:12]
}
