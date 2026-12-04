package relay_test

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/relay"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/testkit"
)

func client(r *relay.Relay) *http.Client {
	u, _ := url.Parse(r.URL())
	return &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{
		Proxy: http.ProxyURL(u), TLSClientConfig: nil, DisableKeepAlives: true,
	}}
}

func TestRelayForwardsWithAuth(t *testing.T) {
	k := testkit.Start(t)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != "" {
			t.Error("proxy credentials leaked to the destination")
		}
		fmt.Fprint(w, "plain-ok")
	}))
	defer plain.Close()
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "tls-ok") }))
	defer tlsSrv.Close()

	r, err := relay.Start(relay.Upstream{Addr: fmt.Sprintf("127.0.0.1:%d", k.TestPort), User: "n0", Pass: k.TestSecret})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	// sing-box would route loopback destinations directly; use the container's LAN-free path anyway.
	resp, err := client(r).Get(plain.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "plain-ok" {
		t.Fatalf("plain HTTP: %q", body)
	}

	c := client(r)
	c.Transport.(*http.Transport).TLSClientConfig = tlsSrv.Client().Transport.(*http.Transport).TLSClientConfig
	resp, err = c.Get(tlsSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "tls-ok" {
		t.Fatalf("CONNECT: %q", body)
	}
	if hs := r.Hosts(10); len(hs) != 2 {
		t.Fatalf("hosts: %+v", hs)
	}
}

func TestRelayWrongSecretFails(t *testing.T) {
	k := testkit.Start(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "x") }))
	defer srv.Close()
	r, _ := relay.Start(relay.Upstream{Addr: fmt.Sprintf("127.0.0.1:%d", k.TestPort), User: "n0", Pass: "stale"})
	defer r.Close()
	resp, err := client(r).Get(srv.URL)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatal("stale credentials must not get through")
		}
	}
}

// Close must cut tunnels that are already open.
func TestRelayCloseCutsTunnels(t *testing.T) {
	k := testkit.Start(t)
	echo, _ := net.Listen("tcp", "127.0.0.1:0")
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go io.Copy(c, c)
		}
	}()
	r, _ := relay.Start(relay.Upstream{Addr: fmt.Sprintf("127.0.0.1:%d", k.TestPort), User: "n1", Pass: k.TestSecret})
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", r.Port()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n\r\n", echo.Addr(), echo.Addr())
	br := bufio.NewReader(conn)
	line, _ := br.ReadString('\n')
	if line != "HTTP/1.1 200 Connection Established\r\n" {
		t.Fatalf("CONNECT reply %q", line)
	}
	br.ReadString('\n')
	fmt.Fprint(conn, "ping")
	buf := make([]byte, 4)
	if _, err := io.ReadFull(br, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo: %q %v", buf, err)
	}
	r.Close()
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := br.ReadByte(); err == nil {
		t.Fatal("tunnel still open after Close")
	}
	if _, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", r.Port()), time.Second); err == nil {
		t.Fatal("relay still accepting after Close")
	}
}
