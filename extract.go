package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

type business struct {
	Fields   map[string]string `json:"fields,omitempty"`
	Pending  bool              `json:"pending,omitempty"`
	Name     string            `json:"name"`
	URL      string            `json:"listing_url"`
	ID       string            `json:"id,omitempty"`
	Category string            `json:"category"`
	Address  string            `json:"address"`
	Hours    string            `json:"hours"`
	Phone    string            `json:"phone"`
	Website  string            `json:"website"`
	Rating   string            `json:"rating"`
	Reviews  string            `json:"reviews"`
	Error    string            `json:"error,omitempty"`
}

// Use DOM structure and identifiers only; no translated labels or page text
// are used to find a result. Prefer the specific tile used by local search.
const extractResultsJS = `() => {
 const root = document.querySelector('#search');
 if (!root) return [];
 const results = [];
 const seen = new Set();
 for (const card of root.querySelectorAll('[id^="pv-/g/"]')) {
  const heading = card.querySelector('[role="heading"]');
  const name = heading && heading.textContent.trim();
  const id = card.id.slice(3);
  if (!name || seen.has(id)) continue;
  seen.add(id);
  const cidNode = card.matches('[data-ludocid]') ? card : card.querySelector('[data-ludocid]');
  const cid = cidNode && cidNode.getAttribute('data-ludocid');
  const url = /^\d+$/.test(cid || '')
    ? 'https://www.google.com/maps?cid=' + cid
    : 'https://www.google.com/maps/place/' + encodeURIComponent(name) + '/data=!4m2!3m1!1s' + id;
  results.push({name, listing_url: url, id: card.id});
 }
 if (results.length) return results;
 for (const card of root.querySelectorAll('[data-ludocid]:has([role="heading"])')) {
  const id = card.getAttribute('data-ludocid');
  const name = card.querySelector('[role="heading"]').textContent.trim();
  if (!name || !/^\d+$/.test(id) || seen.has(id)) continue;
  seen.add(id);
  results.push({name, listing_url: 'https://www.google.com/maps?cid=' + id, id: 'cid:' + id});
 }
 return results;
}`

func readBusinesses(page *rod.Page) ([]business, error) {
	result, err := page.Timeout(5 * time.Second).Eval(extractResultsJS)
	if err != nil {
		return nil, fmt.Errorf("read result DOM: %w", err)
	}
	var businesses []business
	if err := result.Value.Unmarshal(&businesses); err != nil {
		return nil, fmt.Errorf("decode results: %w", err)
	}
	return businesses, nil
}

const extractDetailsJS = `(expected) => {
 const panels = [...document.querySelectorAll('[data-viewer-type="10"]')];
 const panel = panels.find(p => p.querySelector('h2')?.textContent.trim() === expected);
 if (!panel) return null;
 const option = type => panel.querySelector('[data-option-type="' + type + '"] [jsname="eSHGZ"]')?.textContent.replace(/[\u2066-\u2069]/g, '').trim() || '';
 const text = selector => panel.querySelector(selector)?.textContent.trim() || '';
 const candidateWebsite = panel.querySelector('a.cevG5[href^="http"]')?.href || option(7);
 const website = /^https?:\/\//i.test(candidateWebsite) ? candidateWebsite : '';
 const candidatePhone = option(6);
 const phone = (candidatePhone.match(/[0-9]/g) || []).length >= 5 ? candidatePhone : '';
 return {name: expected, category: option(3), address: option(4), hours: option(5), phone, website, rating: text('.rGaJuf'), reviews: text('.leIgTe')};
}`

func readDetails(page *rod.Page, name string) (*business, error) {
	result, err := page.Timeout(5*time.Second).Eval(extractDetailsJS, name)
	if err != nil {
		return nil, fmt.Errorf("read details DOM: %w", err)
	}
	var details *business
	if err := result.Value.Unmarshal(&details); err != nil {
		return nil, err
	}
	return details, nil
}

func scrapeDetails(page *rod.Page, result business) (business, error) {
	selector := `[id="` + result.ID + `"]`
	if strings.HasPrefix(result.ID, "cid:") {
		selector = `[data-ludocid="` + strings.TrimPrefix(result.ID, "cid:") + `"]`
	}
	card, err := page.Timeout(5 * time.Second).Element(selector)
	if err != nil {
		return result, fmt.Errorf("find result: %w", err)
	}
	if err := card.Timeout(10*time.Second).Click(proto.InputMouseButtonLeft, 1); err != nil {
		return result, fmt.Errorf("click result: %w", err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		details, err := readDetails(page, result.Name)
		if err != nil {
			return result, err
		}
		if details != nil {
			details.URL = result.URL
			details.ID = result.ID
			return *details, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return result, fmt.Errorf("details card did not appear for this result")
}
