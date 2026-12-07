//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gocolly/colly/v2"
	"golang.org/x/net/publicsuffix"
)

type emailProgress struct {
	Running   bool   `json:"running"`
	Total     int    `json:"total"`
	Done      int    `json:"done"`
	Found     int    `json:"found"`
	NoWebsite int    `json:"noWebsite"`
	Blocked   int    `json:"blocked"`
	NoNew     int    `json:"noNew"`
	Failed    int    `json:"failed"`
	Message   string `json:"message"`
}
type emailCandidate struct {
	Email  string `json:"email"`
	Source string `json:"source"`
}
type emailRecord struct {
	Index   int
	Website string
	Key     string
}
type emailSaved map[string][]emailCandidate

func resultKey(b business) string {
	for _, k := range []string{"place_id", "cid", "link"} {
		if v := strings.TrimSpace(b.Fields[k]); v != "" {
			return k + ":" + v
		}
	}
	return "name:" + strings.ToLower(strings.TrimSpace(b.Name)+"|"+strings.TrimSpace(b.Address))
}

// uniqueEmailSources keeps one useful source for each address, preferring the
// business's own site and then its shortest URL for stable results.
func uniqueEmailSources(items []emailCandidate, website string) []emailCandidate {
	if !strings.Contains(website, "://") {
		website = "https://" + website
	}
	site, _ := url.Parse(website)
	domain := ""
	if site != nil && site.Hostname() != "" {
		domain = siteDomain(site.Hostname())
	}
	rank := func(source string) int {
		u, err := url.Parse(source)
		if err == nil && domain != "" && siteDomain(u.Hostname()) == domain {
			return 0
		}
		return 1
	}
	indices := make(map[string]int)
	out := make([]emailCandidate, 0, len(items))
	for _, item := range items {
		item.Email = strings.ToLower(strings.TrimSpace(item.Email))
		if item.Email == "" {
			continue
		}
		if index, ok := indices[item.Email]; ok {
			current := out[index]
			if rank(item.Source) < rank(current.Source) || (rank(item.Source) == rank(current.Source) && (len(item.Source) < len(current.Source) || (len(item.Source) == len(current.Source) && item.Source < current.Source))) {
				out[index] = item
			}
		} else {
			indices[item.Email] = len(out)
			out = append(out, item)
		}
	}
	return out
}
func mergeEmailFields(row *business, found []emailCandidate) int {
	if row.Fields == nil {
		row.Fields = make(map[string]string)
	}
	var raw []string
	if json.Unmarshal([]byte(row.Fields["emails"]), &raw) != nil {
		if v := strings.TrimSpace(row.Fields["emails"]); v != "" {
			raw = []string{v}
		}
	}
	seen := map[string]bool{}
	existing := make([]string, 0, len(raw))
	for _, value := range raw {
		key := strings.ToLower(strings.TrimSpace(value))
		if key != "" && !seen[key] {
			seen[key] = true
			existing = append(existing, strings.TrimSpace(value))
		}
	}
	added := 0
	for _, item := range found {
		key := strings.ToLower(strings.TrimSpace(item.Email))
		if key != "" && !seen[key] {
			existing = append(existing, strings.TrimSpace(item.Email))
			seen[key] = true
			added++
		}
	}
	if len(existing) > 0 {
		b, _ := json.Marshal(existing)
		row.Fields["emails"] = string(b)
	}
	return added
}
func readEmailSaved(dir string) (emailSaved, error) {
	m := emailSaved{}
	b, err := os.ReadFile(filepath.Join(dir, "email-discovery.json"))
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = emailSaved{}
	}
	return m, nil
}
func writeEmailSaved(dir string, data emailSaved) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".email-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "email-discovery.json"))
}
func (s *ScrapeService) applySavedEmails(dir string) error {
	saved, err := readEmailSaved(dir)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.status.Results {
		row := &s.status.Results[i]
		if found, ok := saved[resultKey(*row)]; ok {
			mergeEmailFields(row, found)
		}
	}
	return nil
}

var emailPattern = regexp.MustCompile(`(?i)[a-z0-9.!#$%&'*+/=?^_\x60{|}~-]+@[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+`)

func extractPageEmails(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range emailPattern.FindAllString(text, -1) {
		v := strings.ToLower(strings.Trim(raw, ".\"'<>"))
		a, err := mail.ParseAddress(v)
		if err != nil || a.Address != v || strings.HasSuffix(v, ".png") || strings.HasSuffix(v, ".jpg") || strings.HasSuffix(v, ".webp") || strings.HasSuffix(v, ".svg") || strings.HasSuffix(v, ".js") || strings.Contains(v, "example.com") {
			continue
		}
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
func siteDomain(host string) string {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	d, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return host
	}
	return d
}
func publicIP(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range []string{"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "2001:db8::/32"} {
		if netip.MustParsePrefix(p).Contains(a) {
			return false
		}
	}
	return true
}
func safeEmailClient() *http.Client {
	d := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if !publicIP(ip) {
				return nil, fmt.Errorf("blocked non-public address")
			}
		}
		for _, ip := range ips {
			conn, e := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if e == nil {
				return conn, nil
			}
			err = e
		}
		if err == nil {
			err = fmt.Errorf("no public address")
		}
		return nil, err
	}, TLSHandshakeTimeout: 8 * time.Second, ResponseHeaderTimeout: 10 * time.Second}
	return &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if len(via) > 0 && (siteDomain(req.URL.Hostname()) != siteDomain(via[0].URL.Hostname()) || (via[0].URL.Scheme == "https" && req.URL.Scheme != "https")) {
			return fmt.Errorf("redirect leaves site")
		}
		return nil
	}}
}

var errSiteBlocked = errors.New("website blocked automated access")

func isChallengeResponse(r *colly.Response) bool {
	if r == nil {
		return false
	}
	if r.StatusCode == http.StatusUnauthorized || r.StatusCode == http.StatusForbidden || r.StatusCode == http.StatusTooManyRequests {
		return true
	}
	if r.Headers != nil && strings.EqualFold(r.Headers.Get("cf-mitigated"), "challenge") {
		return true
	}
	body := strings.ToLower(string(r.Body))
	return (strings.Contains(body, "cloudflare") && (strings.Contains(body, "sorry, you have been blocked") || strings.Contains(body, "checking your browser") || strings.Contains(body, "just a moment...") || strings.Contains(body, "cf-chl-")))
}

func socialHost(host string) bool {
	switch siteDomain(host) {
	case "facebook.com", "instagram.com", "linkedin.com", "x.com", "twitter.com":
		return true
	}
	return false
}
func crawlBusinessEmails(ctx context.Context, website string) ([]emailCandidate, error) {
	return crawlBusinessEmailsWithClient(ctx, website, safeEmailClient())
}
func crawlBusinessEmailsWithClient(ctx context.Context, website string, client *http.Client) ([]emailCandidate, error) {
	if !strings.Contains(website, "://") {
		website = "https://" + website
	}
	u, err := url.Parse(website)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return nil, fmt.Errorf("invalid website")
	}
	u.Fragment = ""
	home := u.String()
	domain := siteDomain(u.Hostname())
	c := colly.NewCollector(colly.StdlibContext(ctx), colly.MaxBodySize(2<<20))
	c.SetClient(client)
	c.UserAgent = "MapscoutContactFinder/1.0"
	_ = c.Limit(&colly.LimitRule{DomainGlob: "*", Parallelism: 2, Delay: 250 * time.Millisecond})
	var mu sync.Mutex
	cond := sync.NewCond(&mu)
	queue := []string{home}
	queued := map[string]bool{home: true}
	blockedDomains := map[string]bool{}
	found := map[string]bool{}
	var results []emailCandidate
	active, successful := 0, 0
	var firstErr error
	markBlocked := func(r *colly.Response) {
		if r == nil || r.Request == nil || r.Request.URL == nil || !isChallengeResponse(r) {
			return
		}
		mu.Lock()
		blockedDomains[siteDomain(r.Request.URL.Hostname())] = true
		mu.Unlock()
	}
	isBlocked := func(host string) bool { mu.Lock(); defer mu.Unlock(); return blockedDomains[siteDomain(host)] }
	c.OnRequest(func(r *colly.Request) {
		if ctx.Err() != nil || isBlocked(r.URL.Hostname()) {
			r.Abort()
		}
	})
	c.OnError(func(r *colly.Response, _ error) { markBlocked(r) })
	c.OnResponse(func(r *colly.Response) {
		markBlocked(r)
		if !isBlocked(r.Request.URL.Hostname()) {
			mu.Lock()
			successful++
			mu.Unlock()
		}
	})
	collect := func(text, source string) {
		emails := extractPageEmails(text)
		mu.Lock()
		defer mu.Unlock()
		for _, email := range emails {
			key := email + "\x00" + source
			if !found[key] {
				found[key] = true
				results = append(results, emailCandidate{email, source})
			}
		}
	}
	textOf := func(e *colly.HTMLElement) string {
		doc := e.DOM.Clone()
		doc.Find("script, style, noscript").Remove()
		doc.Find("*").BeforeHtml(" ").AfterHtml(" ")
		return doc.Text()
	}
	// Search the home page's header/footer; pages reached from those links are
	// contact candidates, so their visible body may contain the contact address.
	c.OnHTML("body", func(e *colly.HTMLElement) {
		if !isBlocked(e.Request.URL.Hostname()) && (e.Request.URL.String() != home || socialHost(e.Request.URL.Hostname())) {
			collect(textOf(e), e.Request.URL.String())
		}
	})
	c.OnHTML("header, footer, [role=banner], [role=contentinfo]", func(e *colly.HTMLElement) {
		if !isBlocked(e.Request.URL.Hostname()) {
			collect(textOf(e), e.Request.URL.String())
		}
	})
	c.OnHTML("a[href^='mailto:']", func(e *colly.HTMLElement) {
		if isBlocked(e.Request.URL.Hostname()) {
			return
		}
		if e.Request.URL.String() == home && !socialHost(e.Request.URL.Hostname()) && e.DOM.ParentsFiltered("header, footer, [role=banner], [role=contentinfo]").Length() == 0 {
			return
		}
		address, err := url.QueryUnescape(strings.TrimPrefix(e.Attr("href"), "mailto:"))
		if err == nil {
			collect(address, e.Request.URL.String())
		}
	})
	c.OnHTML("header a[href], footer a[href], [role=banner] a[href], [role=contentinfo] a[href]", func(e *colly.HTMLElement) {
		if isBlocked(e.Request.URL.Hostname()) || socialHost(e.Request.URL.Hostname()) || siteDomain(e.Request.URL.Hostname()) != domain {
			return
		}
		target, err := e.Request.URL.Parse(e.Attr("href"))
		if err != nil || target.User != nil || (target.Scheme != "http" && target.Scheme != "https") {
			return
		}
		target.Fragment = ""
		candidate := target.String()
		mu.Lock()
		if !queued[candidate] && !blockedDomains[siteDomain(target.Hostname())] {
			queued[candidate] = true
			queue = append(queue, candidate)
			cond.Signal()
		}
		mu.Unlock()
	})
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			mu.Lock()
			cond.Broadcast()
			mu.Unlock()
		case <-done:
		}
	}()
	var workers sync.WaitGroup
	for i := 0; i < 2; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				mu.Lock()
				for len(queue) == 0 && active > 0 && ctx.Err() == nil {
					cond.Wait()
				}
				if ctx.Err() != nil || (len(queue) == 0 && active == 0) {
					mu.Unlock()
					return
				}
				target := queue[0]
				queue = queue[1:]
				host, _ := url.Parse(target)
				if host == nil || blockedDomains[siteDomain(host.Hostname())] {
					cond.Broadcast()
					mu.Unlock()
					continue
				}
				active++
				mu.Unlock()
				visitErr := c.Visit(target)
				mu.Lock()
				active--
				if visitErr != nil && target == home {
					firstErr = visitErr
					if errors.Is(visitErr, colly.ErrRobotsTxtBlocked) {
						blockedDomains[domain] = true
					}
				}
				cond.Broadcast()
				mu.Unlock()
			}
		}()
	}
	workers.Wait()
	close(done)
	if ctx.Err() != nil {
		return results, ctx.Err()
	}
	if blockedDomains[domain] {
		return results, errSiteBlocked
	}
	if successful == 0 {
		if firstErr != nil {
			return results, firstErr
		}
		return results, fmt.Errorf("no pages could be read")
	}
	sort.Slice(results, func(i, j int) bool {
		if results[i].Email == results[j].Email {
			return results[i].Source < results[j].Source
		}
		return results[i].Email < results[j].Email
	})
	return results, nil
}

// StartEmailDiscovery captures the current filtered selection and searches every selected business.
func (s *ScrapeService) StartEmailDiscovery(indices []int) error {
	saved, err := loadSavedSearch()
	if err != nil || saved.Dir == "" {
		return fmt.Errorf("Could not access the saved search for email discovery.")
	}
	existing, err := readEmailSaved(saved.Dir)
	if err != nil {
		return fmt.Errorf("Could not read saved email discoveries: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("Wait for the current search to finish.")
	}
	seen := map[int]bool{}
	records := make([]emailRecord, 0, len(indices))
	for _, index := range indices {
		if index < 0 || index >= len(s.status.Results) {
			return fmt.Errorf("Results changed; try again.")
		}
		if seen[index] {
			continue
		}
		seen[index] = true
		row := s.status.Results[index]
		records = append(records, emailRecord{index, row.Fields["website"], resultKey(row)})
	}
	if len(records) == 0 {
		return fmt.Errorf("There are no results to search.")
	}
	for _, record := range records {
		row := &s.status.Results[record.Index]
		if row.Fields == nil {
			row.Fields = make(map[string]string)
		}
		row.Fields["email_search_status"] = "Queued"
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.emailCancel = cancel
	s.status.EmailDiscovery = emailProgress{Running: true, Total: len(records), Message: "Finding emails…"}
	go s.runEmailDiscovery(ctx, saved.Dir, existing, records, crawlBusinessEmails)
	return nil
}
func (s *ScrapeService) StopEmailDiscovery() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.emailCancel != nil {
		s.emailCancel()
	}
}
func (s *ScrapeService) runEmailDiscovery(ctx context.Context, dir string, saved emailSaved, records []emailRecord, crawl func(context.Context, string) ([]emailCandidate, error)) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.status.EmailDiscovery.Running = false
		s.emailCancel = nil
		for _, record := range records {
			fields := s.status.Results[record.Index].Fields
			switch fields["email_search_status"] {
			case "Crawling":
				fields["email_search_status"] = "Stopped"
			case "Queued":
				fields["email_search_status"] = "Not checked"
			}
		}
		if ctx.Err() != nil {
			s.status.EmailDiscovery.Message = "Email search stopped."
		} else if s.status.EmailDiscovery.Message == "Finding emails…" {
			s.status.EmailDiscovery.Message = "Email search complete."
		}
	}()
	type outcome struct {
		record    emailRecord
		found     []emailCandidate
		err       error
		noWebsite bool
	}
	jobs := make(chan emailRecord, len(records))
	results := make(chan outcome, 4)
	for _, record := range records {
		jobs <- record
	}
	close(jobs)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for record := range jobs {
				if runCtx.Err() != nil {
					return
				}
				if strings.TrimSpace(record.Website) == "" {
					results <- outcome{record: record, noWebsite: true}
					continue
				}
				s.mu.Lock()
				s.status.Results[record.Index].Fields["email_search_status"] = "Crawling"
				s.mu.Unlock()
				found, err := crawl(runCtx, record.Website)
				results <- outcome{record: record, found: found, err: err}
			}
		}()
	}
	go func() { workers.Wait(); close(results) }()
	storageFailed := false
	for result := range results {
		record := result.record
		if storageFailed {
			continue
		}
		if result.noWebsite {
			s.mu.Lock()
			s.status.EmailDiscovery.NoWebsite++
			s.status.Results[record.Index].Fields["email_search_status"] = "No website"
			s.status.EmailDiscovery.Done++
			s.mu.Unlock()
			continue
		}
		blocked := errors.Is(result.err, errSiteBlocked)
		if result.err != nil && !blocked && runCtx.Err() == nil {
			s.mu.Lock()
			s.status.EmailDiscovery.Failed++
			s.status.Results[record.Index].Fields["email_search_status"] = "Failed"
			s.status.EmailDiscovery.Done++
			s.mu.Unlock()
			continue
		}
		added := 0
		if len(result.found) > 0 {
			previous := saved[record.Key]
			combined := append(append([]emailCandidate{}, previous...), result.found...)
			saved[record.Key] = uniqueEmailSources(combined, record.Website)
			if err := writeEmailSaved(dir, saved); err != nil {
				s.mu.Lock()
				s.status.EmailDiscovery.Failed++
				s.status.Results[record.Index].Fields["email_search_status"] = "Failed"
				s.status.EmailDiscovery.Done++
				s.status.EmailDiscovery.Message = "Could not save email discoveries. Check your storage."
				s.mu.Unlock()
				storageFailed = true
				cancel()
				continue
			}
			s.mu.Lock()
			added = mergeEmailFields(&s.status.Results[record.Index], result.found)
			refreshVerification(&s.status.Results[record.Index], s.verificationResults)
			if added > 0 {
				s.status.EmailDiscovery.Found++
			}
			s.mu.Unlock()
		}
		if runCtx.Err() != nil {
			continue
		}
		s.mu.Lock()
		if blocked {
			s.status.EmailDiscovery.Blocked++
			s.status.Results[record.Index].Fields["email_search_status"] = "Blocked"
		} else if added == 0 {
			s.status.EmailDiscovery.NoNew++
			s.status.Results[record.Index].Fields["email_search_status"] = "No new emails"
		} else {
			s.status.Results[record.Index].Fields["email_search_status"] = "New emails found"
		}
		s.status.EmailDiscovery.Done++
		s.mu.Unlock()
	}
}
