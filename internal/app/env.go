package app

import (
	"strings"
)

// Variables the launcher owns in a child's environment.
var owned = map[string]bool{
	"HTTP_PROXY": true, "HTTPS_PROXY": true, "ALL_PROXY": true, "NO_PROXY": true,
	"TZ": true, "LANG": true, "LC_ALL": true, "LANGUAGE": true, "NODE_USE_ENV_PROXY": true,
}

// BuildEnv returns base without proxy/locale variables, plus the session ones.
// Windows environment names are case-insensitive, so both spellings go.
func BuildEnv(base []string, proxyURL, tz, lang string, extra map[string]string) []string {
	out := make([]string, 0, len(base)+12)
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if k == "" || owned[strings.ToUpper(k)] {
			continue
		}
		if _, overridden := extra[k]; overridden {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range extra {
		if owned[strings.ToUpper(k)] {
			continue
		}
		out = append(out, k+"="+v)
	}
	out = append(out,
		"HTTP_PROXY="+proxyURL, "HTTPS_PROXY="+proxyURL,
		"http_proxy="+proxyURL, "https_proxy="+proxyURL,
		"NO_PROXY=localhost,127.0.0.1,::1", "no_proxy=localhost,127.0.0.1,::1",
		"NODE_USE_ENV_PROXY=1",
	)
	if tz != "" {
		out = append(out, "TZ="+tz)
	}
	if lang != "" {
		posix := strings.ReplaceAll(lang, "-", "_")
		out = append(out, "LANG="+posix+".UTF-8", "LC_ALL="+posix+".UTF-8", "LANGUAGE="+posix)
	}
	return out
}

// setEnv replaces or adds KEY=value (case-insensitive key, as on Windows).
func setEnv(env []string, key, value string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !strings.EqualFold(k, key) {
			out = append(out, kv)
		}
	}
	return append(out, key+"="+value)
}
