package ytdownloader

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// One gate is shared by metadata extraction and every download worker. Only
// transport failures start a probe; HTTP refusals and unavailable videos keep
// their bounded retry budget. Existing yt-dlp processes may recover themselves.
type connectionGate struct {
	mu         sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	probe      func(context.Context) error
	delay      time.Duration
	onEvent    func(Event)
	done       chan struct{}
	offline    bool
	generation uint64
}

func newConnectionGate(ctx context.Context, probe func(context.Context) error, delay time.Duration, onEvent func(Event)) *connectionGate {
	ctx, cancel := context.WithCancel(ctx)
	if probe == nil {
		probe = probeYouTube
	}
	if delay <= 0 {
		delay = 5 * time.Second
	}
	return &connectionGate{ctx: ctx, cancel: cancel, probe: probe, delay: delay, onEvent: onEvent}
}

func probeYouTube(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://www.youtube.com/", nil)
	if err != nil {
		return err
	}
	// A fresh transport prevents a cached keep-alive connection from masking a
	// DNS outage. Any HTTP response proves reachability, including 403 or 429.
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	response.Body.Close()
	return nil
}

// Report never blocks a process-output writer on network access.
func (g *connectionGate) Report() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.done != nil || g.ctx.Err() != nil {
		return
	}
	g.done = make(chan struct{})
	go g.monitor(g.done)
}

func (g *connectionGate) monitor(done chan struct{}) {
	for {
		err := g.probe(g.ctx)
		g.mu.Lock()
		if err == nil || g.ctx.Err() != nil {
			if g.offline && g.ctx.Err() == nil && g.onEvent != nil {
				g.onEvent(Event{Kind: "online"})
			}
			g.offline = false
			g.done = nil
			close(done)
			g.mu.Unlock()
			return
		}
		if !g.offline {
			g.offline = true
			g.generation++
			if g.onEvent != nil {
				g.onEvent(Event{Kind: "offline"})
			}
		}
		g.mu.Unlock()
		if waitDelay(g.ctx, g.delay) != nil {
			// Run the cleanup branch without announcing a reconnection.
			g.mu.Lock()
			g.offline = false
			g.done = nil
			close(done)
			g.mu.Unlock()
			return
		}
	}
}

func (g *connectionGate) Generation() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.generation
}

func (g *connectionGate) Wait(ctx context.Context, waiting func()) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		g.mu.Lock()
		done, offline := g.done, g.offline
		g.mu.Unlock()
		if done == nil {
			return nil
		}
		if offline && waiting != nil {
			waiting()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-g.ctx.Done():
			return g.ctx.Err()
		case <-done:
		}
	}
}

func (g *connectionGate) Close() {
	g.cancel()
	g.mu.Lock()
	done := g.done
	g.mu.Unlock()
	if done != nil {
		<-done
	}
}

func waitDelay(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func isConnectionError(message string) bool {
	// A final permanent error overrides earlier retry warnings in the tail.
	lines := strings.Split(strings.ToLower(message), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if index := strings.Index(lines[i], "error:"); index >= 0 {
			message = lines[i][index:]
			break
		}
	}
	message = strings.ToLower(message)
	for _, fragment := range []string{"failed to resolve", "name or service not known", "temporary failure in name resolution", "getaddrinfo failed", "nodename nor servname", "network is unreachable", "network is down", "no route to host", "connection reset", "connection aborted", "connection refused", "remote end closed connection", "timed out", "read timeout", "unable to connect", "connection broken"} {
		if strings.Contains(message, fragment) {
			return true
		}
	}
	return false
}

type retryHooks struct {
	Attempt func(int)
	Retry   func(int, error)
	Waiting func()
}

func retryOperation(ctx context.Context, c config, hooks retryHooks, operation func() error) error {
	for attempt := 1; attempt <= c.attempts; {
		if err := c.connection.Wait(ctx, hooks.Waiting); err != nil {
			return err
		}
		generation := c.connection.Generation()
		if hooks.Attempt != nil {
			hooks.Attempt(attempt)
		}
		err := operation()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil {
			return nil
		}
		if isConnectionError(err.Error()) {
			c.connection.Report()
			if waitErr := c.connection.Wait(ctx, hooks.Waiting); waitErr != nil {
				return waitErr
			}
			// Failed operations spanning a confirmed outage keep their attempt.
			// A healthy probe leaves ordinary transient errors bounded.
			if c.connection.Generation() != generation {
				continue
			}
		}
		if attempt == c.attempts {
			return err
		}
		if hooks.Retry != nil {
			hooks.Retry(attempt, err)
		}
		if err := waitDelay(ctx, c.retryDelay*time.Duration(attempt)); err != nil {
			return err
		}
		attempt++
	}
	return errors.New("no download attempts configured")
}

func errorSummary(err error) string {
	message := strings.ToLower(err.Error())
	if isConnectionError(message) {
		return "The connection was interrupted. Retry when YouTube is reachable."
	}
	for _, problem := range []struct{ match, summary string }{
		{"private video", "This video is private."},
		{"video unavailable", "This video is unavailable or has been removed."},
		{"sign in", "YouTube requires sign-in for this video."},
		{"http error 429", "YouTube is limiting downloads. Wait a while, then retry."},
		{"http error 403", "YouTube refused the download. Wait a while, then retry."},
		{"no space left", "There is not enough free space in the download folder."},
		{"permission denied", "The download folder could not be written. Choose another folder."},
		{"ffmpeg", "Audio or video conversion failed. Check FFmpeg and retry."},
	} {
		if strings.Contains(message, problem.match) {
			return problem.summary
		}
	}
	return "This video could not be downloaded. Retry it or view the technical details."
}
