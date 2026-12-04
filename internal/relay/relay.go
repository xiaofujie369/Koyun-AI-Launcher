// Package relay is a loopback HTTP proxy that the launched programs use.
//
// It forwards every request to KoyunVPN's password-protected test-in inbound,
// adding the credentials itself, so:
//   - programs that cannot send proxy credentials (Electron, Chrome) still work;
//   - the KoyunVPN secret never appears in a child's environment;
//   - ending a session closes the listener and every open tunnel at once, before
//     the processes are killed.
package relay

import (
	"bufio"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type Upstream struct {
	Addr string // 127.0.0.1:<testPort>
	User string
	Pass string
}

func (u Upstream) auth() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(u.User+":"+u.Pass))
}

type HostStat struct {
	Host   string    `json:"host"`
	Count  int       `json:"count"`
	Failed int       `json:"failed"`
	Last   time.Time `json:"last"`
}

type Relay struct {
	up     Upstream
	ln     net.Listener
	paused atomic.Bool

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
	hosts  map[string]*HostStat
}

func Start(up Upstream) (*Relay, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	r := &Relay{up: up, ln: ln, conns: map[net.Conn]struct{}{}, hosts: map[string]*HostStat{}}
	go r.serve()
	return r, nil
}

func (r *Relay) Port() int { return r.ln.Addr().(*net.TCPAddr).Port }

func (r *Relay) URL() string { return "http://127.0.0.1:" + strconv.Itoa(r.Port()) }

// Close stops accepting and cuts every connection.
func (r *Relay) Close() {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return
	}
	r.closed = true
	conns := r.conns
	r.conns = map[net.Conn]struct{}{}
	r.mu.Unlock()
	r.ln.Close()
	for c := range conns {
		c.Close()
	}
}

// Pause refuses new requests and cuts current ones; Resume lets them through again.
func (r *Relay) Pause() {
	r.paused.Store(true)
	r.mu.Lock()
	conns := r.conns
	r.conns = map[net.Conn]struct{}{}
	r.mu.Unlock()
	for c := range conns {
		c.Close()
	}
}

func (r *Relay) Resume() { r.paused.Store(false) }

// Hosts returns the most recent destinations, newest first.
func (r *Relay) Hosts(limit int) []HostStat {
	r.mu.Lock()
	out := make([]HostStat, 0, len(r.hosts))
	for _, h := range r.hosts {
		out = append(out, *h)
	}
	r.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Last.After(out[j].Last) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (r *Relay) track(c net.Conn) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return false
	}
	r.conns[c] = struct{}{}
	return true
}

func (r *Relay) untrack(c net.Conn) {
	r.mu.Lock()
	delete(r.conns, c)
	r.mu.Unlock()
	c.Close()
}

func (r *Relay) record(host string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.hosts[host]
	if h == nil {
		if len(r.hosts) >= 500 {
			return
		}
		h = &HostStat{Host: host}
		r.hosts[host] = h
	}
	h.Count++
	if !ok {
		h.Failed++
	}
	h.Last = time.Now()
}

func (r *Relay) serve() {
	for {
		c, err := r.ln.Accept()
		if err != nil {
			return
		}
		go r.handle(c)
	}
}

func reply(c net.Conn, code int, msg string) {
	fmt.Fprintf(c, "HTTP/1.1 %d %s\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		code, http.StatusText(code), len(msg), msg)
}

func (r *Relay) handle(client net.Conn) {
	if !r.track(client) {
		client.Close()
		return
	}
	defer r.untrack(client)
	if r.paused.Load() {
		reply(client, http.StatusServiceUnavailable, "Koyun AI: session paused")
		return
	}
	br := bufio.NewReader(client)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if req.Method == http.MethodConnect {
		r.tunnel(client, br, req)
		return
	}
	if req.URL.Host == "" {
		reply(client, http.StatusBadRequest, "Koyun AI: not a proxy request")
		return
	}
	r.forward(client, req)
}

func (r *Relay) dialUpstream() (net.Conn, error) {
	up, err := net.DialTimeout("tcp", r.up.Addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	if !r.track(up) {
		up.Close()
		return nil, errors.New("relay closed")
	}
	return up, nil
}

func (r *Relay) tunnel(client net.Conn, clientBuf *bufio.Reader, req *http.Request) {
	host := req.Host
	up, err := r.dialUpstream()
	if err != nil {
		r.record(host, false)
		reply(client, http.StatusBadGateway, "Koyun AI: KoyunVPN proxy unreachable")
		return
	}
	defer r.untrack(up)
	up.SetDeadline(time.Now().Add(15 * time.Second))
	fmt.Fprintf(up, "CONNECT %s HTTP/1.1\r\nHost: %s\r\nProxy-Authorization: %s\r\n\r\n", host, host, r.up.auth())
	upBuf := bufio.NewReader(up)
	resp, err := http.ReadResponse(upBuf, req)
	if err != nil {
		r.record(host, false)
		reply(client, http.StatusBadGateway, "Koyun AI: upstream error")
		return
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		r.record(host, false)
		reply(client, http.StatusBadGateway, fmt.Sprintf("Koyun AI: upstream HTTP %d", resp.StatusCode))
		return
	}
	up.SetDeadline(time.Time{})
	r.record(host, true)
	if _, err := io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { pipe(up, clientBuf, client); done <- struct{}{} }()
	go func() { pipe(client, upBuf, up); done <- struct{}{} }()
	<-done
}

// pipe copies already-buffered bytes, then the rest of the stream.
func pipe(dst net.Conn, src *bufio.Reader, srcConn net.Conn) {
	if n := src.Buffered(); n > 0 {
		b, _ := src.Peek(n)
		if _, err := dst.Write(b); err != nil {
			return
		}
		src.Discard(n)
	}
	io.Copy(dst, srcConn)
	if tc, ok := dst.(*net.TCPConn); ok {
		tc.CloseWrite()
	}
}

// forward sends one plain-HTTP request through the upstream proxy.
func (r *Relay) forward(client net.Conn, req *http.Request) {
	host := req.URL.Host
	up, err := r.dialUpstream()
	if err != nil {
		r.record(host, false)
		reply(client, http.StatusBadGateway, "Koyun AI: KoyunVPN proxy unreachable")
		return
	}
	defer r.untrack(up)
	req.Header.Del("Proxy-Authorization")
	req.Header.Del("Proxy-Connection")
	req.Header.Set("Proxy-Authorization", r.up.auth())
	req.Close = true
	if err := req.WriteProxy(up); err != nil {
		r.record(host, false)
		return
	}
	resp, err := http.ReadResponse(bufio.NewReader(up), req)
	if err != nil {
		r.record(host, false)
		reply(client, http.StatusBadGateway, "Koyun AI: upstream error")
		return
	}
	defer resp.Body.Close()
	r.record(host, resp.StatusCode != http.StatusProxyAuthRequired)
	resp.Close = true
	resp.Write(client)
}
