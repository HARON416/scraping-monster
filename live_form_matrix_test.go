//go:build desktop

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

// TestLiveFormMatrix connects the real frontend to the real desktop service,
// using HTTP in place of the Wails webview transport.
func TestLiveFormMatrix(t *testing.T) {
	if os.Getenv("MAPSCOUT_LIVE_MATRIX_TEST") != "1" {
		t.Skip("set MAPSCOUT_LIVE_MATRIX_TEST=1 to run live searches")
	}
	chrome, ok := launcher.LookPath()
	if !ok {
		t.Fatal("Chrome not found")
	}
	for _, mode := range []string{"detailed", "grid"} {
		for _, source := range []string{"location", "custom"} {
			t.Run(mode+"/"+source, func(t *testing.T) {
				t.Setenv("XDG_CONFIG_HOME", t.TempDir())
				service := &ScrapeService{}
				defer func() {
					if service.Status().Running {
						service.Stop()
						for i := 0; i < 50 && service.Status().Running; i++ {
							time.Sleep(100 * time.Millisecond)
						}
					}
				}()
				mux := http.NewServeMux()
				mux.HandleFunc("/wails/runtime", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Args struct {
							Method string            `json:"methodName"`
							Args   []json.RawMessage `json:"args"`
						} `json:"args"`
					}
					_ = json.NewDecoder(r.Body).Decode(&req)
					w.Header().Set("Content-Type", "application/json")
					switch req.Args.Method {
					case "main.ScrapeService.Status":
						_ = json.NewEncoder(w).Encode(service.Status())
					case "main.ScrapeService.StartWithOptions":
						var options SearchOptions
						if len(req.Args.Args) == 0 || json.Unmarshal(req.Args.Args[0], &options) != nil {
							http.Error(w, "invalid options", 400)
							return
						}
						if err := service.StartWithOptions(options); err != nil {
							w.WriteHeader(400)
							_ = json.NewEncoder(w).Encode(map[string]string{"message": err.Error()})
							return
						}
						_, _ = w.Write([]byte("null"))
					default:
						_, _ = w.Write([]byte("null"))
					}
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
				page := browser.MustPage(server.URL).MustWaitLoad().Timeout(15 * time.Second)
				if source == "location" {
					page.MustElement("#keyword").MustInput("coffee shops")
					page.MustElement("#location").MustInput("Chicago")
				} else {
					page.MustEval(`() => document.querySelector('input[value="custom"]').click()`)
					page.MustElement("#queries").MustInput("coffee shops in Chicago, United States")
				}
				if mode != "detailed" {
					page.MustElement("#mode").MustClick()
					index := "1"
					page.MustElement(`[role="option"][data-index="` + index + `"]`).MustClick()
				}
				if mode == "grid" {
					page.MustElement("#bbox").MustInput("41.881,-87.629,41.883,-87.627")
				}
				page.MustElement(".advanced-settings summary").MustClick()
				page.MustEval(`() => {const e=document.querySelector('#depth'); e.value='1'; e.dispatchEvent(new Event('input',{bubbles:true}))}`)
				page.MustElement(".start-button").MustClick()
				deadline := time.Now().Add(150 * time.Second)
				for time.Now().Before(deadline) {
					status := service.Status()
					if len(status.Results) > 0 {
						page.Timeout(10 * time.Second).MustWait(`() => document.querySelectorAll('tbody tr').length > 0`)
						t.Logf("%s/%s: displayed %d live results", mode, source, len(status.Results))
						return
					}
					if status.Phase == "error" || status.Phase == "complete" {
						t.Fatalf("%s: %s (%d results)", status.Phase, status.Message, len(status.Results))
					}
					time.Sleep(time.Second)
				}
				t.Fatal("timed out waiting for live results")
			})
		}
	}
}
