//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

func TestDecodeNetworkReviews(t *testing.T) {
	author := make([]any, 6)
	author[2], author[5] = []any{"https://example.test/author"}, []any{"Alice"}
	details := make([]any, 7)
	details[4], details[6] = author, "2 weeks ago"
	text := make([]any, 16)
	text[15] = []any{[]any{"Full review"}}
	reply := make([]any, 15)
	reply[14] = []any{[]any{"Thanks"}}
	review := []any{[]any{"review-1", details, text, reply}}
	payload, _ := json.Marshal([]any{nil, "next-token", []any{review, []any{nil}}})
	frame, _ := json.Marshal([]any{[]any{"wrb.fr", "qv9Egd", string(payload)}})
	rows := decodeNetworkReviews(append([]byte(")]}'\n123\n"), frame...))
	if len(rows) != 1 {
		t.Fatalf("expected one valid row, got %d", len(rows))
	}
	want := map[string]string{"review_id": "review-1", "Name": "Alice", "When": "2 weeks ago", "Description": "Full review", "author_url": "https://example.test/author", "reply_text": "Thanks", "source": "google_maps_network"}
	for key, value := range want {
		if rows[0][key] != value {
			t.Errorf("%s: got %q, want %q", key, rows[0][key], value)
		}
	}
	if got := decodeNetworkReviews([]byte("bad response")); len(got) != 0 {
		t.Fatalf("malformed response returned %d rows", len(got))
	}
}

func TestReviewPaginationRequiresRecognizedTerminalResponse(t *testing.T) {
	frame := func(token any, reviews any) []byte {
		payload, _ := json.Marshal([]any{nil, token, reviews})
		result, _ := json.Marshal([]any{[]any{"wrb.fr", "qv9Egd", string(payload)}})
		return result
	}
	reviews := []any{[]any{[]any{"review-1"}}}
	for _, tc := range []struct {
		token, reviews any
		known, end     bool
	}{
		{nil, reviews, true, true}, {"next", reviews, true, false},
		{"", reviews, false, false}, {nil, []any{}, false, false},
		{nil, "unexpected", false, false}, {42, reviews, false, false},
	} {
		_, known, end := decodeNetworkReviewPage(frame(tc.token, tc.reviews))
		if known != tc.known || (known && end != tc.end) {
			t.Errorf("token=%v reviews=%v: known=%t end=%t", tc.token, tc.reviews, known, end)
		}
	}
}

func TestReviewPaginationWaitsForRequestsAndIgnoresStaleResponses(t *testing.T) {
	p := &reviewNetworkProgress{}
	first, second := p.start(), p.start()
	if end, waiting := p.state(); end || !waiting {
		t.Fatal("pending requests should keep collection waiting")
	}
	p.finish(second, true, true)
	if p.atEnd() {
		t.Fatal("accepted terminal response while another request is pending")
	}
	p.finish(first, true, false)
	if !p.atEnd() {
		t.Fatal("older response replaced the terminal response")
	}
	third := p.start()
	if p.atEnd() {
		t.Fatal("accepted terminal response while a new request is pending")
	}
	p.finish(third, false, false)
	if p.atEnd() {
		t.Fatal("failed response must leave completion unconfirmed")
	}
	if _, waiting := p.state(); waiting {
		t.Fatal("failed response should not keep collection waiting indefinitely")
	}
}

func TestReviewBrowserRestartLive(t *testing.T) {
	if os.Getenv("MAPSCOUT_REVIEW_TEST_BROWSER_RESTART") != "1" {
		t.Skip("live browser restart check disabled")
	}
	chrome, ok := launcher.LookPath()
	if !ok {
		t.Fatal("Chrome not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	profile := t.TempDir()
	for _, headless := range []bool{true, false, true} {
		browser, _, err := openReviewBrowser(ctx, chrome, profile, headless)
		if err != nil {
			t.Fatalf("open browser (headless=%t): %v", headless, err)
		}
		if err := browser.Context(context.Background()).Close(); err != nil {
			t.Fatalf("close browser: %v", err)
		}
	}
}

func TestReviewBrowserHeadlessWindowSize(t *testing.T) {
	l := newReviewBrowserLauncher("/chrome", "/profile", 43210, true)
	if !l.Has("headless") || l.Get("window-size") != "1920,1080" {
		t.Fatal("headless review browser must use the desktop window size")
	}
	if newReviewBrowserLauncher("/chrome", "/profile", 43210, false).Has("headless") {
		t.Fatal("sign-in browser must remain visible")
	}
}

func TestReviewSnapshotTracksChangedCardsLive(t *testing.T) {
	if os.Getenv("MAPSCOUT_REVIEW_SNAPSHOT_TEST") != "1" {
		t.Skip("browser snapshot check disabled")
	}
	chrome, ok := launcher.LookPath()
	if !ok {
		t.Fatal("Chrome not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	browser, page, err := openReviewBrowser(ctx, chrome, t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Context(context.Background()).Close()
	if err := page.SetDocumentContent(`<html><body><main role="main" aria-label="Place"><button role="tab" aria-selected="true">Reviews</button><div class="jftiEf" data-review-id="one"><span class="d4r55">Alice</span><div class="MyEned"><span class="wiI7pd">First</span></div></div></main></body></html>`); err != nil {
		t.Fatal(err)
	}
	p := rodReviewPage{page}
	first, err := p.snapshot(ctx)
	if err != nil || len(first.Cards) != 1 || first.Cards[0]["Description"] != "First" {
		t.Fatalf("first snapshot: %+v, %v", first, err)
	}
	unchanged, err := p.snapshot(ctx)
	if err != nil || len(unchanged.Cards) != 0 {
		t.Fatalf("unchanged snapshot: %+v, %v", unchanged, err)
	}
	_, err = page.Eval(`() => { document.querySelector('.wiI7pd').textContent='Edited'; document.querySelector('main').insertAdjacentHTML('beforeend', '<div class="jftiEf" data-review-id="two"><span class="d4r55">Bob</span><button class="Tya61d" style="background-image:url(https://example.com/image.jpg)"></button></div>'); }`)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := p.snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]string{}
	for _, row := range changed.Cards {
		byID[row["review_id"]] = row
	}
	if len(byID) != 2 || byID["one"]["Description"] != "Edited" || !strings.Contains(byID["two"]["Images"], "https://example.com/image.jpg") {
		t.Fatalf("changed cards not captured: %+v", changed.Cards)
	}
	_, err = page.Eval(`() => document.querySelector('main').insertAdjacentHTML('beforeend', '<div id="pending-card"></div>')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.snapshot(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = page.Eval(`() => { const c = document.querySelector('#pending-card'); c.className = 'jftiEf'; c.dataset.reviewId = 'three'; c.innerHTML = '<span class="d4r55">Carol</span>'; }`)
	if err != nil {
		t.Fatal(err)
	}
	late, err := p.snapshot(ctx)
	if err != nil || len(late.Cards) != 1 || late.Cards[0]["review_id"] != "three" {
		t.Fatalf("late card identity not captured: %+v, %v", late, err)
	}
}

func TestLocalReviewsMergeNetworkAndDOM(t *testing.T) {
	s := &ScrapeService{}
	page := &fakeLocalReviewPage{}
	network := make(chan []map[string]string, 1)
	network <- []map[string]string{{"review_id": "one", "Name": "Alice", "Description": "Network review text", "source": "google_maps_network"}, {"review_id": "network-only", "Name": "Carol", "source": "google_maps_network"}}
	if err := collectLocalReviews(context.Background(), page, s, map[string]int{}, network); err != nil {
		t.Fatal(err)
	}
	if len(s.reviews.Results) != 3 {
		t.Fatalf("expected three distinct reviews, got %d", len(s.reviews.Results))
	}
	if s.reviews.Results[0]["Description"] != "Network review text" || s.reviews.Results[0]["source"] != "google_maps_network" {
		t.Fatalf("network review was not merged: %+v", s.reviews.Results[0])
	}
}

func TestReviewNetworkCaptureLive(t *testing.T) {
	path := os.Getenv("MAPSCOUT_LOCAL_REVIEW_TEST_URL_FILE")
	if path == "" {
		t.Skip("live network capture disabled")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &ScrapeService{}
	if err := s.StartReviewScrape(strings.TrimSpace(string(raw))); err != nil {
		t.Fatal(err)
	}
	defer s.StopReviewScrape()
	minimum := 20
	if value, err := strconv.Atoi(os.Getenv("MAPSCOUT_REVIEW_TEST_MIN")); err == nil && value > 0 {
		minimum = value
	}
	waitForCompletion := os.Getenv("MAPSCOUT_REVIEW_TEST_COMPLETE") == "1"
	deadline := time.Now().Add(4 * time.Minute)
	if waitForCompletion || minimum > 1000 {
		deadline = time.Now().Add(15 * time.Minute)
	}
	lastProgress := 0
	for time.Now().Before(deadline) {
		status := s.ReviewStatus()
		count, withText, withBusiness := 0, 0, 0
		for _, row := range status.Results {
			if row["source"] == "google_maps_network" {
				count++
				if row["Description"] != "" {
					withText++
				}
				if row["business_name"] != "" {
					withBusiness++
				}
			}
		}
		if (waitForCompletion || minimum > 1000) && len(status.Results) >= lastProgress+100 {
			lastProgress = len(status.Results)
			t.Logf("headless collection: %d reviews", lastProgress)
		}
		if len(status.Results) >= minimum && count > 0 && withText > 0 && withBusiness > 0 && (!waitForCompletion || status.Phase == "complete") {
			if path := os.Getenv("MAPSCOUT_REVIEW_TEST_OUTPUT"); path != "" {
				data, err := json.Marshal(status.Results)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("captured %d total reviews, including %d network-sourced, %d with text and %d with business name", len(status.Results), count, withText, withBusiness)
			return
		}
		if status.WaitingForLogin {
			t.Fatal("review browser requires sign-in")
		}
		if !status.Running {
			t.Fatalf("collection stopped before network capture: %s (total reviews: %d, network-sourced: %d)", status.Message, len(status.Results), count)
		}
		time.Sleep(time.Second)
	}
	t.Fatal("timed out waiting for network reviews")
}

func TestReviewHeadlessSignInLive(t *testing.T) {
	if os.Getenv("MAPSCOUT_REVIEW_TEST_SIGNIN") != "1" {
		t.Skip("live sign-in check disabled")
	}
	path := os.Getenv("MAPSCOUT_LOCAL_REVIEW_TEST_URL_FILE")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &ScrapeService{}
	if err := s.StartReviewScrape(strings.TrimSpace(string(raw))); err != nil {
		t.Fatal(err)
	}
	defer s.StopReviewScrape()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		status := s.ReviewStatus()
		if status.WaitingForLogin {
			t.Log("visible sign-in requested")
			return
		}
		if !status.Running {
			if len(status.Results) > 0 {
				t.Skipf("Google allowed a signed-out scrape (%d reviews); the sign-in transition was not exercised", len(status.Results))
			}
			t.Fatalf("scrape ended before sign-in: %s", status.Message)
		}
		time.Sleep(time.Second)
	}
	t.Fatal("timed out waiting for sign-in")
}

func TestReviewImagesBlockedLive(t *testing.T) {
	path := os.Getenv("MAPSCOUT_REVIEW_BLOCK_TEST_URL_FILE")
	if path == "" {
		t.Skip("live image blocking check disabled")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	chrome, ok := launcher.LookPath()
	if !ok {
		t.Fatal("Chrome not found")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	browser, page, err := openReviewBrowser(ctx, chrome, filepath.Join(config, "mapscout", "upstream-review-browser"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Context(context.Background()).Close()
	if err = (proto.NetworkEnable{}).Call(page); err != nil {
		t.Fatal(err)
	}
	if err = (proto.NetworkSetBlockedURLs{Urls: reviewImageBlockPatterns}).Call(page); err != nil {
		t.Fatal(err)
	}
	var blocked atomic.Int64
	wait := page.Context(ctx).EachEvent(func(ev *proto.NetworkLoadingFailed) {
		if ev.BlockedReason != "" {
			blocked.Add(1)
		}
	})
	go wait()
	s := &ScrapeService{}
	seen := map[string]int{}
	if err := s.collectReviewPlace(ctx, page, strings.TrimSpace(string(raw)), seen); err != nil {
		t.Fatal(err)
	}
	withImages := 0
	for _, row := range s.reviews.Results {
		var images []string
		_ = json.Unmarshal([]byte(row["Images"]), &images)
		if len(images) > 0 {
			withImages++
		}
	}
	t.Logf("captured %d reviews, %d with image URLs, blocked %d image requests", len(seen), withImages, blocked.Load())
	if len(seen) < 100 || withImages == 0 || blocked.Load() == 0 {
		t.Fatal("image blocking did not preserve review or image capture")
	}
	if output := os.Getenv("MAPSCOUT_REVIEW_TEST_OUTPUT"); output != "" {
		data, err := json.Marshal(s.reviews.Results)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(output, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
