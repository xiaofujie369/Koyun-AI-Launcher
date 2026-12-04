package koyun_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/xiaofujie369/koyun-ai-launcher/internal/koyun"
	"github.com/xiaofujie369/koyun-ai-launcher/internal/testkit"
)

func TestLoadErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := koyun.Load(filepath.Join(dir, "missing.json")); !errors.Is(err, koyun.ErrNotConnected) {
		t.Fatalf("missing file: %v", err)
	}
	old := filepath.Join(dir, "old.json")
	os.WriteFile(old, []byte(`{"port":19090,"secret":"s"}`), 0o600)
	if _, err := koyun.Load(old); !errors.Is(err, koyun.ErrTooOld) {
		t.Fatalf("old KoyunVPN: %v", err)
	}
}

func TestCurrentNode(t *testing.T) {
	k := testkit.Start(t)
	info, err := koyun.Load(k.APIPath)
	if err != nil {
		t.Fatal(err)
	}
	c := koyun.NewClient(info)
	ctx := context.Background()
	if _, err := c.Version(ctx); err != nil {
		t.Fatal(err)
	}
	n, err := c.CurrentNode(ctx)
	if err != nil || n.Tag != "US-02" || n.User != "n1" {
		t.Fatalf("auto selection: %+v %v", n, err)
	}
	k.Node.Store("JP-01")
	if n, _ = c.CurrentNode(ctx); n.User != "n0" {
		t.Fatalf("manual selection: %+v", n)
	}
	k.Node.Store("gone")
	if _, err := c.CurrentNode(ctx); err == nil {
		t.Fatal("unknown node must fail")
	}
}
