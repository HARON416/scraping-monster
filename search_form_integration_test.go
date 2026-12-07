package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
)

func TestMultipleSearchFormInBrowser(t *testing.T) {
	if os.Getenv("MAPSCRAPER_BROWSER_TEST") == "" {
		t.Skip("set MAPSCRAPER_BROWSER_TEST=1 to run browser integration test")
	}
	chrome, found := launcher.LookPath()
	if !found {
		t.Fatal("Chrome or Chromium not found")
	}
	type requestOptions struct {
		Query           string `json:"query"`
		Email           bool   `json:"email"`
		Reviews         bool   `json:"reviews"`
		Concurrency     int    `json:"concurrency"`
		BrowserPoolSize int    `json:"browserPoolSize"`
		PagesPerBrowser int    `json:"pagesPerBrowser"`
	}
	requests := make(chan requestOptions, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("/wails/runtime", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Args struct {
				MethodName string           `json:"methodName"`
				Args       []requestOptions `json:"args"`
			} `json:"args"`
		}
		_ = json.NewDecoder(r.Body).Decode(&request)
		if request.Args.MethodName == "main.ScrapeService.StartWithOptions" && len(request.Args.Args) > 0 {
			requests <- request.Args.Args[0]
		}
		w.Header().Set("Content-Type", "application/json")
		if request.Args.MethodName == "main.ScrapeService.Status" {
			_, _ = w.Write([]byte(`{"phase":"idle","running":false,"message":"Ready","total":0,"elapsed":"","results":[]}`))
			return
		}
		_, _ = w.Write([]byte(`null`))
	})
	mux.Handle("/", http.FileServer(http.Dir("frontend/dist")))
	server := httptest.NewServer(mux)
	defer server.Close()
	l := launcher.New().Bin(chrome).Headless(true).NoSandbox(true).UserDataDir(t.TempDir())
	url, err := l.Launch()
	if err != nil {
		t.Fatal(err)
	}
	browser := rod.New().ControlURL(url)
	if err := browser.Connect(); err != nil {
		l.Kill()
		t.Fatal(err)
	}
	defer browser.Close()
	page := browser.MustPage(server.URL).MustWaitLoad()
	page.MustElement("#keyword").MustInput("salons, bars")
	page.MustElement("#location").MustInput("Toronto, Vancouver")
	page.MustElement("button.start-button").MustClick()
	select {
	case submitted := <-requests:
		want := "Salons in Toronto, United States\nSalons in Vancouver, United States\nbars in Toronto, United States\nbars in Vancouver, United States"
		if submitted.Query != want || !submitted.Email || !submitted.Reviews || submitted.Concurrency != 8 || submitted.BrowserPoolSize != 2 || submitted.PagesPerBrowser != 4 {
			t.Fatalf("unexpected multiple-search options: %+v", submitted)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("multiple search did not submit")
	}
	page.MustEval(`() => { for (const [id, value] of [['keyword', 'salons'], ['location', 'Toronto']]) { const e = document.getElementById(id); e.value = value; e.dispatchEvent(new Event('input', {bubbles:true})); } }`)
	page.MustElement("button.start-button").MustClick()
	select {
	case submitted := <-requests:
		if submitted.Query != "Salons in Toronto, United States" || submitted.Concurrency != 8 || submitted.BrowserPoolSize != 1 || submitted.PagesPerBrowser != 8 {
			t.Fatalf("unexpected single-search options: %+v", submitted)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("single search did not submit")
	}
}
