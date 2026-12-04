// Package koyun reads the connection info KoyunVPN publishes while connected.
//
// KoyunVPN (1.1.7+) writes <data dir>/koyun/api.json after its core starts:
//
//	{"port":19090,"secret":"…","testPort":19290,"testSecret":"…","testUsers":{"<node tag>":"n0",…}}
//
// port/secret address the sing-box Clash API. testPort is a loopback-only mixed
// inbound with password auth whose routing rules come before every other rule:
// user "n<i>" always exits through that node, regardless of rule/global/direct
// mode. Both secrets are regenerated each time the core starts, so credentials
// taken from an older api.json stop working after any reconnect.
//
// This is KoyunVPN's internal format, not a public API: keep it in sync with
// app/lib/core/core_service.dart and config_builder.dart.
package koyun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

type Info struct {
	Port       int               `json:"port"`
	Secret     string            `json:"secret"`
	TestPort   int               `json:"testPort"`
	TestSecret string            `json:"testSecret"`
	TestUsers  map[string]string `json:"testUsers"`
}

var ErrNotConnected = errors.New("没有找到 KoyunVPN 的连接信息，请先在 KoyunVPN 里连接")
var ErrTooOld = errors.New("KoyunVPN 版本过旧（缺少本地代理入口），请升级到 1.1.7 或更新版本")

// DefaultPath is where KoyunVPN's getApplicationSupportDirectory()/koyun lands.
func DefaultPath() string {
	switch runtime.GOOS {
	case "windows":
		// path_provider: %APPDATA%\<CompanyName>\<ProductName>, both "Koyun" in Runner.rc
		return filepath.Join(os.Getenv("APPDATA"), "Koyun", "Koyun", "koyun", "api.json")
	case "darwin":
		home, _ := os.UserHomeDir()
		return filepath.Join(home, "Library", "Application Support", "com.koyun.vpn", "koyun", "api.json")
	default:
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".local", "share", "com.koyun.vpn", "koyun", "api.json")
	}
}

func Load(path string) (*Info, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, err
	}
	var info Info
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("KoyunVPN 连接信息格式错误：%w", err)
	}
	if info.Port == 0 || info.Secret == "" {
		return nil, ErrNotConnected
	}
	if info.TestPort == 0 || info.TestSecret == "" || len(info.TestUsers) == 0 {
		return nil, ErrTooOld
	}
	return &info, nil
}

// Same reports whether both describe the same core run.
func (i *Info) Same(o *Info) bool {
	return o != nil && i.Secret == o.Secret && i.TestSecret == o.TestSecret && i.TestPort == o.TestPort
}

type Client struct {
	info *Info
	http *http.Client
}

func NewClient(info *Info) *Client {
	// Loopback only; never through any proxy.
	return &Client{info: info, http: &http.Client{
		Timeout:   3 * time.Second,
		Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true},
	}}
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", c.info.Port, path), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.info.Secret)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("内核接口返回 HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) Version(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	err := c.get(ctx, "/version", &v)
	return v.Version, err
}

func (c *Client) Now(ctx context.Context, group string) (string, error) {
	var v struct {
		Now string `json:"now"`
	}
	if err := c.get(ctx, "/proxies/"+url.PathEscape(group), &v); err != nil {
		return "", err
	}
	return v.Now, nil
}

// AppUser is the test-in user that follows KoyunVPN's current selection
// (config_builder.dart appUser).
const AppUser = "app"

// Node is the node a session gets pinned to.
type Node struct {
	Tag  string // node tag in KoyunVPN
	User string // test-in user that always exits through Tag
}

// CurrentNode resolves the node KoyunVPN is using now ("proxy" selector, then
// "auto" if the selector is on automatic) and its pinned test-in user.
func (c *Client) CurrentNode(ctx context.Context) (Node, error) {
	tag, err := c.Now(ctx, "proxy")
	if err != nil {
		return Node{}, err
	}
	if tag == "auto" {
		if tag, err = c.Now(ctx, "auto"); err != nil {
			return Node{}, err
		}
	}
	user, ok := c.info.TestUsers[tag]
	if !ok {
		return Node{}, fmt.Errorf("当前节点 %q 没有对应的本地入口", tag)
	}
	return Node{Tag: tag, User: user}, nil
}
