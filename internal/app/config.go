package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/profile"
)

type Config struct {
	APIPath  string            `json:"apiPath"`  // empty: KoyunVPN default location
	Lang     string            `json:"lang"`     // process + browser language
	FollowTZ bool              `json:"followTZ"` // set TZ from the exit IP
	Projects map[string]string `json:"projects"` // profile id -> last project folder
	Recent   []string          `json:"recent"`
	ExePaths map[string]string `json:"exePaths"` // built-in profile id -> user-chosen exe
	Custom   []profile.Profile `json:"custom"`

	NoTelemetry bool   `json:"noTelemetry"` // user turned off anonymous usage data
	Selected    string `json:"selected"`    // last chosen program on the home page
}

func DataDir() string {
	base, _ := os.UserConfigDir() // %APPDATA% on Windows
	if runtime.GOOS == "windows" {
		if local := os.Getenv("LOCALAPPDATA"); local != "" {
			base = local
		}
	}
	return filepath.Join(base, "KoyunAI")
}

func configPath() string { return filepath.Join(DataDir(), "config.json") }

func LoadConfig() *Config {
	c := &Config{Lang: "en-US", FollowTZ: true}
	if data, err := os.ReadFile(configPath()); err == nil {
		json.Unmarshal(data, c)
	}
	if c.Projects == nil {
		c.Projects = map[string]string{}
	}
	if c.ExePaths == nil {
		c.ExePaths = map[string]string{}
	}
	return c
}

func (c *Config) Save() error {
	if err := os.MkdirAll(DataDir(), 0o700); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(c, "", "  ")
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}

func (c *Config) Profiles() []profile.Profile {
	out := profile.Builtins()
	for i := range out {
		if p := c.ExePaths[out[i].ID]; p != "" {
			out[i].Exe = p
		}
	}
	return append(out, c.Custom...)
}

func (c *Config) Profile(id string) (profile.Profile, bool) {
	for _, p := range c.Profiles() {
		if p.ID == id {
			return p, true
		}
	}
	return profile.Profile{}, false
}

func (c *Config) addRecent(dir string) {
	out := []string{dir}
	for _, d := range c.Recent {
		if d != dir && len(out) < 8 {
			out = append(out, d)
		}
	}
	c.Recent = out
}
