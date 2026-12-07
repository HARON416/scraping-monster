//go:build desktop

package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

type scrapeStatus struct {
	Running           bool                 `json:"running"`
	ReviewRunning     bool                 `json:"reviewRunning"`
	Phase             string               `json:"phase"`
	Message           string               `json:"message"`
	Results           []business           `json:"results"`
	Total             int                  `json:"total"`
	Elapsed           string               `json:"elapsed"`
	SavedQuery        string               `json:"savedQuery,omitempty"`
	SavedMode         string               `json:"savedMode,omitempty"`
	CanResume         bool                 `json:"canResume"`
	EmailDiscovery    emailProgress        `json:"emailDiscovery"`
	EmailVerification verificationProgress `json:"emailVerification"`
}
type ScrapeService struct {
	mu                  sync.Mutex
	status              scrapeStatus
	cancel              context.CancelFunc
	emailCancel         context.CancelFunc
	verificationCancel  context.CancelFunc
	verificationResults verificationSaved
	reviewCancel        context.CancelFunc
	reviewContinue      chan struct{}
	reviews             reviewStatus
	startedAt           time.Time
	seen                map[string]int
	latitude, longitude float64
	haveCoordinates     bool
}

func (s *ScrapeService) Status() scrapeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := s.status
	snapshot.ReviewRunning = s.reviewCancel != nil
	if snapshot.Running && !s.startedAt.IsZero() {
		snapshot.Elapsed = time.Since(s.startedAt).Round(time.Second).String()
	}
	snapshot.Results = append([]business{}, s.status.Results...)
	for i := range snapshot.Results {
		if snapshot.Results[i].Fields != nil {
			fields := make(map[string]string, len(snapshot.Results[i].Fields))
			for key, value := range snapshot.Results[i].Fields {
				fields[key] = value
			}
			snapshot.Results[i].Fields = fields
		}
	}
	return snapshot
}

func scraperPath() (string, error) {
	if configured := os.Getenv("MAPSCOUT_SCRAPER"); configured != "" {
		path, err := exec.LookPath(configured)
		if err != nil {
			return "", fmt.Errorf("Search is not available. Check the application setup and try again.")
		}
		return path, nil
	}
	if executable, err := os.Executable(); err == nil {
		if path, err := exec.LookPath(filepath.Join(filepath.Dir(executable), "mapscout-patched-scraper")); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("./bin/mapscout-patched-scraper"); err == nil {
		return path, nil
	}
	if executable, err := os.Executable(); err == nil {
		if path, err := exec.LookPath(filepath.Join(filepath.Dir(executable), "google-maps-scraper")); err == nil {
			return path, nil
		}
	}
	if path, err := exec.LookPath("./bin/google-maps-scraper"); err == nil {
		return path, nil
	}
	if path, err := exec.LookPath("google-maps-scraper"); err == nil {
		return path, nil
	}
	return "", fmt.Errorf("Search is not available. Check the application setup and try again.")
}

type SearchOptions struct {
	Query           string  `json:"query"`
	Mode            string  `json:"mode"`
	Geo             string  `json:"geo"`
	Radius          int     `json:"radius"`
	Zoom            int     `json:"zoom"`
	GridBBox        string  `json:"gridBBox"`
	GridCell        float64 `json:"gridCell"`
	GridStrict      bool    `json:"gridStrict"`
	Depth           int     `json:"depth"`
	Concurrency     int     `json:"concurrency"`
	BrowserPoolSize int     `json:"browserPoolSize"`
	PagesPerBrowser int     `json:"pagesPerBrowser"`
	Email           bool    `json:"email"`
	Reviews         bool    `json:"reviews"`
	Lang            string  `json:"lang"`
	Proxies         string  `json:"proxies"`
	Inactivity      string  `json:"inactivity"`
}

func defaultOptions() SearchOptions {
	return SearchOptions{Mode: "detailed", Depth: 10, Concurrency: 4, PagesPerBrowser: 4, Zoom: 15, Radius: 10000, GridCell: 1, Lang: "en", Inactivity: "3m", Email: true}
}

// normalizeCoordinates accepts copied map coordinates with whitespace and validates their ranges.
func normalizeCoordinates(value string, bbox bool) (string, error) {
	parts := strings.Split(value, ",")
	count := 2
	if bbox {
		count = 4
	}
	if len(parts) != count {
		if bbox {
			return "", fmt.Errorf("Grid search needs two corners: enter the southwest latitude and longitude, then the northeast latitude and longitude.")
		}
		return "", fmt.Errorf("Enter the center coordinates as latitude, longitude.")
	}
	numbers := make([]float64, count)
	for i, part := range parts {
		parts[i] = strings.TrimSpace(part)
		n, err := strconv.ParseFloat(parts[i], 64)
		limit := 90.0
		if i%2 == 1 {
			limit = 180
		}
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || n < -limit || n > limit {
			if bbox {
				return "", fmt.Errorf("Check the grid bounds: latitudes must be between -90 and 90, and longitudes between -180 and 180.")
			}
			return "", fmt.Errorf("Check the center coordinates: latitude must be between -90 and 90, and longitude between -180 and 180.")
		}
		numbers[i] = n
	}
	if bbox && (numbers[0] >= numbers[2] || numbers[1] >= numbers[3]) {
		return "", fmt.Errorf("Check the grid bounds: the south and west coordinates must be less than the north and east coordinates.")
	}
	return strings.Join(parts, ","), nil
}

func (s *ScrapeService) StartWithOptions(o SearchOptions) error {
	o.Query = strings.TrimSpace(o.Query)
	if o.Query == "" {
		return fmt.Errorf("Enter at least one search query or Maps URL.")
	}
	if o.Mode != "detailed" && o.Mode != "fast" && o.Mode != "grid" {
		return fmt.Errorf("Choose a valid search mode.")
	}
	if o.Mode != "detailed" {
		for _, line := range strings.Split(o.Query, "\n") {
			query, _, _ := strings.Cut(strings.TrimSpace(line), "#!#")
			query = strings.ToLower(strings.TrimSpace(query))
			if strings.HasPrefix(query, "http://") || strings.HasPrefix(query, "https://") || strings.HasPrefix(query, "maps.app.goo.gl/") {
				return fmt.Errorf("Use detailed mode for Maps links; fast and grid modes require search queries.")
			}
		}
	}
	if o.Depth < 1 || o.Concurrency < 1 || o.Zoom < 1 || o.Zoom > 21 || (o.Mode != "fast" && (o.PagesPerBrowser < 1 || o.BrowserPoolSize < 0)) {
		return fmt.Errorf("Check depth, concurrency, browser pool, pages per browser, and zoom.")
	}
	if o.Mode == "fast" && (strings.TrimSpace(o.Geo) == "" || o.Radius < 1) {
		return fmt.Errorf("Fast mode requires coordinates and a positive radius.")
	}
	if o.Mode == "grid" && (strings.TrimSpace(o.GridBBox) == "" || o.GridCell <= 0) {
		return fmt.Errorf("Grid mode requires a bounding box and a positive cell size.")
	}
	if o.Mode == "fast" {
		var err error
		o.Geo, err = normalizeCoordinates(o.Geo, false)
		if err != nil {
			return err
		}
	}
	if o.Mode == "grid" {
		var err error
		o.GridBBox, err = normalizeCoordinates(o.GridBBox, true)
		if err != nil {
			return err
		}
	}
	if o.Inactivity != "" {
		if d, err := time.ParseDuration(o.Inactivity); err != nil || d <= 0 {
			return fmt.Errorf("Enter an inactivity timeout such as 3m.")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("A search or email discovery is already running.")
	}
	path, err := scraperPath()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.startedAt = time.Now()
	s.seen = make(map[string]int)
	s.haveCoordinates = false
	s.verificationResults = nil
	s.status = scrapeStatus{Running: true, Phase: "running", Message: "Starting search…", Results: []business{}}
	go s.runOptions(ctx, path, o, "")
	return nil
}

func (s *ScrapeService) Start(keyword, country, location string) error {
	keyword, country, location = strings.TrimSpace(keyword), strings.TrimSpace(country), strings.TrimSpace(location)
	if keyword == "" || country == "" || location == "" {
		return fmt.Errorf("Enter a keyword, country, and state or city.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("A search or email discovery is already running.")
	}
	path, err := scraperPath()
	if err != nil {
		return err
	}
	// The upstream input format is one query per line.
	clean := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	query := clean(keyword) + " in " + clean(location) + ", " + clean(country)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.startedAt = time.Now()
	s.seen = make(map[string]int)
	s.haveCoordinates = false
	s.verificationResults = nil
	s.status = scrapeStatus{Running: true, Phase: "running", Message: "Starting search…", Results: []business{}}
	go s.run(ctx, path, query)
	return nil
}
func (s *ScrapeService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
		s.status.Message = "Stopping…"
	}
}
func (s *ScrapeService) setMessage(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Message = msg
}
func (s *ScrapeService) setOutcome(phase, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Phase = phase
	s.status.Message = message
}

type upstreamEntry struct {
	Raw       map[string]json.RawMessage `json:"-"`
	PlaceID   string                     `json:"place_id"`
	CID       string                     `json:"cid"`
	Latitude  *float64                   `json:"latitude"`
	Longitude *float64                   `json:"longitude"`
	Title     string                     `json:"title"`
	Link      string                     `json:"link"`
	Category  string                     `json:"category"`
	Address   string                     `json:"address"`
	Phone     string                     `json:"phone"`
	Website   string                     `json:"web_site"`
	Hours     map[string][]string        `json:"open_hours"`
	Rating    float64                    `json:"review_rating"`
	Reviews   int                        `json:"review_count"`
}

// Keep the complete upstream JSON object so new output fields are not discarded.
func (e *upstreamEntry) UnmarshalJSON(data []byte) error {
	type plain upstreamEntry
	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*e = upstreamEntry(decoded)
	return json.Unmarshal(data, &e.Raw)
}

// Empty structured values (including objects containing only empty values) are
// shown as blank. Non-empty arrays and objects remain JSON so no detail is lost.
func hasData(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case []any:
		for _, item := range v {
			if hasData(item) {
				return true
			}
		}
		return false
	case map[string]any:
		for _, item := range v {
			if hasData(item) {
				return true
			}
		}
		return false
	default:
		return true
	}
}
func fieldText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var value any
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	if decoder.Decode(&value) != nil || !hasData(value) {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}
func (e upstreamEntry) fields() map[string]string {
	columns := []string{"input_id", "link", "title", "category", "categories", "address", "open_hours", "popular_times", "website", "phone", "plus_code", "review_count", "review_rating", "reviews_per_rating", "latitude", "longitude", "cid", "status", "descriptions", "reviews_link", "thumbnail", "timezone", "price_range", "data_id", "street_view_url", "place_id", "images", "reservations", "order_online", "menu", "owner", "complete_address", "credit_cards_accepted", "about", "emails"}
	fields := make(map[string]string, len(columns))
	for _, name := range columns {
		source := name
		if name == "website" {
			source = "web_site"
		}
		if name == "descriptions" {
			source = "description"
		}
		fields[name] = fieldText(e.Raw[source])
	}
	// Normalize original results as well as later email discoveries.
	mergeEmailFields(&business{Fields: fields}, nil)
	if fields["longitude"] == "" {
		fields["longitude"] = fieldText(e.Raw["longtitude"])
	}
	// The upstream struct encodes missing numeric ratings/counts as zero.
	if e.Rating == 0 {
		fields["review_rating"] = ""
	}
	if e.Reviews == 0 {
		fields["review_count"] = ""
	}
	if e.Latitude != nil && e.Longitude != nil && *e.Latitude == 0 && *e.Longitude == 0 {
		fields["latitude"], fields["longitude"] = "", ""
	}
	return fields
}

func (e upstreamEntry) business() business {
	days := make([]string, 0, len(e.Hours))
	for day := range e.Hours {
		days = append(days, day)
	}
	sort.Strings(days)
	hours := make([]string, 0, len(days))
	for _, day := range days {
		hours = append(hours, day+": "+strings.Join(e.Hours[day], ", "))
	}
	rating, reviews := "", ""
	if e.Rating > 0 {
		rating = strconv.FormatFloat(e.Rating, 'f', -1, 64)
	}
	if e.Reviews > 0 {
		reviews = strconv.Itoa(e.Reviews)
	}
	return business{Fields: e.fields(), Name: e.Title, URL: e.Link, Category: e.Category, Address: e.Address, Phone: e.Phone, Website: e.Website, Hours: strings.Join(hours, "; "), Rating: rating, Reviews: reviews}
}

// readResults consumes complete JSONL records only, leaving a partially written line for the next poll.
func (s *ScrapeService) readResults(path string, offset *int64) error {
	return s.readResultStream(path, offset, false)
}

func (s *ScrapeService) readResultStream(path string, offset *int64, preview bool) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err = f.Seek(*offset, io.SeekStart); err != nil {
		return err
	}
	reader := bufio.NewReader(f)
	for {
		line, readErr := reader.ReadBytes('\n')
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
		*offset += int64(len(line))
		// An empty fast-mode batch may be written as JSON null, not a place.
		if strings.TrimSpace(string(line)) == "null" {
			continue
		}
		var entries []upstreamEntry
		if len(line) > 0 && line[0] == '[' {
			if err := json.Unmarshal(line, &entries); err != nil {
				return fmt.Errorf("A saved result could not be read.")
			}
		} else {
			var entry upstreamEntry
			if err := json.Unmarshal(line, &entry); err != nil {
				return fmt.Errorf("A saved result could not be read.")
			}
			entries = []upstreamEntry{entry}
		}
		for _, entry := range entries {
			if entry.Title == "" {
				return fmt.Errorf("A saved result is missing a business name.")
			}
			s.mu.Lock()
			if !s.haveCoordinates && entry.Latitude != nil && entry.Longitude != nil && (*entry.Latitude != 0 || *entry.Longitude != 0) {
				s.latitude, s.longitude, s.haveCoordinates = *entry.Latitude, *entry.Longitude, true
			}
			if s.seen == nil {
				s.seen = make(map[string]int)
			}
			var keys []string
			if entry.CID != "" {
				keys = append(keys, "cid:"+entry.CID)
			}
			if entry.PlaceID != "" {
				keys = append(keys, "place:"+entry.PlaceID)
			}
			if entry.Link != "" {
				keys = append(keys, "link:"+entry.Link)
			}
			if len(keys) == 0 {
				keys = append(keys, "name:"+strings.ToLower(strings.TrimSpace(entry.Title)+"|"+strings.TrimSpace(entry.Address)))
			}
			index := -1
			for _, key := range keys {
				if existing := s.seen[key]; existing > 0 {
					index = existing - 1
					break
				}
			}
			if index < 0 {
				index = len(s.status.Results)
				row := entry.business()
				row.Pending = preview
				s.status.Results = append(s.status.Results, row)
			} else {
				// Prefer details already collected, filling gaps from later batches.
				row := &s.status.Results[index]
				if row.Fields == nil {
					row.Fields = make(map[string]string)
				}
				for name, value := range entry.fields() {
					if value != "" && (row.Fields[name] == "" || (!preview && row.Pending)) {
						row.Fields[name] = value
					}
				}
				if !preview {
					row.Pending = false
				}
			}
			if s.verificationResults != nil {
				refreshVerification(&s.status.Results[index], s.verificationResults)
			}
			for _, key := range keys {
				s.seen[key] = index + 1
			}

			count := len(s.status.Results)
			s.status.Message = fmt.Sprintf("Collected %d businesses…", count)
			s.mu.Unlock()
		}
	}
}

func (s *ScrapeService) run(ctx context.Context, executable, query string) {
	started := time.Now()
	defer func() {
		s.mu.Lock()
		s.status.Running = false
		s.status.Elapsed = time.Since(started).Round(time.Second).String()
		s.cancel = nil
		s.mu.Unlock()
	}()
	fail := func(err error) {
		if ctx.Err() != nil {
			s.setOutcome("stopped", "Search stopped. Any collected results are available to export.")
		} else {
			s.setOutcome("error", "Could not save the search. Check your storage and try again.")
		}
	}
	dir, err := os.MkdirTemp("", "mapscout-search-")
	if err != nil {
		fail(err)
		return
	}
	defer os.RemoveAll(dir)
	input, output := filepath.Join(dir, "query.txt"), filepath.Join(dir, "results.jsonl")
	if err := os.WriteFile(input, []byte(query+"\n"), 0600); err != nil {
		fail(err)
		return
	}
	if err := s.runUpstream(ctx, executable, input, output, false, ""); err != nil {
		fail(err)
		return
	}
	s.mu.Lock()
	lat, lon, haveCoordinates, count := s.latitude, s.longitude, s.haveCoordinates, len(s.status.Results)
	s.mu.Unlock()
	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}
	if !haveCoordinates {
		if count == 0 {
			s.setOutcome("complete", "Search complete.")
			return
		}
		fail(fmt.Errorf("Could not determine coordinates to search additional result pages. Collected results are available to export."))
		return
	}
	s.setMessage("Searching additional result pages…")
	geo := strconv.FormatFloat(lat, 'f', 7, 64) + "," + strconv.FormatFloat(lon, 'f', 7, 64)
	if err := s.runUpstream(ctx, executable, input, filepath.Join(dir, "additional.jsonl"), true, geo); err != nil {
		fail(err)
		return
	}
	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}
	s.setOutcome("complete", "Search complete.")
}

type savedSearch struct {
	Dir        string        `json:"dir"`
	Options    SearchOptions `json:"options"`
	NeedsProxy bool          `json:"needsProxy"`
	Phase      string        `json:"phase,omitempty"`
}

func jobsRoot() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	root = filepath.Join(root, "mapscout", "jobs")
	err = os.MkdirAll(root, 0700)
	return root, err
}
func writeSavedSearch(root string, saved savedSearch) error {
	data, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(root, ".last-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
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
	return os.Rename(name, filepath.Join(root, "last.json"))
}
func loadSavedSearch() (savedSearch, error) {
	var saved savedSearch
	root, err := jobsRoot()
	if err != nil {
		return saved, err
	}
	data, err := os.ReadFile(filepath.Join(root, "last.json"))
	if err != nil {
		return saved, err
	}
	err = json.Unmarshal(data, &saved)
	return saved, err
}
func (s *ScrapeService) RestoreLast() error {
	saved, err := loadSavedSearch()
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("Could not restore the previous search. Its saved information may be damaged.")
	}
	if saved.Dir == "" || strings.TrimSpace(saved.Options.Query) == "" || (saved.Options.Mode != "detailed" && saved.Options.Mode != "grid" && saved.Options.Mode != "fast") {
		return fmt.Errorf("Could not restore the previous search: saved search information is incomplete.")
	}
	info, err := os.Stat(saved.Dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("Could not restore the previous search: its saved folder is unavailable.")
	}
	s.mu.Lock()
	if s.status.Running || len(s.status.Results) > 0 {
		s.mu.Unlock()
		return nil
	}
	s.seen = make(map[string]int)
	phase := "stopped"
	message := "Previous search restored."
	if saved.Phase == "complete" {
		phase = "complete"
		message = "Previous search complete."
	}
	s.status = scrapeStatus{Phase: phase, Message: message, Results: []business{}, SavedQuery: saved.Options.Query, SavedMode: saved.Options.Mode, CanResume: phase != "complete" && saved.Options.Mode != "fast"}
	s.mu.Unlock()
	output := filepath.Join(saved.Dir, "results.jsonl")
	var offset int64
	if err = s.readResults(output, &offset); err != nil {
		s.mu.Lock()
		s.status.CanResume = false
		s.mu.Unlock()
		return fmt.Errorf("Could not fully restore the previous results. Any readable results are available to export.")
	}
	if info, e := os.Stat(output); e == nil && info.Size() != offset {
		s.mu.Lock()
		s.status.CanResume = false
		s.mu.Unlock()
		return fmt.Errorf("The previous results contain an incomplete record. Readable results are available to export; start a new search to continue.")
	} else if e != nil && !os.IsNotExist(e) {
		return fmt.Errorf("Could not read the previous results. Check that the saved search is accessible.")
	}
	if err := s.applySavedEmails(saved.Dir); err != nil {
		return fmt.Errorf("Could not restore saved email discoveries: %w", err)
	}
	if err := s.applySavedVerifications(saved.Dir); err != nil {
		return fmt.Errorf("Could not restore saved email checks: %w", err)
	}
	s.mu.Lock()
	s.status.Message = message
	s.mu.Unlock()
	return nil
}
func (s *ScrapeService) ResumeLast(proxy string) error {
	return s.resumeLast(proxy, nil)
}

// ResumeWithEmail applies the current column selection to optional email collection.
func (s *ScrapeService) ResumeWithEmail(proxy string, email bool) error {
	return s.resumeLast(proxy, &email)
}

func (s *ScrapeService) resumeLast(proxy string, email *bool) error {
	saved, err := loadSavedSearch()
	if err != nil {
		return fmt.Errorf("No saved search is available to resume.")
	}
	if saved.Phase == "complete" {
		return fmt.Errorf("The previous search is already complete.")
	}
	if saved.Options.Mode == "fast" {
		return fmt.Errorf("Fast searches cannot be resumed by the scraper.")
	}
	if email != nil {
		saved.Options.Email = *email
	}
	if saved.NeedsProxy && strings.TrimSpace(proxy) == "" {
		return fmt.Errorf("Enter the proxy used for this search before resuming.")
	}
	if saved.NeedsProxy {
		saved.Options.Proxies = proxy
	}
	output := filepath.Join(saved.Dir, "results.jsonl")
	var offset int64
	if err := (&ScrapeService{}).readResults(output, &offset); err != nil {
		return fmt.Errorf("Cannot resume: saved results are damaged. Export readable results and start a new search.")
	}
	if info, err := os.Stat(output); err == nil && info.Size() != offset {
		return fmt.Errorf("Cannot resume: saved results contain an incomplete record. Export the readable results and start a new search.")
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("Cannot read the saved results. Check that the saved search is accessible.")
	}
	path, err := scraperPath()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("A search or email discovery is already running.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.startedAt = time.Now()
	s.seen = make(map[string]int)
	s.status = scrapeStatus{Running: true, Phase: "running", Message: "Restoring previous results…", Results: []business{}, SavedQuery: saved.Options.Query, SavedMode: saved.Options.Mode}
	go func() {
		var offset int64
		if e := s.readResults(filepath.Join(saved.Dir, "results.jsonl"), &offset); e != nil {
			s.setOutcome("error", "Could not access the saved search. Check your storage and try again.")
			s.mu.Lock()
			s.status.Running = false
			s.cancel = nil
			s.mu.Unlock()
			return
		}
		if e := s.applySavedEmails(saved.Dir); e != nil {
			s.setOutcome("error", "Could not restore saved email discoveries.")
			s.mu.Lock()
			s.status.Running = false
			s.cancel = nil
			s.mu.Unlock()
			return
		}
		if e := s.applySavedVerifications(saved.Dir); e != nil {
			s.setOutcome("error", "Could not restore saved email checks.")
			s.mu.Lock()
			s.status.Running = false
			s.cancel = nil
			s.mu.Unlock()
			return
		}
		s.runOptions(ctx, path, saved.Options, saved.Dir)
	}()
	return nil
}

func (s *ScrapeService) runOptions(ctx context.Context, executable string, o SearchOptions, existingDir string) {
	started := time.Now()
	defer func() {
		s.mu.Lock()
		s.status.Running = false
		s.status.Elapsed = time.Since(started).Round(time.Second).String()
		s.cancel = nil
		s.mu.Unlock()
	}()
	dir := existingDir
	var err error
	if dir == "" {
		root, e := jobsRoot()
		if e != nil {
			s.setOutcome("error", "Could not access the saved search. Check your storage and try again.")
			return
		}
		dir, err = os.MkdirTemp(root, "search-")
		if err != nil {
			s.setOutcome("error", "Could not save the search. Check your storage and try again.")
			return
		}
		safe := o
		safe.Proxies = ""
		e = writeSavedSearch(root, savedSearch{Dir: dir, Options: safe, NeedsProxy: o.Proxies != "", Phase: "running"})
		if e != nil {
			s.setOutcome("error", "Could not access the saved search. Check your storage and try again.")
			return
		}
	}
	s.mu.Lock()
	s.status.SavedQuery = o.Query
	s.status.SavedMode = o.Mode
	s.status.CanResume = false
	s.mu.Unlock()
	input, output := filepath.Join(dir, "query.txt"), filepath.Join(dir, "results.jsonl")
	if err = os.WriteFile(input, []byte(o.Query+"\n"), 0600); err == nil {
		err = s.executeOptions(ctx, executable, input, output, o)
	}
	phase, message := "complete", "Search complete. Results depend on what Google returns."
	if ctx.Err() != nil {
		phase, message = "stopped", "Search stopped. Any collected results are available to export."
	} else if err != nil {
		phase, message = "error", err.Error()
	}
	saved, saveErr := loadSavedSearch()
	if saveErr == nil && saved.Dir == dir {
		saved.Phase = phase
		saveErr = writeSavedSearch(filepath.Dir(dir), saved)
	}
	if saveErr != nil {
		phase = "error"
		message += " Could not save the search status. Check your storage and try again."
	}
	canResume := phase != "complete" && o.Mode != "fast" && saveErr == nil
	if canResume {
		var checkOffset int64
		checkErr := (&ScrapeService{}).readResults(output, &checkOffset)
		if info, statErr := os.Stat(output); statErr == nil && info.Size() != checkOffset {
			checkErr = fmt.Errorf("incomplete result record")
		} else if statErr != nil && !os.IsNotExist(statErr) {
			checkErr = statErr
		}
		if checkErr != nil {
			canResume = false
			message += " Saved results are incomplete or damaged; export readable results and start a new search."
		}
	}
	s.mu.Lock()
	s.status.Phase = phase
	s.status.Message = message
	s.status.CanResume = canResume
	s.mu.Unlock()

}

func (s *ScrapeService) executeOptions(ctx context.Context, executable, input, output string, o SearchOptions) error {
	if o.Mode == "fast" {
		var err error
		o.Geo, err = normalizeCoordinates(o.Geo, false)
		if err != nil {
			return err
		}
	}
	if o.Mode == "grid" {
		var err error
		o.GridBBox, err = normalizeCoordinates(o.GridBBox, true)
		if err != nil {
			return err
		}
	}
	args := []string{"-input", input, "-results", output, "-json", "-depth", strconv.Itoa(o.Depth), "-c", strconv.Itoa(o.Concurrency), "-zoom", strconv.Itoa(o.Zoom)}
	if o.Mode != "fast" {
		args = append(args, "-resume", "-browser-pool-size", strconv.Itoa(o.BrowserPoolSize), "-pages-per-browser", strconv.Itoa(o.PagesPerBrowser))
	}
	if o.Mode == "fast" {
		args = append(args, "-fast-mode", "-geo", o.Geo, "-radius", strconv.Itoa(o.Radius))
	} else {
		if o.Email {
			args = append(args, "-email")
		}
		if o.Mode == "grid" {
			args = append(args, "-grid-bbox", o.GridBBox, "-grid-cell", strconv.FormatFloat(o.GridCell, 'f', -1, 64))
			if o.GridStrict {
				args = append(args, "-grid-strict")
			}
		}
	}
	if o.Lang != "" {
		args = append(args, "-lang", o.Lang)
	}
	if o.Proxies != "" {
		args = append(args, "-proxies", o.Proxies)
	}
	if o.Inactivity != "" {
		args = append(args, "-exit-on-inactivity", o.Inactivity)
	}
	return s.executeCommand(ctx, executable, output, args)
}

func (s *ScrapeService) runUpstream(ctx context.Context, executable, input, output string, fast bool, geo string) error {
	// Both modes stop when Google has no more results; upstream requires a positive depth.
	args := []string{"-input", input, "-results", output, "-json", "-depth", "2147483647", "-c", "4", "-browser-pool-size", "1", "-pages-per-browser", "4"}
	if fast {
		args = append(args, "-fast-mode", "-geo", geo, "-radius", "20100000")
	} else {
		args = append(args, "-email")
	}
	return s.executeCommand(ctx, executable, output, args)
}

func (s *ScrapeService) executeCommand(ctx context.Context, executable, output string, args []string) error {
	previewFile, err := os.CreateTemp("", "mapscout-preview-*.jsonl")
	if err != nil {
		return fmt.Errorf("Could not prepare the search. Check your storage and try again.")
	}
	previewPath := previewFile.Name()
	if err := previewFile.Close(); err != nil {
		os.Remove(previewPath)
		return err
	}
	defer os.Remove(previewPath)
	cmd := exec.CommandContext(ctx, executable, args...)
	cmd.Env = append(os.Environ(), "DISABLE_TELEMETRY=1", "MAPSCOUT_PREVIEW_FILE="+previewPath)
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 10 * time.Second
	var stderr limitedLog
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("Could not start the search. Check the application setup and try again.")
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	if ctx.Err() == nil {
		s.setMessage("Searching Google Maps…")
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var offset, previewOffset int64
	var readErr error
	for {
		select {
		case <-ticker.C:
			if readErr == nil {
				readErr = s.readResultStream(previewPath, &previewOffset, true)
				if readErr == nil {
					readErr = s.readResults(output, &offset)
				}
			}
			if readErr != nil {
				_ = cmd.Process.Kill()
			}
		case runErr := <-done:
			if readErr == nil {
				readErr = s.readResultStream(previewPath, &previewOffset, true)
				if readErr == nil {
					readErr = s.readResults(output, &offset)
				}
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if readErr != nil {
				return readErr
			}
			if runErr != nil {
				detail := strings.ToLower(stderr.String())
				switch {
				case strings.Contains(detail, "proxy"):
					return fmt.Errorf("Could not connect through the proxy. Check its address and credentials, then try again.")
				case strings.Contains(detail, "browser") || strings.Contains(detail, "playwright"):
					return fmt.Errorf("Could not start the browser needed for this search. Check the application setup and try again.")
				case strings.Contains(detail, "network") || strings.Contains(detail, "connection") || strings.Contains(detail, "dns") || strings.Contains(detail, "timeout"):
					return fmt.Errorf("Could not complete the search because of a connection problem. Check your connection and try again.")
				default:
					return fmt.Errorf("The search could not finish. Check your settings and try again. Any collected results are available to export.")
				}
			}
			info, err := os.Stat(output)
			if err != nil {
				return fmt.Errorf("The search did not produce a results file. Check your settings and try again.")
			}
			if info.Size() != offset {
				return fmt.Errorf("The search produced an incomplete result. Any readable results are available to export.")
			}
			return nil
		}
	}
}

type limitedLog struct{ buf strings.Builder }

func (l *limitedLog) Write(p []byte) (int, error) {
	n := len(p)
	if l.buf.Len() < 4096 {
		remaining := 4096 - l.buf.Len()
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = l.buf.Write(p)
	}
	return n, nil
}
func (l *limitedLog) String() string { return l.buf.String() }
func main() {
	service := &ScrapeService{}
	var logger *slog.Logger
	if os.Getenv("FRONTEND_DEVSERVER_URL") != "" {
		logger = slog.New(devLogHandler{application.DefaultLogger(slog.LevelInfo).Handler()})
	}
	app := application.New(application.Options{Logger: logger, Name: "Mapscout", Description: "Local business research", Services: []application.Service{application.NewService(service), application.NewService(&YouTubeService{})}, Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)}, Mac: application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true}})
	app.Window.NewWithOptions(application.WebviewWindowOptions{Name: "main", Title: "Mapscout", Width: 1440, Height: 900, MinWidth: 900, MinHeight: 640, BackgroundColour: application.NewRGB(255, 255, 255), URL: "/", Frameless: true})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
