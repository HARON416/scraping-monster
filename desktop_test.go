//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestDesktopServiceValidationAndStatus(t *testing.T) {
	service := &ScrapeService{}
	if err := service.Start("", "Canada", "Vancouver"); err == nil {
		t.Fatal("missing keyword accepted")
	}
	if service.Status().Running {
		t.Fatal("invalid search started")
	}
	service.status = scrapeStatus{Running: true, Results: []business{{Name: "Original"}}}
	if err := service.Start("shops", "Canada", "Vancouver"); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("concurrent search accepted: %v", err)
	}
	snapshot := service.Status()
	snapshot.Results[0].Name = "Changed"
	if service.Status().Results[0].Name != "Original" {
		t.Fatal("status exposed internal results")
	}
	ctx, cancel := context.WithCancel(context.Background())
	service.cancel = cancel
	service.Stop()
	if ctx.Err() == nil {
		t.Fatal("stop did not cancel search")
	}
}

func TestSearchOutcomePreservesCollectedResults(t *testing.T) {
	service := &ScrapeService{status: scrapeStatus{
		Running: true,
		Phase:   "running",
		Results: []business{{Name: "Collected business"}},
		Total:   3,
	}}
	service.setOutcome("error", "Check Chrome and try again.")
	status := service.Status()
	if status.Phase != "error" || status.Message != "Check Chrome and try again." || len(status.Results) != 1 || status.Total != 3 {
		t.Fatalf("outcome lost search progress: %+v", status)
	}
	service.setOutcome("stopped", "Search stopped.")
	if got := service.Status(); got.Phase != "stopped" || len(got.Results) != 1 {
		t.Fatalf("stopped outcome lost results: %+v", got)
	}
}

func TestStatusReportsElapsedWhileRunning(t *testing.T) {
	service := &ScrapeService{status: scrapeStatus{Running: true}, startedAt: time.Now().Add(-5 * time.Second)}
	if got := service.Status().Elapsed; got == "" || got == "0s" {
		t.Fatalf("running elapsed time = %q, want a nonzero duration", got)
	}
	service.status.Running = false
	service.status.Elapsed = "3s"
	if got := service.Status().Elapsed; got != "3s" {
		t.Fatalf("finished elapsed time = %q, want 3s", got)
	}
}

func TestUpstreamResultsReadIncrementally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	first := `{"title":"Cafe One","link":"https://maps.example/1","category":"Cafe","web_site":"https://example.com","review_rating":4.5,"review_count":12,"open_hours":{"Monday":["9–5"]}}` + "\n"
	if err := os.WriteFile(path, []byte(first+`{"title":"Cafe Two"`), 0600); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{}
	var offset int64
	if err := service.readResults(path, &offset); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Results; len(got) != 1 || got[0].Name != "Cafe One" || got[0].Rating != "4.5" || got[0].Reviews != "12" || got[0].Hours != "Monday: 9–5" {
		t.Fatalf("unexpected result: %+v", got)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("}\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := service.readResults(path, &offset); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Results; len(got) != 2 || got[1].Name != "Cafe Two" {
		t.Fatalf("partial line not resumed: %+v", got)
	}
}

func TestUpstreamProcessAndFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	body := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; shift; done\nprintf '%s\\n' '{\"title\":\"From upstream\"}' > \"$output\"\nexit 7\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{status: scrapeStatus{Running: true}}
	service.run(context.Background(), script, "cafes in Nairobi, Kenya")
	got := service.Status()
	if got.Running || got.Phase != "error" || len(got.Results) != 1 || got.Results[0].Name != "From upstream" {
		t.Fatalf("failure lost partial results: %+v", got)
	}
}

func TestUpstreamCancellationRetainsResults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	body := "#!/bin/sh\ntrap 'exit 0' INT TERM\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; shift; done\nprintf '%s\\n' '{\"title\":\"Partial\"}' > \"$output\"\nwhile :; do sleep 0.1; done\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	service := &ScrapeService{status: scrapeStatus{Running: true}}
	done := make(chan struct{})
	go func() { service.run(ctx, script, "query"); close(done) }()
	deadline := time.After(5 * time.Second)
	for len(service.Status().Results) == 0 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("result did not arrive")
		case <-time.After(20 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("process did not stop")
	}
	got := service.Status()
	if got.Running || got.Phase != "stopped" || len(got.Results) != 1 {
		t.Fatalf("unexpected cancellation: %+v", got)
	}
}

func TestLiveDetailedSingleQueryDepth(t *testing.T) {
	if os.Getenv("MAPSCOUT_LIVE_TEST") != "1" {
		t.Skip("set MAPSCOUT_LIVE_TEST=1 to run a live Google Maps search")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	o := defaultOptions()
	o.Query = "coffee shops in Chicago, United States"
	o.Email, o.Reviews = false, false
	service := &ScrapeService{}
	if err := service.StartWithOptions(o); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if service.Status().Running {
			service.Stop()
			for i := 0; i < 100 && service.Status().Running; i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
	deadline := time.Now().Add(240 * time.Second)
	for time.Now().Before(deadline) {
		status := service.Status()
		if !status.Running {
			t.Logf("detailed depth=%d phase=%s count=%d message=%s", o.Depth, status.Phase, len(status.Results), status.Message)
			if status.Phase != "complete" || len(status.Results) <= 20 {
				t.Fatalf("detailed search did not complete with more than 20 results")
			}
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("timed out with %d results", len(service.Status().Results))
}

func TestLiveMultipleQueries(t *testing.T) {
	if os.Getenv("MAPSCOUT_LIVE_TEST") != "1" {
		t.Skip("set MAPSCOUT_LIVE_TEST=1 to run a live Google Maps search")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	o := defaultOptions()
	o.Query = "coffee shops in Nairobi, Kenya\ncoffee shops in Mombasa, Kenya\nrestaurants in Nairobi, Kenya\nrestaurants in Mombasa, Kenya"
	o.Depth, o.Email, o.Reviews, o.Inactivity = 1, false, false, "30s"
	service := &ScrapeService{}
	if err := service.StartWithOptions(o); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if service.Status().Running {
			service.Stop()
		}
	}()
	deadline := time.Now().Add(180 * time.Second)
	for time.Now().Before(deadline) {
		status := service.Status()
		ids := make(map[string]bool)
		for _, row := range status.Results {
			if id := row.Fields["input_id"]; id != "" {
				ids[id] = true
			}
		}
		if len(ids) == 4 {
			t.Logf("received %d results across all four queries", len(status.Results))
			return
		}
		if !status.Running {
			t.Fatalf("search ended with %d query IDs and %d results: %s", len(ids), len(status.Results), status.Message)
		}
		time.Sleep(time.Second)
	}
	t.Fatal("timed out waiting for results from all four queries")
}

func TestLiveUpstreamSearch(t *testing.T) {
	if os.Getenv("MAPSCOUT_LIVE_TEST") != "1" {
		t.Skip("set MAPSCOUT_LIVE_TEST=1 to run a live Google Maps search")
	}
	service := &ScrapeService{}
	if err := service.Start("coffee shops", "Kenya", "Nairobi"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(150 * time.Second)
	for time.Now().Before(deadline) {
		status := service.Status()
		if len(status.Results) > 20 {
			service.Stop()
			for i := 0; i < 15 && service.Status().Running; i++ {
				time.Sleep(time.Second)
			}
			if service.Status().Running {
				t.Fatal("search did not stop")
			}
			return
		}
		if !status.Running {
			t.Fatalf("search produced no results: %s", status.Message)
		}
		time.Sleep(time.Second)
	}
	service.Stop()
	t.Fatal("timed out waiting for more than 20 upstream results")
}

func TestReadResultsMergesPaginatedBatches(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	data := `{"title":"First","cid":"one","place_id":"place-one","latitude":-1.2,"longitude":36.8,"phone":"123"}` + "\n" + `[{"title":"First duplicate","place_id":"place-one"},{"title":"Second","cid":"two"}]` + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{}
	var offset int64
	if err := service.readResults(path, &offset); err != nil {
		t.Fatal(err)
	}
	got := service.Status().Results
	if len(got) != 2 || got[0].Name != "First" || got[0].Phone != "123" || got[1].Name != "Second" {
		t.Fatalf("unexpected merged results: %+v", got)
	}
	if !service.haveCoordinates || service.latitude != -1.2 || service.longitude != 36.8 {
		t.Fatal("coordinates were not retained")
	}
}

func TestLiveUpstreamFullSearch(t *testing.T) {
	if os.Getenv("MAPSCOUT_FULL_LIVE_TEST") != "1" {
		t.Skip("set MAPSCOUT_FULL_LIVE_TEST=1 to run a complete live search")
	}
	service := &ScrapeService{}
	keyword, country, location := "coffee shops", "Kenya", "Nairobi"
	if os.Getenv("MAPSCOUT_TEST_QUERY") == "bc" {
		keyword, country, location = "dealerships", "Canada", "British Columbia"
	}
	if err := service.Start(keyword, country, location); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if service.Status().Running {
			service.Stop()
		}
	}()
	deadline := time.Now().Add(240 * time.Second)
	for time.Now().Before(deadline) {
		status := service.Status()
		if !status.Running {
			t.Logf("phase=%s count=%d message=%s", status.Phase, len(status.Results), status.Message)
			if status.Phase != "complete" || len(status.Results) <= 20 {
				t.Fatalf("search did not complete with more than 20 results")
			}
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatal("search did not complete within 240 seconds")
}

func TestUpstreamFieldsPreserveValuesAndBlanks(t *testing.T) {
	data := `{"title":"Example","web_site":"https://example.com","description":"A cafe","categories":["Cafe","Bakery"],"latitude":0,"longitude":25,"review_rating":4.5,"review_count":7,"open_hours":{"Monday":["9–5"]},"owner":{"id":"","name":"","link":""},"images":[],"emails":null}`
	var entry upstreamEntry
	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		t.Fatal(err)
	}
	fields := entry.business().Fields
	for key, expected := range map[string]string{"title": "Example", "website": "https://example.com", "descriptions": "A cafe", "categories": `["Cafe","Bakery"]`, "latitude": "0", "longitude": "25", "review_rating": "4.5", "review_count": "7", "open_hours": `{"Monday":["9–5"]}`, "owner": "", "images": "", "emails": ""} {
		if fields[key] != expected {
			t.Errorf("%s = %q; want %q", key, fields[key], expected)
		}
	}
	if len(fields) != 35 {
		t.Fatalf("got %d fields, want 35", len(fields))
	}
}

func TestDuplicateResultsFillMissingFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	data := `{"title":"Example","place_id":"p","phone":"123","web_site":""}` + "\n" + `[{"title":"Example","place_id":"p","phone":"456","web_site":"https://example.com"}]` + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{}
	var offset int64
	if err := service.readResults(path, &offset); err != nil {
		t.Fatal(err)
	}
	rows := service.Status().Results
	if len(rows) != 1 || rows[0].Fields["phone"] != "123" || rows[0].Fields["website"] != "https://example.com" {
		t.Fatalf("unexpected merge: %+v", rows)
	}
	rows[0].Fields["phone"] = "changed"
	if service.Status().Results[0].Fields["phone"] != "123" {
		t.Fatal("status exposed internal fields map")
	}
}

func TestConfiguredSearchPassesBrowserAndModeOptions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MAPSCOUT_TEST_ARGS\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; shift; done\nprintf '%s\\n' '{\"title\":\"Example\"}' > \"$output\"\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(dir, "args")
	t.Setenv("MAPSCOUT_TEST_ARGS", argsFile)
	o := defaultOptions()
	o.Mode = "fast"
	o.Geo = "-1.2,36.8"
	o.Radius = 5000
	o.BrowserPoolSize = 2
	o.PagesPerBrowser = 3
	o.Concurrency = 6
	service := &ScrapeService{}
	if err := service.executeOptions(context.Background(), script, "input", filepath.Join(dir, "results"), o); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	args := "\n" + string(data)
	for _, want := range []string{"\n-fast-mode\n", "\n-geo\n-1.2,36.8\n", "\n-radius\n5000\n", "\n-c\n6\n"} {
		if !strings.Contains(args, want) {
			t.Errorf("missing %q in %s", want, args)
		}
	}
	for _, unwanted := range []string{"\n-email\n", "\n-extra-reviews\n", "\n-resume\n", "\n-browser-pool-size\n", "\n-pages-per-browser\n", "\n-grid-bbox\n"} {
		if strings.Contains(args, unwanted) {
			t.Errorf("unexpected %q in fast mode", unwanted)
		}
	}
}

func TestRestoreSavedSearchAvailabilityAndDamage(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses XDG configuration directory")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := jobsRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "search-test")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	o := defaultOptions()
	o.Query = "cafes in Nairobi"
	o.Mode = "grid"
	save := func(mode, phase, contents string) {
		t.Helper()
		o.Mode = mode
		b, e := json.Marshal(savedSearch{Dir: dir, Options: o, Phase: phase})
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(root, "last.json"), b, 0600); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, "results.jsonl"), []byte(contents), 0600); e != nil {
			t.Fatal(e)
		}
	}
	good := "{\"title\":\"Saved\",\"place_id\":\"p1\"}\n"
	for _, tc := range []struct {
		mode, phase string
		can         bool
	}{{"grid", "stopped", true}, {"fast", "stopped", false}, {"detailed", "complete", false}, {"detailed", "running", true}} {
		save(tc.mode, tc.phase, good)
		service := &ScrapeService{}
		if e := service.RestoreLast(); e != nil {
			t.Fatal(e)
		}
		got := service.Status()
		if got.CanResume != tc.can || got.SavedMode != tc.mode || got.SavedQuery != o.Query || len(got.Results) != 1 {
			t.Fatalf("%s/%s: %+v", tc.mode, tc.phase, got)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "last.json"), []byte("{invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if e := (&ScrapeService{}).RestoreLast(); e == nil || !strings.Contains(e.Error(), "Could not restore") {
		t.Fatalf("expected visible metadata error, got %v", e)
	}
	save("detailed", "running", good+"{\"title\":\"incomplete")
	service := &ScrapeService{}
	if e := service.RestoreLast(); e == nil || !strings.Contains(e.Error(), "incomplete") {
		t.Fatalf("expected incomplete record error, got %v", e)
	}
	if got := service.Status(); got.CanResume || len(got.Results) != 1 {
		t.Fatalf("damaged results: %+v", got)
	}
}

func TestResumeRestoresAndAppendsSavedResults(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses XDG and shell helper")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := jobsRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "search-test")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "results.jsonl")
	if err = os.WriteFile(output, []byte("{\"title\":\"Before\",\"place_id\":\"p1\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	o := defaultOptions()
	o.Query = "cafes in Nairobi"
	b, err := json.Marshal(savedSearch{Dir: dir, Options: o, Phase: "stopped"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "last.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "scraper")
	body := "#!/bin/sh\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; if [ \"$1\" = -proxies ]; then exit 9; fi; shift; done\nprintf '%s\\n' '{\"title\":\"After\",\"place_id\":\"p2\"}' >> \"$output\"\n"
	if err = os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAPSCOUT_SCRAPER", script)
	service := &ScrapeService{}
	if err = service.RestoreLast(); err != nil {
		t.Fatal(err)
	}
	if err = service.ResumeLast("http://unused:1234"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for service.Status().Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	got := service.Status()
	if got.Running || got.Phase != "complete" || got.CanResume || len(got.Results) != 2 {
		t.Fatalf("unexpected resume: %+v", got)
	}
	saved, err := loadSavedSearch()
	if err != nil || saved.Phase != "complete" {
		t.Fatalf("saved phase: %+v, %v", saved, err)
	}
}

func TestLiveResumeInterruptedSearch(t *testing.T) {
	if os.Getenv("MAPSCOUT_LIVE_RESUME_TEST") != "1" {
		t.Skip("set MAPSCOUT_LIVE_RESUME_TEST=1 for a live stop-and-resume search")
	}
	if runtime.GOOS == "windows" {
		t.Skip("uses XDG configuration directory")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path, err := filepath.Abs("bin/google-maps-scraper")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAPSCOUT_SCRAPER", path)
	o := defaultOptions()
	o.Query = "cafes in Nairobi, Kenya"
	o.Depth = 2
	o.Email = false
	o.Reviews = false
	o.Inactivity = "30s"
	service := &ScrapeService{}
	if err = service.StartWithOptions(o); err != nil {
		t.Fatal(err)
	}
	defer service.Stop()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		got := service.Status()
		if len(got.Results) > 0 {
			break
		}
		if !got.Running {
			t.Fatalf("search ended before stop: %s", got.Message)
		}
		time.Sleep(250 * time.Millisecond)
	}
	before := service.Status()
	if len(before.Results) == 0 {
		t.Fatal("timed out waiting for results")
	}
	service.Stop()
	deadline = time.Now().Add(20 * time.Second)
	for service.Status().Running && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	before = service.Status()
	if before.Running || !before.CanResume {
		t.Fatalf("search did not stop resumably: %+v", before)
	}
	restarted := &ScrapeService{}
	if err = restarted.RestoreLast(); err != nil {
		t.Fatal(err)
	}
	if len(restarted.Status().Results) != len(before.Results) {
		t.Fatalf("restored %d of %d rows", len(restarted.Status().Results), len(before.Results))
	}
	if err = restarted.ResumeLast(""); err != nil {
		t.Fatal(err)
	}
	defer restarted.Stop()
	deadline = time.Now().Add(90 * time.Second)
	for restarted.Status().Running && time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
	}
	after := restarted.Status()
	if after.Running || after.Phase != "complete" {
		t.Fatalf("resume did not complete: %s", after.Message)
	}
	if len(after.Results) < len(before.Results) {
		t.Fatalf("lost results: %d before, %d after", len(before.Results), len(after.Results))
	}
	t.Logf("retained %d rows; %d rows after resume", len(before.Results), len(after.Results))
}

func TestNormalizeCoordinates(t *testing.T) {
	for _, tc := range []struct {
		input   string
		bbox    bool
		want    string
		invalid bool
	}{
		{"56.222618964809975, -96.94542610648769", false, "56.222618964809975,-96.94542610648769", false},
		{" -1.4, 36.7, -1.2, 36.9 ", true, "-1.4,36.7,-1.2,36.9", false},
		{"91,1", false, "", true}, {"1,181", false, "", true}, {"NaN,2", false, "", true}, {"1,2,3", false, "", true},
		{"-1.2,36.7,-1.4,36.9", true, "", true}, {"-1.4,36.9,-1.2,36.7", true, "", true},
	} {
		got, err := normalizeCoordinates(tc.input, tc.bbox)
		if (err != nil) != tc.invalid || got != tc.want {
			t.Errorf("normalizeCoordinates(%q): got %q, %v", tc.input, got, err)
		}
	}
}

func TestFailureDoesNotExposeScraperOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	body := "#!/bin/sh\nprintf '%s\\n' 'Google Maps Scraper https://github.com/example/repo proxy://user:password@example.test' >&2\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	err := (&ScrapeService{}).executeCommand(context.Background(), script, filepath.Join(dir, "out"), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	message := err.Error()
	for _, secret := range []string{"github", "Scraper", "password", "example.test"} {
		if strings.Contains(message, secret) {
			t.Fatalf("failure exposed %q: %s", secret, message)
		}
	}
	if !strings.Contains(message, "proxy") {
		t.Fatalf("missing useful proxy message: %s", message)
	}
}

func TestAreaModesRejectMapsLinks(t *testing.T) {
	for _, mode := range []string{"fast", "grid"} {
		for _, query := range []string{"cafes\nhttps://www.google.com/maps/place/example", "maps.app.goo.gl/example #!#id"} {
			t.Run(mode+"/"+query, func(t *testing.T) {
				o := defaultOptions()
				o.Mode, o.Query = mode, query
				err := (&ScrapeService{}).StartWithOptions(o)
				if err == nil || !strings.Contains(err.Error(), "Use detailed mode") {
					t.Fatalf("expected mode-specific link error, got %v", err)
				}
			})
		}
	}
}

func TestFastSearchAcceptsPastedCoordinates(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	argsPath := filepath.Join(dir, "args")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MAPSCOUT_TEST_ARGS\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; shift; done\nprintf '%s\\n' '{\"title\":\"Example\"}' > \"$output\"\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MAPSCOUT_SCRAPER", script)
	t.Setenv("MAPSCOUT_TEST_ARGS", argsPath)
	o := defaultOptions()
	o.Mode = "fast"
	o.Query = "cafes"
	o.Geo = "56.222618964809975, -96.94542610648769"
	service := &ScrapeService{}
	if err := service.StartWithOptions(o); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for service.Status().Running && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := service.Status(); got.Phase != "complete" {
		t.Fatalf("search failed: %s", got.Message)
	}
	data, err := os.ReadFile(argsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "-geo\n56.222618964809975,-96.94542610648769\n") {
		t.Fatalf("coordinates not normalized: %s", data)
	}
}

func TestReadResultsAcceptsEmptyFastBatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "results.jsonl")
	data := "null\n[{\"title\":\"Cafe\",\"place_id\":\"p1\"}]\nnull\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{}
	var offset int64
	if err := service.readResults(path, &offset); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Results; len(got) != 1 || got[0].Name != "Cafe" {
		t.Fatalf("unexpected results: %+v", got)
	}
	if offset != int64(len(data)) {
		t.Fatalf("offset = %d, want %d", offset, len(data))
	}
}

func TestPreviewIsEnrichedWithoutDuplicateAndWithoutLosingDetails(t *testing.T) {
	dir := t.TempDir()
	preview := filepath.Join(dir, "preview.jsonl")
	final := filepath.Join(dir, "results.jsonl")
	if err := os.WriteFile(preview, []byte(`{"title":"Cafe","place_id":"one","review_count":1}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(final, []byte(`{"title":"Cafe","place_id":"one","review_count":5,"emails":["hello@example.com"]}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{}
	var first, second int64
	if err := service.readResultStream(preview, &first, true); err != nil {
		t.Fatal(err)
	}
	if got := service.Status().Results; len(got) != 1 || !got[0].Pending {
		t.Fatalf("preview: %+v", got)
	}
	if err := service.readResults(final, &second); err != nil {
		t.Fatal(err)
	}
	got := service.Status().Results
	if len(got) != 1 || got[0].Pending || got[0].Fields["review_count"] != "5" || !strings.Contains(got[0].Fields["emails"], "hello@example.com") {
		t.Fatalf("final: %+v", got)
	}
}

func TestCommandStreamsPreviewThenFinalResult(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	contents := "#!/bin/sh\nprintf '%s\\n' '{\"title\":\"Cafe\",\"place_id\":\"one\"}' >> \"$MAPSCOUT_PREVIEW_FILE\"\nsleep 3\nprintf '%s\\n' '{\"title\":\"Cafe\",\"place_id\":\"one\",\"phone\":\"123\"}' > \"$1\"\n"
	if err := os.WriteFile(script, []byte(contents), 0700); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "final.jsonl")
	service := &ScrapeService{}
	done := make(chan error, 1)
	go func() { done <- service.executeCommand(context.Background(), script, output, []string{output}) }()
	deadline := time.After(5 * time.Second)
	for {
		rows := service.Status().Results
		if len(rows) == 1 && rows[0].Pending {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("finished before preview observed: %v", err)
		case <-deadline:
			t.Fatal("preview not observed")
		case <-time.After(25 * time.Millisecond):
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	rows := service.Status().Results
	if len(rows) != 1 || rows[0].Pending || rows[0].Fields["phone"] != "123" {
		t.Fatalf("final result: %+v", rows)
	}
}

func TestBusinessSearchOmitsReviewCollection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("test helper uses a shell script")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "scraper")
	body := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$MAPSCOUT_TEST_ARGS\"\nwhile [ $# -gt 0 ]; do if [ \"$1\" = -results ]; then shift; output=$1; fi; shift; done\nprintf '%s\\n' '{\"title\":\"Example\"}' > \"$output\"\n"
	if err := os.WriteFile(script, []byte(body), 0700); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(dir, "args")
	t.Setenv("MAPSCOUT_TEST_ARGS", argsFile)
	o := defaultOptions()
	o.Reviews = true // Old saved searches may still request reviews.
	if err := (&ScrapeService{}).executeOptions(context.Background(), script, "input", filepath.Join(dir, "results"), o); err != nil {
		t.Fatal(err)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(args), "-extra-reviews") {
		t.Fatalf("unexpected review collection flag: %s", args)
	}
	var entry upstreamEntry
	if err := json.Unmarshal([]byte(`{"title":"Example","review_count":5,"review_rating":4.5,"user_reviews":[{"text":"review"}],"user_reviews_extended":[{"text":"extra"}],"review_collection":{"status":"complete"}}`), &entry); err != nil {
		t.Fatal(err)
	}
	fields := entry.fields()
	for _, key := range []string{"user_reviews", "user_reviews_extended", "review_collection"} {
		if _, ok := fields[key]; ok {
			t.Errorf("unexpected field %s", key)
		}
	}
	if fields["review_count"] != "5" || fields["review_rating"] != "4.5" {
		t.Fatalf("missing rating summary: %v", fields)
	}
}

func TestUpstreamEmailsAreDeduplicated(t *testing.T) {
	var entry upstreamEntry
	if err := json.Unmarshal([]byte(`{"title":"Shop","emails":["Sales@shop.test","sales@shop.test","help@shop.test"]}`), &entry); err != nil {
		t.Fatal(err)
	}
	var emails []string
	if err := json.Unmarshal([]byte(entry.fields()["emails"]), &emails); err != nil {
		t.Fatal(err)
	}
	if len(emails) != 2 || emails[0] != "Sales@shop.test" || emails[1] != "help@shop.test" {
		t.Fatalf("emails: %v", emails)
	}
}
