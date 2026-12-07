//go:build desktop

package main

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestReviewURLs(t *testing.T) {
	for _, bad := range []string{"https://google.com.evil.test/maps/a", "https://google.com/search", "https://google.com/maps\n#!#evil", "file:///maps", "https://user@google.com/maps"} {
		if _, err := validateReviewURLs(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	got, err := validateReviewURLs("https://www.google.com/maps/place/A\nmaps.app.goo.gl/abc\nhttps://www.google.com/maps/place/A")
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestResolvedReviewURL(t *testing.T) {
	place := "https://www.google.com/maps/place/Richmond+Station/data=!4m7?entry=tts&skid=123"
	if got, err := resolvedReviewURL(place); err != nil || got != place {
		t.Fatalf("resolved URL = %q, %v", got, err)
	}
	for _, raw := range []string{"https://maps.app.goo.gl/abc", "https://example.com/maps/place/A", "https://www.google.com/search?q=maps"} {
		if _, err := resolvedReviewURL(raw); err == nil {
			t.Errorf("accepted redirect to %q", raw)
		}
	}
}

func TestContinueReviewScrapeOnlySignalsWaitingRun(t *testing.T) {
	s := &ScrapeService{reviewContinue: make(chan struct{}, 1)}
	s.ContinueReviewScrape()
	select {
	case <-s.reviewContinue:
		t.Fatal("continued without waiting for login")
	default:
	}
	s.reviews.WaitingForLogin = true
	s.ContinueReviewScrape()
	select {
	case <-s.reviewContinue:
	default:
		t.Fatal("did not signal continuation")
	}
}

func TestReviewChangesReturnsOnlyUpdatedRowsAndResetsForNewRun(t *testing.T) {
	s := &ScrapeService{}
	s.reviews = reviewStatus{generation: 1, Running: true, Results: []map[string]string{{"review_id": "one", "Description": "short"}, {"review_id": "two"}}}
	s.markReviewRowChanged(0)
	s.markReviewRowChanged(1)
	initial := s.ReviewChanges(0, 0)
	if !initial.Reset || len(initial.Changes) != 2 || initial.Generation != 1 {
		t.Fatalf("unexpected initial delta: %+v", initial)
	}
	initial.Changes[0].Row["Description"] = "external mutation"
	if s.reviews.Results[0]["Description"] != "short" {
		t.Fatal("delta exposed the stored row")
	}
	if got := s.ReviewChanges(initial.Generation, initial.Revision); got.Reset || len(got.Changes) != 0 {
		t.Fatalf("unchanged rows resent: %+v", got)
	}
	s.reviews.Results[0]["Description"] = "longer"
	s.markReviewRowChanged(0)
	updated := s.ReviewChanges(initial.Generation, initial.Revision)
	if updated.Reset || len(updated.Changes) != 1 || updated.Changes[0].Index != 0 || updated.Changes[0].Row["Description"] != "longer" {
		t.Fatalf("unexpected update: %+v", updated)
	}
	s.reviews = reviewStatus{generation: 2, Results: []map[string]string{{"review_id": "new"}}}
	s.markReviewRowChanged(0)
	reset := s.ReviewChanges(updated.Generation, updated.Revision)
	if !reset.Reset || len(reset.Changes) != 1 || reset.Changes[0].Row["review_id"] != "new" {
		t.Fatalf("new run did not reset: %+v", reset)
	}
}

func TestReviewChangesConcurrentUpdates(t *testing.T) {
	s := &ScrapeService{}
	s.reviews = reviewStatus{generation: 1, Results: []map[string]string{{"review_id": "one"}}}
	s.markReviewRowChanged(0)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			s.mu.Lock()
			s.reviews.Results[0]["Description"] = strconv.Itoa(i)
			s.markReviewRowChanged(0)
			s.mu.Unlock()
		}
	}()
	var revision uint64
	for i := 0; i < 1000; i++ {
		changes := s.ReviewChanges(1, revision)
		revision = changes.Revision
		for _, change := range changes.Changes {
			if change.Row["review_id"] != "one" {
				t.Error("received inconsistent review")
			}
		}
	}
	wg.Wait()
}

type fakeLocalReviewPage struct {
	calls     int
	scrolls   int
	signedOut bool
}

func (p *fakeLocalReviewPage) snapshot(context.Context) (localReviewSnapshot, error) {
	p.calls++
	if p.signedOut {
		return localReviewSnapshot{SignedOut: true}, nil
	}
	cards := []map[string]string{{"review_id": "one", "Name": "Alice", "Description": "Short"}}
	if p.calls >= 3 {
		cards[0]["Description"] = "A longer review"
		cards = append(cards, map[string]string{"review_id": "two", "Name": "Bob"})
	}
	return localReviewSnapshot{Open: true, Cards: cards}, nil
}
func (p *fakeLocalReviewPage) scroll(context.Context) (bool, error)            { p.scrolls++; return true, nil }
func (p *fakeLocalReviewPage) wait(ctx context.Context, _ time.Duration) error { return ctx.Err() }
func TestLocalReviewsStreamAndDeduplicate(t *testing.T) {
	s := &ScrapeService{}
	page := &fakeLocalReviewPage{}
	if err := collectLocalReviews(context.Background(), page, s, map[string]int{}, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.reviews.Results) != 2 || s.reviews.Results[0]["Description"] != "A longer review" || page.scrolls < 3 {
		t.Fatalf("unexpected results: %+v", s.reviews.Results)
	}
}

type slowReviewPage struct {
	checks int
	waits  []time.Duration
}

func (p *slowReviewPage) snapshot(context.Context) (localReviewSnapshot, error) {
	p.checks++
	cards := []map[string]string{{"review_id": "one", "Name": "Alice"}}
	if p.checks >= 13 {
		cards = append(cards, map[string]string{"review_id": "two", "Name": "Bob"})
	}
	return localReviewSnapshot{Open: true, Cards: cards}, nil
}
func (p *slowReviewPage) scroll(context.Context) (bool, error) { return true, nil }
func (p *slowReviewPage) wait(_ context.Context, d time.Duration) error {
	p.waits = append(p.waits, d)
	return nil
}

func TestLocalReviewsWaitsForSlowPagesAndResetsRetries(t *testing.T) {
	p := &slowReviewPage{}
	s := &ScrapeService{}
	if err := collectLocalReviews(context.Background(), p, s, map[string]int{}, nil); err != nil {
		t.Fatal(err)
	}
	if len(s.reviews.Results) != 2 || p.checks != 28 {
		t.Fatalf("reviews=%d checks=%d", len(s.reviews.Results), p.checks)
	}
	if s.reviews.Limited != 1 {
		t.Fatal("an idle timeout must be reported as unconfirmed")
	}
	if p.waits[1] != 3*time.Second || p.waits[6] != 8*time.Second || p.waits[12] != 2*time.Second {
		t.Fatalf("unexpected backoff or reset: %v", p.waits)
	}
}

func TestLocalReviewsCompletesAfterTerminalResponseAndSettling(t *testing.T) {
	p := &fakeLocalReviewPage{}
	s := &ScrapeService{}
	progress := &reviewNetworkProgress{}
	seq := progress.start()
	progress.finish(seq, true, true)
	if err := collectLocalReviews(context.Background(), p, s, map[string]int{}, nil, progress); err != nil {
		t.Fatal(err)
	}
	if len(s.reviews.Results) != 2 || s.reviews.Limited != 0 || p.calls != 6 {
		t.Fatalf("reviews=%d limited=%d calls=%d", len(s.reviews.Results), s.reviews.Limited, p.calls)
	}
}

type delayedTerminalPage struct {
	checks   int
	progress *reviewNetworkProgress
}

func (p *delayedTerminalPage) snapshot(context.Context) (localReviewSnapshot, error) {
	p.checks++
	if p.checks == 25 {
		seq := p.progress.start()
		p.progress.finish(seq, true, true)
	}
	return localReviewSnapshot{Open: true, Cards: []map[string]string{{"review_id": "one", "Name": "Alice"}}}, nil
}
func (p *delayedTerminalPage) scroll(context.Context) (bool, error)      { return true, nil }
func (p *delayedTerminalPage) wait(context.Context, time.Duration) error { return nil }

func TestLocalReviewsKeepsRetryingWhileContinuationExists(t *testing.T) {
	progress := &reviewNetworkProgress{}
	seq := progress.start()
	progress.finish(seq, true, false)
	p := &delayedTerminalPage{progress: progress}
	s := &ScrapeService{}
	if err := collectLocalReviews(context.Background(), p, s, map[string]int{}, nil, progress); err != nil {
		t.Fatal(err)
	}
	if p.checks != 27 || s.reviews.Limited != 0 {
		t.Fatalf("checks=%d limited=%d", p.checks, s.reviews.Limited)
	}
}

func TestMergeReviewImages(t *testing.T) {
	got := mergeReviewImages(`["https://example.com/one"]`, `["https://example.com/one","https://example.com/two"]`)
	if got != `["https://example.com/one","https://example.com/two"]` {
		t.Fatalf("unexpected merged images: %s", got)
	}
	if got := mergeReviewImages(`[]`, `["https://example.com/one"]`); got != `["https://example.com/one"]` {
		t.Fatalf("later images were not added: %s", got)
	}
}
func TestLocalReviewsRequestsLoginAndStopsOnCancellation(t *testing.T) {
	s := &ScrapeService{}
	page := &fakeLocalReviewPage{signedOut: true}
	if err := collectLocalReviews(context.Background(), page, s, map[string]int{}, nil); !errors.Is(err, errLoginRequired) {
		t.Fatalf("got %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := collectLocalReviews(ctx, page, s, map[string]int{}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestLocalReviewsLive(t *testing.T) {
	path := os.Getenv("MAPSCOUT_LOCAL_REVIEW_TEST_URL_FILE")
	if path == "" {
		t.Skip("live review test disabled")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := &ScrapeService{}
	if err = s.StartReviewScrape(strings.TrimSpace(string(raw))); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		status := s.ReviewStatus()
		if len(status.Results) >= 10 {
			s.StopReviewScrape()
			for s.ReviewStatus().Running && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			t.Logf("collected %d reviews", len(status.Results))
			return
		}
		if status.WaitingForLogin {
			s.StopReviewScrape()
			t.Fatal("saved review profile needs sign-in")
		}
		if !status.Running {
			t.Fatalf("collection ended: %s", status.Message)
		}
		time.Sleep(500 * time.Millisecond)
	}
	s.StopReviewScrape()
	t.Fatal("timed out waiting for reviews")
}
