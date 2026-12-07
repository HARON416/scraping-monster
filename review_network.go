//go:build desktop

package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"sync"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

var reviewImageBlockPatterns = []string{"*://*.googleusercontent.com/*"}

// decodeNetworkReviews reads only fields verified against the visible review cards.
// Google may change this undocumented format; malformed records are ignored.
func decodeNetworkReviews(body []byte) []map[string]string {
	rows, _, _ := decodeNetworkReviewPage(body)
	return rows
}

// The token format is undocumented; accept the terminal signal only from a
// structurally valid, non-empty review page with a null continuation token.
func decodeNetworkReviewPage(body []byte) ([]map[string]string, bool, bool) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(bytes.TrimSpace(body), []byte(")]}'"))))
	var rows []map[string]string
	known, terminal := false, false
	for {
		var frame any
		if err := dec.Decode(&frame); err == io.EOF {
			break
		} else if err != nil {
			return rows, false, false
		}
		entries, _ := frame.([]any)
		for _, entry := range entries {
			envelope, ok := entry.([]any)
			if !ok || len(envelope) < 3 || envelope[0] != "wrb.fr" || envelope[1] != "qv9Egd" {
				continue
			}
			raw, ok := envelope[2].(string)
			if !ok {
				continue
			}
			var payload []any
			if json.Unmarshal([]byte(raw), &payload) != nil || len(payload) < 3 {
				continue
			}
			reviews, ok := payload[2].([]any)
			if !ok || len(reviews) == 0 {
				continue
			}
			pageStart := len(rows)
			switch token := payload[1].(type) {
			case nil:
				known, terminal = true, true
			case string:
				known, terminal = token != "", false
			default:
				known, terminal = false, false
			}
			for _, review := range reviews {
				id := networkString(review, 0, 0)
				if id == "" {
					continue
				}
				rows = append(rows, map[string]string{
					"review_id": id, "Name": networkString(review, 0, 1, 4, 5, 0),
					"Description": networkString(review, 0, 2, 15, 0, 0),
					"When":        networkString(review, 0, 1, 6),
					"author_url":  networkString(review, 0, 1, 4, 2, 0),
					"reply_text":  networkString(review, 0, 3, 14, 0, 0),
					"source":      "google_maps_network", "collection_status": "not verified",
				})
			}
			if len(rows) == pageStart {
				known, terminal = false, false
			}
		}
	}
	return rows, known && len(rows) > 0, terminal
}

type reviewNetworkProgress struct {
	mu              sync.Mutex
	next, latest    uint64
	pending         int
	known, terminal bool
}

func (p *reviewNetworkProgress) start() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.next++
	p.pending++
	return p.next
}

func (p *reviewNetworkProgress) finish(seq uint64, known, terminal bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending--
	if seq >= p.latest {
		p.latest, p.known, p.terminal = seq, known, terminal
	}
}

func (p *reviewNetworkProgress) state() (bool, bool) {
	if p == nil {
		return false, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pending == 0 && p.known && p.terminal, p.pending > 0 || (p.known && !p.terminal)
}

func (p *reviewNetworkProgress) atEnd() bool {
	end, _ := p.state()
	return end
}

func networkString(v any, path ...int) string {
	for _, index := range path {
		values, ok := v.([]any)
		if !ok || index >= len(values) {
			return ""
		}
		v = values[index]
	}
	value, _ := v.(string)
	return value
}

// Observe only browser-initiated review RPC responses. No request credentials or
// response bodies are persisted. Network capture is best-effort: DOM collection
// remains available if Google changes the endpoint or response format.
func observeReviewNetwork(ctx context.Context, page *rod.Page) (<-chan []map[string]string, *reviewNetworkProgress, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(ctx)
	p := page.Context(ctx)
	if err := (proto.NetworkEnable{}).Call(p); err != nil {
		cancel()
		return nil, nil, nil, err
	}
	// Review and profile photo URLs are retained in the DOM even when the
	// image files are not downloaded. Keep collection working if CDP declines.
	_ = (proto.NetworkSetBlockedURLs{Urls: reviewImageBlockPatterns}).Call(p)
	output := make(chan []map[string]string, 128)
	pending := map[proto.NetworkRequestID]uint64{}
	progress := &reviewNetworkProgress{}
	var mu sync.Mutex
	wait := p.EachEvent(
		func(ev *proto.NetworkRequestWillBeSent) {
			u, err := url.Parse(ev.Request.URL)
			if err != nil || u.Hostname() != "www.google.com" || u.Path != "/maps/_/MapsWizUi/data/batchexecute" || u.Query().Get("rpcids") != "qv9Egd" {
				return
			}
			mu.Lock()
			if _, exists := pending[ev.RequestID]; !exists {
				pending[ev.RequestID] = progress.start()
			}
			mu.Unlock()
		},
		func(ev *proto.NetworkLoadingFailed) {
			mu.Lock()
			seq, found := pending[ev.RequestID]
			delete(pending, ev.RequestID)
			mu.Unlock()
			if found {
				progress.finish(seq, false, false)
			}
		},
		func(ev *proto.NetworkLoadingFinished) {
			mu.Lock()
			seq, found := pending[ev.RequestID]
			delete(pending, ev.RequestID)
			mu.Unlock()
			if !found {
				return
			}
			go func(id proto.NetworkRequestID, seq uint64) {
				known, terminal := false, false
				defer func() { progress.finish(seq, known, terminal) }()
				response, err := (proto.NetworkGetResponseBody{RequestID: id}).Call(p)
				if err != nil {
					return
				}
				body := []byte(response.Body)
				if response.Base64Encoded {
					body, err = base64.StdEncoding.DecodeString(response.Body)
					if err != nil {
						return
					}
				}
				rows, pageKnown, pageTerminal := decodeNetworkReviewPage(body)
				if len(rows) == 0 {
					return
				}
				select {
				case output <- rows:
					known, terminal = pageKnown, pageTerminal
				case <-ctx.Done():
				}
			}(ev.RequestID, seq)
		},
	)
	go wait()
	return output, progress, cancel, nil
}
