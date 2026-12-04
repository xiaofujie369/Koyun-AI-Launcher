// Package check runs the pre-launch environment checks through the session relay.
package check

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	TraceClaude = "https://claude.ai/cdn-cgi/trace"
	TraceCF     = "https://1.1.1.1/cdn-cgi/trace"
	CheckPage   = "https://ip.net.coffee/claude/"
)

// RiskAPI is the IP quality lookup; tests clear it to skip the lookup.
var RiskAPI = "https://ip.net.coffee/api/iprisk/"

type Status string

const (
	OK   Status = "ok"
	Warn Status = "warn"
	Fail Status = "fail"
)

type Item struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status Status `json:"status"`
	Detail string `json:"detail"`
}

type Risk struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	Timezone    string `json:"timezone"`
	TrustScore  int    `json:"trust_score"`
	Datacenter  bool   `json:"is_datacenter"`
	VPN         bool   `json:"is_vpn"`
	Proxy       bool   `json:"is_proxy"`
	Tor         bool   `json:"is_tor"`
	Abuser      bool   `json:"is_abuser"`
	ASOrg       string `json:"asOrganization"`
	Kind        string `json:"asn_kind"`
}

type Report struct {
	Items    []Item `json:"items"`
	ExitIP   string `json:"exitIP"`
	Country  string `json:"country"` // ISO code, upper case
	Timezone string `json:"timezone"`
	Risk     *Risk  `json:"risk,omitempty"`
}

func (r *Report) Passed() bool {
	for _, it := range r.Items {
		if it.Status == Fail {
			return false
		}
	}
	return len(r.Items) > 0
}

func (r *Report) add(id, name string, s Status, detail string, args ...any) {
	if len(args) > 0 {
		detail = fmt.Sprintf(detail, args...)
	}
	r.Items = append(r.Items, Item{ID: id, Name: name, Status: s, Detail: detail})
}

// Client returns an HTTP client that only talks through the relay.
func Client(proxyURL string, timeout time.Duration) *http.Client {
	u, _ := url.Parse(proxyURL)
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(u),
			DisableKeepAlives: true,
			ForceAttemptHTTP2: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type Trace struct {
	IP  string
	Loc string
}

// GetTrace reads a Cloudflare /cdn-cgi/trace page.
func GetTrace(ctx context.Context, c *http.Client, u string) (Trace, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.Do(req)
	if err != nil {
		return Trace{}, err
	}
	defer resp.Body.Close()
	var t Trace
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "ip":
			t.IP = v
		case "loc":
			t.Loc = strings.ToUpper(v)
		}
	}
	if net.ParseIP(t.IP) == nil {
		return Trace{}, fmt.Errorf("HTTP %d，没有读到 IP", resp.StatusCode)
	}
	return t, nil
}

func GetRisk(ctx context.Context, c *http.Client, ip string) (*Risk, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, RiskAPI+url.PathEscape(ip), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Referer", CheckPage)
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var r Risk
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return nil, err
	}
	r.CountryCode = strings.ToUpper(r.CountryCode)
	return &r, nil
}

// Target is the service a profile must reach.
type Target struct {
	URL     string
	Headers map[string]string
	OKCodes []int
}

func Reach(ctx context.Context, c *http.Client, t Target) (code int, ms int64, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return 0, 0, err
	}
	for k, v := range t.Headers {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := c.Do(req)
	if err != nil {
		return 0, 0, err
	}
	resp.Body.Close()
	return resp.StatusCode, time.Since(start).Milliseconds(), nil
}

// LocalIPv6 lists global IPv6 addresses on this computer.
func LocalIPv6() []string {
	var out []string
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() != nil {
			continue
		}
		if n.IP.IsGlobalUnicast() && !n.IP.IsPrivate() {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// Run performs every pre-launch check. A Fail item blocks the launch.
func Run(ctx context.Context, proxyURL string, target *Target) *Report {
	rep := &Report{}
	c := Client(proxyURL, 10*time.Second)

	t1, err1 := GetTrace(ctx, c, TraceClaude)
	t2, err2 := GetTrace(ctx, c, TraceCF)
	switch {
	case err1 != nil:
		rep.add("exit", "出口 IP", Fail, "通过节点访问 claude.ai 失败：%v", err1)
	case err2 != nil:
		rep.add("exit", "出口 IP", Fail, "通过节点访问 Cloudflare 失败：%v", err2)
	case t1.IP != t2.IP:
		rep.add("exit", "出口 IP", Fail, "两个检测点看到的出口不一致（%s / %s），节点可能有多个出口", t1.IP, t2.IP)
	default:
		rep.ExitIP, rep.Country = t1.IP, t1.Loc
		rep.add("exit", "出口 IP", OK, "%s（%s）", t1.IP, t1.Loc)
	}

	if rep.ExitIP != "" {
		risk, err := (*Risk)(nil), errors.New("已跳过")
		if RiskAPI != "" {
			risk, err = GetRisk(ctx, c, rep.ExitIP)
		}
		if err != nil {
			rep.Timezone = CountryTZ(rep.Country)
			rep.add("risk", "IP 质量", Warn, "ip.net.coffee 查询失败（%v），时区按国家推断", err)
		} else {
			rep.Risk = risk
			rep.Timezone = risk.Timezone
			if rep.Timezone == "" {
				rep.Timezone = CountryTZ(rep.Country)
			}
			kind := "住宅"
			if risk.Datacenter {
				kind = "机房"
			}
			detail := fmt.Sprintf("信任分 %d · %s · %s %s", risk.TrustScore, kind, risk.Country, risk.City)
			switch {
			case risk.Tor || risk.Abuser:
				rep.add("risk", "IP 质量", Fail, "%s · 被标记为 Tor/滥用，请换节点", detail)
			case risk.TrustScore < 50 || risk.VPN || risk.Proxy:
				rep.add("risk", "IP 质量", Warn, "%s · 风险偏高", detail)
			default:
				rep.add("risk", "IP 质量", OK, "%s", detail)
			}
		}
		if rep.Country == "CN" || rep.Country == "HK" || rep.Country == "MO" {
			rep.add("region", "出口地区", Fail, "出口在 %s，Claude / OpenAI 不支持该地区", rep.Country)
		}
	}

	if target != nil && target.URL != "" {
		code, ms, err := Reach(ctx, c, *target)
		host := target.URL
		if u, e := url.Parse(target.URL); e == nil {
			host = u.Host
		}
		switch {
		case err != nil:
			rep.add("target", "目标服务", Fail, "%s 连接失败：%v", host, err)
		case contains(target.OKCodes, code):
			rep.add("target", "目标服务", OK, "%s 可达 · HTTP %d · %d ms", host, code, ms)
		case code == http.StatusForbidden:
			rep.add("target", "目标服务", Fail, "%s 返回 403，该出口可能被目标服务拒绝", host)
		default:
			rep.add("target", "目标服务", Warn, "%s 返回 HTTP %d · %d ms", host, code, ms)
		}
	}

	if v6 := LocalIPv6(); len(v6) > 0 {
		rep.add("ipv6", "IPv6", Warn, "本机有公网 IPv6（%s）。受保护程序只走代理不受影响，但其他软件可能直连", v6[0])
	} else {
		rep.add("ipv6", "IPv6", OK, "本机没有公网 IPv6")
	}
	return rep
}

func contains(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
