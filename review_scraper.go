//go:build desktop

package main

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type reviewStatus struct {
	Running         bool                `json:"running"`
	Phase           string              `json:"phase"`
	Message         string              `json:"message"`
	Results         []map[string]string `json:"results"`
	Places          int                 `json:"places"`
	Limited         int                 `json:"limited"`
	Elapsed         string              `json:"elapsed"`
	WaitingForLogin bool                `json:"waitingForLogin"`
	startedAt       time.Time
	generation      uint64
	revision        uint64
	rowVersions     []uint64
}

type reviewChange struct {
	Index int               `json:"index"`
	Row   map[string]string `json:"row"`
}

type reviewDelta struct {
	Running         bool           `json:"running"`
	Phase           string         `json:"phase"`
	Message         string         `json:"message"`
	Places          int            `json:"places"`
	Limited         int            `json:"limited"`
	Elapsed         string         `json:"elapsed"`
	WaitingForLogin bool           `json:"waitingForLogin"`
	Generation      uint64         `json:"generation"`
	Revision        uint64         `json:"revision"`
	Reset           bool           `json:"reset"`
	Changes         []reviewChange `json:"changes"`
}

// ReviewChanges returns only rows changed since the supplied cursor.
func (s *ScrapeService) ReviewChanges(generation, revision uint64) reviewDelta {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := &s.reviews
	reset := generation != r.generation || revision > r.revision
	if reset {
		revision = 0
	}
	delta := reviewDelta{Running: r.Running, Phase: r.Phase, Message: r.Message, Places: r.Places, Limited: r.Limited, Elapsed: r.Elapsed, WaitingForLogin: r.WaitingForLogin, Generation: r.generation, Revision: r.revision, Reset: reset, Changes: []reviewChange{}}
	if r.Running && !r.startedAt.IsZero() {
		delta.Elapsed = time.Since(r.startedAt).Round(time.Second).String()
	}
	for i, row := range r.Results {
		if i < len(r.rowVersions) && r.rowVersions[i] <= revision {
			continue
		}
		copyRow := make(map[string]string, len(row))
		for key, value := range row {
			copyRow[key] = value
		}
		delta.Changes = append(delta.Changes, reviewChange{Index: i, Row: copyRow})
	}
	return delta
}

// Call with s.mu held after changing a result row.
func (s *ScrapeService) markReviewRowChanged(index int) {
	for len(s.reviews.rowVersions) < len(s.reviews.Results) {
		s.reviews.rowVersions = append(s.reviews.rowVersions, 0)
	}
	s.reviews.revision++
	s.reviews.rowVersions[index] = s.reviews.revision
}

func (s *ScrapeService) ReviewStatus() reviewStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot := s.reviews
	if snapshot.Running && !snapshot.startedAt.IsZero() {
		snapshot.Elapsed = time.Since(snapshot.startedAt).Round(time.Second).String()
	}
	snapshot.Results = make([]map[string]string, len(s.reviews.Results))
	for i, row := range s.reviews.Results {
		copyRow := make(map[string]string, len(row))
		for k, v := range row {
			copyRow[k] = v
		}
		snapshot.Results[i] = copyRow
	}
	return snapshot
}

func validateReviewURLs(input string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, line := range strings.Split(input, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		candidate := line
		if strings.HasPrefix(strings.ToLower(candidate), "maps.app.goo.gl/") {
			candidate = "https://" + candidate
		}
		u, err := url.Parse(candidate)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Port() != "" {
			return nil, fmt.Errorf("Enter valid Google Maps URLs, one per line.")
		}
		host := strings.ToLower(u.Hostname())
		if !((host == "maps.app.goo.gl" && u.Path != "" && u.Path != "/") || ((host == "google.com" || strings.HasSuffix(host, ".google.com")) && (u.Path == "/maps" || strings.HasPrefix(u.Path, "/maps/")))) {
			return nil, fmt.Errorf("Use Google Maps URLs with a /maps path or maps.app.goo.gl links.")
		}
		if !seen[candidate] {
			seen[candidate] = true
			out = append(out, candidate)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Enter at least one Google Maps URL.")
	}
	return out, nil
}
