//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

func (s *ScrapeService) StartReviewScrape(input string) error {
	urls, err := validateReviewURLs(input)
	if err != nil {
		return err
	}
	chrome, found := launcher.LookPath()
	if !found {
		return fmt.Errorf("Chrome or Chromium was not found. Install a browser and try again.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("Wait for the current processing to finish.")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.reviewCancel = cancel
	s.reviewContinue = make(chan struct{}, 1)
	s.reviews = reviewStatus{Running: true, Phase: "running", Message: "Opening browser…", Results: []map[string]string{}, startedAt: time.Now(), generation: s.reviews.generation + 1}
	go s.runLocalReviews(ctx, chrome, urls, s.reviewContinue)
	return nil
}
func (s *ScrapeService) StopReviewScrape() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reviewCancel != nil {
		s.reviewCancel()
	}
}
func (s *ScrapeService) ContinueReviewScrape() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reviewContinue != nil && s.reviews.WaitingForLogin {
		select {
		case s.reviewContinue <- struct{}{}:
		default:
		}
	}
}
func (s *ScrapeService) reviewMessage(message string, waiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reviews.Message = message
	s.reviews.WaitingForLogin = waiting
}

func (s *ScrapeService) runLocalReviews(ctx context.Context, chrome string, urls []string, resume <-chan struct{}) {
	phase, message := "complete", "Finished collecting available reviews. Google may not show every review."
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if phase == "complete" && s.reviews.Limited > 0 {
			phase = "stopped"
			message = "Review loading stopped after no further progress. Completion could not be confirmed; the collected reviews are available to export."
		}
		s.reviewCancel = nil
		s.reviewContinue = nil
		s.reviews.Running = false
		s.reviews.WaitingForLogin = false
		s.reviews.Elapsed = time.Since(s.reviews.startedAt).Round(time.Second).String()
		s.reviews.Phase = phase
		s.reviews.Message = message
	}()
	fail := func(e error) {
		if ctx.Err() != nil {
			phase, message = "stopped", "Review collection stopped. Collected reviews are available to export."
		} else {
			phase, message = "error", e.Error()
		}
	}
	config, err := os.UserConfigDir()
	if err != nil {
		fail(fmt.Errorf("Could not find the review browser profile."))
		return
	}
	profile := filepath.Join(config, "mapscout", "upstream-review-browser")
	if err = os.MkdirAll(profile, 0700); err != nil {
		fail(fmt.Errorf("Could not open the review browser profile."))
		return
	}
	browser, page, err := openReviewBrowser(ctx, chrome, profile, true)
	if err != nil {
		fail(err)
		return
	}
	defer func() {
		if browser != nil {
			_ = browser.Context(context.Background()).Close()
		}
	}()
	for _, target := range urls {
		seen := map[string]int{}
		for {
			err = s.collectReviewPlace(ctx, page, target, seen)
			if !errors.Is(err, errLoginRequired) {
				break
			}
			_ = browser.Context(context.Background()).Close()
			browser, page, err = openReviewBrowser(ctx, chrome, profile, false)
			if err != nil {
				fail(err)
				return
			}
			if err = page.Context(ctx).Navigate(target); err != nil {
				fail(fmt.Errorf("Could not open Google Maps for sign in."))
				return
			}
			s.reviewMessage("Sign in to Google Maps in the browser, then select Continue.", true)
			select {
			case <-ctx.Done():
				fail(ctx.Err())
				return
			case <-resume:
			}
			s.reviewMessage("Checking Google Maps access…", false)
			_ = browser.Context(context.Background()).Close()
			browser, page, err = openReviewBrowser(ctx, chrome, profile, true)
			if err != nil {
				fail(err)
				return
			}
		}
		if err != nil {
			fail(err)
			return
		}
		s.mu.Lock()
		s.reviews.Places++
		s.mu.Unlock()
	}
}

func newReviewBrowserLauncher(chrome, profile string, port int, headless bool) *launcher.Launcher {
	l := newBrowserLauncher(chrome, profile, port).Headless(headless)
	if headless {
		l.Set("window-size", "1920,1080")
	}
	return l
}

func openReviewBrowser(ctx context.Context, chrome, profile string, headless bool) (*rod.Browser, *rod.Page, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, nil, fmt.Errorf("Could not start the review browser.")
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	l := newReviewBrowserLauncher(chrome, profile, port, headless).Context(ctx)
	control, err := l.Launch()
	if err != nil {
		return nil, nil, fmt.Errorf("Could not open Chrome. Check that the review browser profile is not already in use.")
	}
	browser := rod.New().ControlURL(control).Context(ctx).NoDefaultDevice()
	if err = browser.Connect(); err != nil {
		l.Kill()
		return nil, nil, fmt.Errorf("Could not connect to the review browser.")
	}
	page, err := browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		_ = browser.Context(context.Background()).Close()
		return nil, nil, fmt.Errorf("Could not open the review browser tab.")
	}
	if headless {
		ua, e := page.Context(ctx).Eval(`() => navigator.userAgent`)
		if e == nil {
			e = (proto.NetworkSetUserAgentOverride{UserAgent: strings.ReplaceAll(ua.Value.String(), "HeadlessChrome", "Chrome")}).Call(page.Context(ctx))
		}
		if e != nil {
			_ = browser.Context(context.Background()).Close()
			return nil, nil, fmt.Errorf("Could not configure the review browser.")
		}
	}
	return browser, page, nil
}

func (s *ScrapeService) collectReviewPlace(ctx context.Context, page *rod.Page, target string, seen map[string]int) error {
	networkRows, networkProgress, stopNetwork, err := observeReviewNetwork(ctx, page)
	if err == nil {
		defer stopNetwork()
	}
	s.reviewMessage("Opening Google Maps…", false)
	// Let Chrome resolve share links before adding Maps-specific parameters. This
	// preserves the share URL exactly as supplied and uses the same browser
	// session for the redirect and the subsequent review collection.
	if u, _ := url.Parse(target); u != nil && strings.EqualFold(u.Hostname(), "maps.app.goo.gl") {
		s.reviewMessage("Resolving Google Maps share link…", false)
		if err = page.Context(ctx).Navigate(target); err != nil {
			return fmt.Errorf("Could not open the Google Maps share link.")
		}
		if err = waitLocalReviews(ctx, page); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("Could not resolve the Google Maps share link. Check that the link is valid and try again.")
		}
		info, e := page.Context(ctx).Info()
		if e != nil {
			return fmt.Errorf("Could not resolve the Google Maps share link.")
		}
		target, err = resolvedReviewURL(info.URL)
		if err != nil {
			return err
		}
	}
	u, _ := url.Parse(target)
	q := u.Query()
	q.Set("hl", "en")
	u.RawQuery = q.Encode()
	target = u.String()
	s.reviewMessage("Opening Google Maps…", false)
	if err = page.Context(ctx).Navigate(target); err != nil {
		return fmt.Errorf("Could not open the Google Maps URL.")
	}
	if err = waitLocalReviews(ctx, page); err != nil {
		return err
	}
	err = collectLocalReviews(ctx, rodReviewPage{page}, s, seen, networkRows, networkProgress)
	if err != nil {
		return err
	}
	if len(seen) == 0 {
		return fmt.Errorf("No reviews were collected. Check that the place and its reviews are available in the browser.")
	}
	return nil
}

func resolvedReviewURL(raw string) (string, error) {
	urls, err := validateReviewURLs(raw)
	if err != nil || len(urls) != 1 {
		return "", fmt.Errorf("The share link did not resolve to a Google Maps place. Check the link and try again.")
	}
	u, _ := url.Parse(urls[0])
	if strings.EqualFold(u.Hostname(), "maps.app.goo.gl") {
		return "", fmt.Errorf("The share link did not resolve to a Google Maps place. Check the link and try again.")
	}
	return urls[0], nil
}

var errLoginRequired = errors.New("Google Maps sign-in required")

type localReviewSnapshot struct {
	Limited   bool                `json:"limited"`
	SignedOut bool                `json:"signedOut"`
	Open      bool                `json:"open"`
	Expanded  bool                `json:"expanded"`
	Cards     []map[string]string `json:"cards"`
}
type localReviewPage interface {
	snapshot(context.Context) (localReviewSnapshot, error)
	scroll(context.Context) (bool, error)
	wait(context.Context, time.Duration) error
}
type rodReviewPage struct{ page *rod.Page }

const localReviewSnapshotJS = `() => {
 const signedOut=!!document.querySelector('a[href*="accounts.google.com/ServiceLogin"],a[href*="accounts.google.com/signin"],a[aria-label="Sign in"]');
 const limited=(document.body?.innerText||'').includes("You're seeing a limited view of Google Maps");
 const tabs=[...document.querySelectorAll('button[role="tab"]')];
 const tab=tabs.find(t=>/review/i.test(t.getAttribute('aria-label')||t.textContent||'')) || (tabs.length>=3 ? tabs.find(t=>t.getAttribute('data-tab-index')==='1') : null);
 if(tab && tab.getAttribute('aria-selected')!=='true'){tab.click();return {limited,signedOut,open:false,cards:[]};}
 const open=!!tab && tab.getAttribute('aria-selected')==='true';
 const business=document.querySelector('h1')?.textContent?.trim() || document.querySelector('[role="main"][aria-label]')?.getAttribute('aria-label') || '';
 const hex=(location.href.match(/!1s0x[0-9a-f]+:0x([0-9a-f]+)/i)||[])[1];
 const cid=new URL(location.href).searchParams.get('cid') || (hex ? BigInt('0x'+hex).toString() : '');
 let expanded=false;
 const selector='.jftiEf[data-review-id]';
 let state=window.__mapscoutReviewCards;
 if(!state){
  state={dirty:new Set(document.querySelectorAll(selector))};
  const mark=node=>{
   const element=node.nodeType===Node.ELEMENT_NODE?node:node.parentElement;
   if(!element)return;
   const card=element.closest(selector);if(card)state.dirty.add(card);
  };
  state.observer=new MutationObserver(records=>{for(const record of records){mark(record.target);if(record.type==='childList')record.addedNodes.forEach(node=>{mark(node);if(node.nodeType===Node.ELEMENT_NODE)node.querySelectorAll(selector).forEach(c=>state.dirty.add(c));});}});
  state.observer.observe(document.body,{subtree:true,childList:true,characterData:true,attributes:true,attributeFilter:['src','style','class','data-review-id','aria-expanded']});
  window.__mapscoutReviewCards=state;
 }
 const pending=[...state.dirty];state.dirty.clear();
 const cards=pending.filter(card=>card.isConnected).map(card=>{
  card.querySelectorAll('.MyEned button.w8nwRe:not([aria-expanded="true"])').forEach(b=>{if(!b.dataset.mapscoutExpanded){b.dataset.mapscoutExpanded="1";b.click();expanded=true;state.dirty.add(card);}});
  const rating=(card.querySelector('.kvMYJc')?.getAttribute('aria-label')||'').match(/\d+(?:\.\d+)?/)?.[0]||'';
  const images=[...new Set([
   ...[...card.querySelectorAll('.KtCyie img,.Tya61d img,.review-photos img')].map(i=>i.getAttribute('src')),
   ...[...card.querySelectorAll('.KtCyie,.Tya61d,.review-photos')].map(e=>getComputedStyle(e).backgroundImage.match(/^url\(["']?(.*?)["']?\)$/)?.[1])
  ].filter(Boolean))];
  return {business_name:business,cid,Name:card.querySelector('.d4r55')?.textContent?.trim()||'',ProfilePicture:card.querySelector('img.NBa7we')?.getAttribute('src')||'',Rating:rating,Description:card.querySelector('.MyEned .wiI7pd')?.textContent?.trim()||'',Images:JSON.stringify(images),When:card.querySelector('.rsqaWe')?.textContent?.trim()||'',review_id:card.getAttribute('data-review-id')||'',author_url:card.querySelector('button.al6Kxe[data-href],button.WEBjve[data-href]')?.getAttribute('data-href')||'',reply_text:card.querySelector('.CDe7pd .wiI7pd')?.textContent?.trim()||'',source:'google_maps_dom',collection_status:'not verified'};
 }).filter(c=>c.Name && c.review_id);
 return {limited,signedOut,open,expanded,cards};
}`

func (p rodReviewPage) snapshot(ctx context.Context) (localReviewSnapshot, error) {
	var snap localReviewSnapshot
	v, err := p.page.Context(ctx).Timeout(10 * time.Second).Eval(localReviewSnapshotJS)
	if err != nil {
		return snap, fmt.Errorf("Could not read the Google Maps review page.")
	}
	if err = v.Value.Unmarshal(&snap); err != nil {
		return snap, fmt.Errorf("Could not read the Google Maps reviews.")
	}
	return snap, nil
}
func (p rodReviewPage) scroll(ctx context.Context) (bool, error) {
	v, err := p.page.Context(ctx).Timeout(10 * time.Second).Eval(`() => { let e=document.querySelector('.jftiEf[data-review-id]'); while(e&&e!==document.body){const s=getComputedStyle(e);if((s.overflowY==='auto'||s.overflowY==='scroll')&&e.scrollHeight>e.clientHeight&&e.clientHeight>100){e.scrollTop=e.scrollHeight;e.dispatchEvent(new Event('scroll',{bubbles:true}));return true;}e=e.parentElement;} return false; }`)
	if err != nil {
		return false, fmt.Errorf("Could not scroll the Google Maps reviews.")
	}
	return v.Value.Bool(), nil
}
func (p rodReviewPage) wait(ctx context.Context, d time.Duration) error { return reviewDelay(ctx, d) }
func reviewDelay(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
func waitLocalReviews(ctx context.Context, p *rod.Page) error {
	for i := 0; i < 30; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		v, e := p.Context(ctx).Timeout(5 * time.Second).Eval(`() => !!document.querySelector('[role="main"],button[role="tab"],.jftiEf')`)
		if e == nil && v.Value.Bool() {
			return reviewDelay(ctx, time.Second)
		}
		if e = reviewDelay(ctx, time.Second); e != nil {
			return e
		}
	}
	return fmt.Errorf("Google Maps did not finish loading. Check the browser and try again.")
}
func collectLocalReviews(ctx context.Context, p localReviewPage, s *ScrapeService, seen map[string]int, network <-chan []map[string]string, progress ...*reviewNetworkProgress) error {
	const maxIdleChecks = 15
	idle, notOpen, endIdle := 0, 0, 0
	metadata := map[string]string{}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		snap, err := p.snapshot(ctx)
		if err != nil {
			return err
		}
		if snap.SignedOut {
			return errLoginRequired
		}
		if !snap.Open && len(snap.Cards) == 0 {
			notOpen++
			if notOpen >= 15 {
				return fmt.Errorf("Could not open the review panel. Check the place in the browser and try again.")
			}
			if err = p.wait(ctx, time.Second); err != nil {
				return err
			}
			continue
		}
		notOpen = 0
		added := 0
		var networkCards []map[string]string
	drain:
		for network != nil {
			select {
			case rows, ok := <-network:
				if !ok {
					network = nil
					break drain
				}
				networkCards = append(networkCards, rows...)
			default:
				break drain
			}
		}
		metadataChanged := false
		for _, card := range snap.Cards {
			for _, key := range []string{"business_name", "cid"} {
				if metadata[key] == "" && card[key] != "" {
					metadata[key] = card[key]
					metadataChanged = true
				}
			}
		}
		s.mu.Lock()
		for _, row := range append(networkCards, snap.Cards...) {
			for key, value := range metadata {
				if row[key] == "" {
					row[key] = value
				}
			}
			id := row["review_id"]
			if id == "" {
				continue
			}
			if idx, ok := seen[id]; ok {
				changed := false
				for k, v := range row {
					if k == "Images" {
						merged := mergeReviewImages(s.reviews.Results[idx][k], v)
						if merged != s.reviews.Results[idx][k] {
							s.reviews.Results[idx][k] = merged
							changed = true
						}
						continue
					}
					if v != "" && (s.reviews.Results[idx][k] == "" || (k == "Description" && len(v) > len(s.reviews.Results[idx][k]))) {
						s.reviews.Results[idx][k] = v
						changed = true
					}
				}
				if changed {
					s.markReviewRowChanged(idx)
				}
				continue
			}
			seen[id] = len(s.reviews.Results)
			s.reviews.Results = append(s.reviews.Results, row)
			s.markReviewRowChanged(len(s.reviews.Results) - 1)
			added++
		}
		if metadataChanged {
			for _, idx := range seen {
				changed := false
				for key, value := range metadata {
					if s.reviews.Results[idx][key] == "" && value != "" {
						s.reviews.Results[idx][key] = value
						changed = true
					}
				}
				if changed {
					s.markReviewRowChanged(idx)
				}
			}
		}
		if added == 0 && !snap.Expanded && idle >= 2 {
			s.reviews.Message = fmt.Sprintf("Waiting for more reviews… %d found for this place.", len(seen))
		} else {
			s.reviews.Message = fmt.Sprintf("Collecting reviews… %d found for this place.", len(seen))
		}
		s.mu.Unlock()
		if added > 0 || snap.Expanded {
			idle = 0
		} else {
			idle++
		}
		// Wait for the last batch to be merged and for the page to settle before
		// trusting a recognized terminal response. Unknown formats and failed or
		// in-flight requests cannot establish completion.
		atEnd, waitingForMore := false, false
		if len(progress) > 0 {
			atEnd, waitingForMore = progress[0].state()
		}
		if atEnd && len(network) == 0 && added == 0 && !snap.Expanded {
			endIdle++
		} else {
			endIdle = 0
		}
		if endIdle >= 3 {
			if snap.Limited {
				s.mu.Lock()
				s.reviews.Limited++
				s.mu.Unlock()
			}
			return nil
		}
		if idle >= maxIdleChecks && !waitingForMore && !atEnd {
			// A quiet page alone does not prove that Google has no more reviews.
			s.mu.Lock()
			s.reviews.Limited++
			s.mu.Unlock()
			return nil
		}
		if idle > maxIdleChecks {
			idle = maxIdleChecks
		}
		if _, err = p.scroll(ctx); err != nil {
			return err
		}
		// Give progressively slower pages more time before retrying a scroll.
		delay := 2 + idle
		if delay > 8 {
			delay = 8
		}
		if err = p.wait(ctx, time.Duration(delay)*time.Second); err != nil {
			return err
		}
	}
}

func mergeReviewImages(existing, incoming string) string {
	var first, next []string
	if json.Unmarshal([]byte(existing), &first) != nil {
		first = nil
	}
	if json.Unmarshal([]byte(incoming), &next) != nil {
		return existing
	}
	seen := make(map[string]bool, len(first)+len(next))
	images := make([]string, 0, len(first)+len(next))
	for _, image := range append(first, next...) {
		if image != "" && !seen[image] {
			seen[image] = true
			images = append(images, image)
		}
	}
	result, _ := json.Marshal(images)
	return string(result)
}
