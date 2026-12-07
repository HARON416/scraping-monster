package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
)

func TestPatchedScrollWaitsAndPreservesRecycledResults(t *testing.T) {
	if os.Getenv("MAPSCRAPER_BROWSER_TEST") == "" {
		t.Skip("set MAPSCRAPER_BROWSER_TEST=1 to run browser integration test")
	}
	source, err := os.ReadFile("patches/upstream/scroll.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.SplitN(string(source), "const expr = `", 2)
	if len(parts) != 2 {
		t.Fatal("scroll expression not found")
	}
	js, _, ok := strings.Cut(parts[1], "`")
	if !ok {
		t.Fatal("scroll expression not terminated")
	}
	chrome, ok := launcher.LookPath()
	if !ok {
		t.Fatal("Chrome or Chromium not found")
	}
	l := launcher.New().Bin(chrome).Headless(true).NoSandbox(true).UserDataDir(t.TempDir())
	url, err := l.Launch()
	if err != nil {
		t.Fatal(err)
	}
	b := rod.New().ControlURL(url)
	if err := b.Connect(); err != nil {
		l.Kill()
		t.Fatal(err)
	}
	defer b.Close()
	p := b.Timeout(25 * time.Second).MustPage("about:blank")
	if err := p.SetDocumentContent(`<div role="feed"><div jsaction=""><a href="https://www.google.com/maps/place/first">First</a></div></div>`); err != nil {
		t.Fatal(err)
	}
	_, err = p.Eval(`() => { const feed=document.querySelector('[role=feed]'); setTimeout(() => { feed.innerHTML='<div role="article" jsaction=""><a href="https://www.google.com/maps/place/second">Second</a></div>'; }, 750); }`)
	if err != nil {
		t.Fatal(err)
	}
	result, err := p.Eval(js, `div[role="feed"]`)
	if err != nil {
		t.Fatal(err)
	}
	if result.Value.Int() != 1 {
		t.Fatalf("new links = %v, want 1", result.Value)
	}
	links, err := p.Eval(`() => [...document.querySelectorAll('div[role=feed] div[jsaction]>a')].map(a=>a.href).sort()`)
	if err != nil {
		t.Fatal(err)
	}
	if len(links.Value.Arr()) != 2 {
		t.Fatalf("expected both old and new listings, got %v", links.Value)
	}
}
