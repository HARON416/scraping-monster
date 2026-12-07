//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type testRoundTrip func(*http.Request) (*http.Response, error)

func (f testRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestEmailDiscoveryCrawlsContactsAndLinkedSocials(t *testing.T) {
	pages := map[string]string{
		"https://shop.test/":         `<html><body><header>hello@shop.test <a href="/contact">Contact</a><a href="https://instagram.com/shop">Instagram</a></header><script>junk@script.test</script></body></html>`,
		"https://shop.test/contact":  `<html><body><a href="mailto:sales%40shop.test">Email us</a></body></html>`,
		"https://instagram.com/shop": `<html><body>social@shop.test</body></html>`,
	}
	client := &http.Client{Transport: testRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/robots.txt" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("User-agent: *\nAllow: /\n")), Request: r}, nil
		}
		body, ok := pages[r.URL.String()]
		if !ok {
			t.Errorf("unexpected request %s", r.URL)
			return &http.Response{StatusCode: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	got, err := crawlBusinessEmailsWithClient(context.Background(), "https://shop.test/", client)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, v := range got {
		found[v.Email] = v.Source
	}
	for email, source := range map[string]string{"hello@shop.test": "https://shop.test/", "sales@shop.test": "https://shop.test/contact", "social@shop.test": "https://instagram.com/shop"} {
		if found[email] != source {
			t.Errorf("%s source = %q, want %q", email, found[email], source)
		}
	}
	if _, ok := found["junk@script.test"]; ok {
		t.Fatal("included script content")
	}
}
func TestEmailDiscoveryMergeAndPersistence(t *testing.T) {
	row := business{Name: "Shop", Fields: map[string]string{"place_id": "p1", "emails": `["old@shop.test"]`}}
	found := []emailCandidate{{"old@shop.test", "https://shop.test/"}, {"new@shop.test", "https://shop.test/contact"}}
	if count := mergeEmailFields(&row, found); count != 1 {
		t.Fatalf("added %d, want 1", count)
	}
	var emails []string
	if err := json.Unmarshal([]byte(row.Fields["emails"]), &emails); err != nil || len(emails) != 2 {
		t.Fatalf("emails %v, %v", emails, err)
	}
	dir := t.TempDir()
	if err := writeEmailSaved(dir, emailSaved{resultKey(row): found}); err != nil {
		t.Fatal(err)
	}
	service := &ScrapeService{status: scrapeStatus{Results: []business{{Name: "Shop", Fields: map[string]string{"place_id": "p1", "emails": `["old@shop.test"]`}}}}}
	if err := service.applySavedEmails(dir); err != nil {
		t.Fatal(err)
	}
	got := service.Status().Results[0].Fields
	if !strings.Contains(got["emails"], "new@shop.test") {
		t.Fatalf("restored fields: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "email-discovery.json")); err != nil {
		t.Fatal(err)
	}
}
func TestEmailDiscoveryRejectsPrivateAddresses(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "10.1.2.3", "169.254.169.254", "100.64.0.1", "::1", "fc00::1"} {
		if publicIP(net.ParseIP(s)) {
			t.Errorf("accepted %s", s)
		}
	}
	if !publicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("rejected public address")
	}
}

func TestDiscoveryIncludesBusinessesWithExistingEmails(t *testing.T) {
	row := business{Name: "Shop", Fields: map[string]string{"place_id": "p1", "website": "https://shop.test", "emails": `["existing@shop.test"]`}}
	other := business{Name: "No website", Fields: map[string]string{"place_id": "p2", "emails": `["other@shop.test"]`}}
	service := &ScrapeService{status: scrapeStatus{Results: []business{row, other}, EmailDiscovery: emailProgress{Running: true, Total: 2, Message: "Finding emails…"}}}
	calls := 0
	crawl := func(ctx context.Context, site string) ([]emailCandidate, error) {
		calls++
		return []emailCandidate{{"new@shop.test", site + "/contact"}}, nil
	}
	records := []emailRecord{{0, row.Fields["website"], resultKey(row)}, {1, "", resultKey(other)}}
	dir := t.TempDir()
	service.runEmailDiscovery(context.Background(), dir, emailSaved{}, records, crawl)
	got := service.Status()
	if calls != 1 || got.EmailDiscovery.Done != 2 || got.EmailDiscovery.Found != 1 || got.EmailDiscovery.NoWebsite != 1 {
		t.Fatalf("calls %d; progress %+v", calls, got.EmailDiscovery)
	}
	if !strings.Contains(got.Results[0].Fields["emails"], "existing@shop.test") || !strings.Contains(got.Results[0].Fields["emails"], "new@shop.test") {
		t.Fatalf("emails: %s", got.Results[0].Fields["emails"])
	}
}

func TestEmailDiscoveryFollowsAllNestedSiteLinks(t *testing.T) {
	visited := map[string]bool{}
	client := &http.Client{Transport: testRoundTrip(func(r *http.Request) (*http.Response, error) {
		content := "User-agent: *\nAllow: /\n"
		contentType := "text/plain"
		if r.URL.Path != "/robots.txt" {
			visited[r.URL.Path] = true
			contentType = "text/html"
			if r.URL.Path == "/" {
				content = `<header><a href="/page1">one</a></header>`
			} else {
				var n int
				if _, err := fmt.Sscanf(r.URL.Path, "/page%d", &n); err != nil {
					t.Errorf("unexpected path %s", r.URL.Path)
				}
				if n < 8 {
					content = fmt.Sprintf(`<footer><a href="/page%d">next</a><a href="/">home</a></footer>`, n+1)
				} else {
					content = `deep@shop.test`
				}
			}
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{contentType}}, Body: io.NopCloser(strings.NewReader(content)), Request: r}, nil
	})}
	found, err := crawlBusinessEmailsWithClient(context.Background(), "https://shop.test/", client)
	if err != nil {
		t.Fatal(err)
	}
	if len(visited) != 9 || len(found) != 1 || found[0].Email != "deep@shop.test" {
		t.Fatalf("visited %v, emails %v", visited, found)
	}
}

func TestStoppedDiscoverySavesPartialResults(t *testing.T) {
	row := business{Name: "Shop", Fields: map[string]string{"place_id": "p1", "website": "https://shop.test"}}
	ctx, cancel := context.WithCancel(context.Background())
	service := &ScrapeService{status: scrapeStatus{Results: []business{row}, EmailDiscovery: emailProgress{Running: true, Total: 1, Message: "Finding emails…"}}}
	crawl := func(context.Context, string) ([]emailCandidate, error) {
		cancel()
		return []emailCandidate{{"found@shop.test", "https://shop.test/contact"}}, context.Canceled
	}
	dir := t.TempDir()
	service.runEmailDiscovery(ctx, dir, emailSaved{}, []emailRecord{{0, row.Fields["website"], resultKey(row)}}, crawl)
	saved, err := readEmailSaved(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved[resultKey(row)]) != 1 {
		t.Fatalf("partial results not saved: %v", saved)
	}
	if !strings.Contains(service.Status().Results[0].Fields["emails"], "found@shop.test") {
		t.Fatal("partial result not visible")
	}
}

func TestEmailDiscoveryDetectsBlockAndSkipsRemainingSitePages(t *testing.T) {
	for _, code := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusOK} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			client := &http.Client{Transport: testRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/robots.txt" {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("User-agent: *\nAllow: /\n")), Request: r}, nil
				}
				body := `<body><header>first@shop.test <a href="/block">block</a><a href="/later">later</a></header></body>`
				status := http.StatusOK
				if r.URL.Path == "/later" {
					body = `<body>no contact here</body>`
				}
				if r.URL.Path == "/block" {
					status = code
					body = `<body>Cloudflare: Sorry, you have been blocked. support@cloudflare.test</body>`
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
			})}
			found, err := crawlBusinessEmailsWithClient(context.Background(), "https://shop.test/", client)
			if !errors.Is(err, errSiteBlocked) {
				t.Fatalf("error %v, want blocked", err)
			}
			if len(found) != 1 || found[0].Email != "first@shop.test" {
				t.Fatalf("unexpected emails: %v", found)
			}
		})
	}
}

func TestDiscoveryContinuesAfterBlockedBusiness(t *testing.T) {
	first := business{Name: "Blocked", Fields: map[string]string{"place_id": "one", "website": "https://one.test"}}
	second := business{Name: "Next", Fields: map[string]string{"place_id": "two", "website": "https://two.test"}}
	service := &ScrapeService{status: scrapeStatus{Results: []business{first, second}, EmailDiscovery: emailProgress{Running: true, Total: 2, Message: "Finding emails…"}}}
	crawl := func(_ context.Context, site string) ([]emailCandidate, error) {
		if strings.Contains(site, "one.test") {
			return []emailCandidate{{"first@one.test", site}}, errSiteBlocked
		}
		return []emailCandidate{{"next@two.test", site}}, nil
	}
	records := []emailRecord{{0, first.Fields["website"], resultKey(first)}, {1, second.Fields["website"], resultKey(second)}}
	service.runEmailDiscovery(context.Background(), t.TempDir(), emailSaved{}, records, crawl)
	got := service.Status()
	if got.EmailDiscovery.Blocked != 1 || got.EmailDiscovery.Done != 2 || got.EmailDiscovery.Found != 2 {
		t.Fatalf("progress %+v", got.EmailDiscovery)
	}
	if !strings.Contains(got.Results[0].Fields["emails"], "first@one.test") || !strings.Contains(got.Results[1].Fields["emails"], "next@two.test") {
		t.Fatalf("results %+v", got.Results)
	}
}

func TestEmailDiscoveryShowsCrawlingAndClearsUnfinishedStatuses(t *testing.T) {
	rows := make([]business, 5)
	records := make([]emailRecord, 5)
	for i := range rows {
		rows[i] = business{Name: fmt.Sprint(i), Fields: map[string]string{"place_id": fmt.Sprint(i), "website": fmt.Sprintf("https://site%d.test", i), "email_search_status": "Queued"}}
		records[i] = emailRecord{i, rows[i].Fields["website"], resultKey(rows[i])}
	}
	service := &ScrapeService{status: scrapeStatus{Results: rows, EmailDiscovery: emailProgress{Running: true, Total: 5, Message: "Finding emails…"}}}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{}, 4)
	done := make(chan struct{})
	dir := t.TempDir()
	crawl := func(ctx context.Context, _ string) ([]emailCandidate, error) {
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	go func() { service.runEmailDiscovery(ctx, dir, emailSaved{}, records, crawl); close(done) }()
	for i := 0; i < 4; i++ {
		<-started
	}
	current := service.Status()
	running, queued := 0, 0
	for _, row := range current.Results {
		switch row.Fields["email_search_status"] {
		case "Crawling":
			running++
		case "Queued":
			queued++
		}
	}
	if running != 4 || queued != 1 {
		t.Fatalf("during crawl: running %d queued %d", running, queued)
	}
	cancel()
	<-done
	current = service.Status()
	stopped, notChecked := 0, 0
	for _, row := range current.Results {
		switch row.Fields["email_search_status"] {
		case "Stopped":
			stopped++
		case "Not checked":
			notChecked++
		}
	}
	if stopped != 4 || notChecked != 1 {
		t.Fatalf("after stop: stopped %d not checked %d", stopped, notChecked)
	}
}

func TestEmailDiscoveryConcurrentHeaderFooterLinksAndSocialDepth(t *testing.T) {
	var mu sync.Mutex
	visited := map[string]bool{}
	ready := make(chan string, 2)
	release := make(chan struct{})
	client := &http.Client{Transport: testRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/robots.txt" {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("User-agent: *\nAllow: /\n")), Request: r}, nil
		}
		mu.Lock()
		visited[r.URL.String()] = true
		mu.Unlock()
		body := ""
		switch r.URL.String() {
		case "https://shop.test/":
			body = `<body><header><a href="/one">one</a><a href="/two">two</a><a href="https://instagram.com/shop">social</a><a href="https://partner.test/contact">partner</a></header><a href="/ignored">ignore</a>unrelated@shop.test</body>`
		case "https://shop.test/one", "https://shop.test/two":
			ready <- r.URL.String()
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
			body = `<body>contact@shop.test</body>`
		case "https://instagram.com/shop":
			body = `<body>social@shop.test<header><a href="https://instagram.com/deeper">deeper</a></header></body>`
		case "https://partner.test/contact":
			body = `<body>contact@partner.test<footer><a href="https://partner.test/deeper">deeper</a></footer></body>`
		default:
			return nil, fmt.Errorf("unexpected visit %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type crawlOutcome struct {
		found []emailCandidate
		err   error
	}
	done := make(chan crawlOutcome, 1)
	go func() {
		found, err := crawlBusinessEmailsWithClient(ctx, "https://shop.test/", client)
		done <- crawlOutcome{found, err}
	}()
	for i := 0; i < 2; i++ {
		select {
		case <-ready:
		case <-ctx.Done():
			close(release)
			t.Fatal("website requests did not run concurrently")
		}
	}
	close(release)
	outcome := <-done
	if outcome.err != nil {
		t.Fatal(outcome.err)
	}
	for _, item := range outcome.found {
		if item.Email == "unrelated@shop.test" {
			t.Fatal("included homepage content outside the header and footer")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if visited["https://shop.test/ignored"] || visited["https://instagram.com/deeper"] || visited["https://partner.test/deeper"] || !visited["https://partner.test/contact"] || !visited["https://instagram.com/shop"] {
		t.Fatalf("unexpected visited pages: %v", visited)
	}
}

func TestEmailSourcesDeduplicateAndPreferBusinessSite(t *testing.T) {
	row := business{Fields: map[string]string{"website": "https://shop.test", "emails": `["HELLO@shop.test","hello@shop.test"]`}}
	found := []emailCandidate{{"Hello@shop.test", "https://partner.test/contact"}, {"hello@shop.test", "https://shop.test/about"}, {"hello@shop.test", "https://shop.test/"}, {"other@shop.test", "https://shop.test/contact"}}
	if added := mergeEmailFields(&row, found); added != 1 {
		t.Fatalf("added %d, want 1", added)
	}
	var emails []string
	if err := json.Unmarshal([]byte(row.Fields["emails"]), &emails); err != nil || len(emails) != 2 {
		t.Fatalf("emails %v, error %v", emails, err)
	}
	sources := uniqueEmailSources(found, row.Fields["website"])
	if len(sources) != 2 {
		t.Fatalf("sources %v", sources)
	}
	if _, ok := row.Fields["email_sources"]; ok {
		t.Fatal("email sources should not be exposed as a field")
	}
	if sources[0].Email != "hello@shop.test" || sources[0].Source != "https://shop.test/" {
		t.Fatalf("incorrect preferred source: %+v", sources[0])
	}
}
