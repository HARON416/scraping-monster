package ytdownloader

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestConnectionErrorClassification(t *testing.T) {
	for _, message := range []string{
		"WARNING: Failed to resolve 'www.youtube.com' ([Errno -2] Name or service not known)",
		"ERROR: [youtube] Unable to download webpage: network is unreachable",
		"ERROR: connection reset by peer", "ERROR: The read operation timed out",
	} {
		if !isConnectionError(message) {
			t.Fatalf("missed transport error: %s", message)
		}
	}
	for _, message := range []string{
		"ERROR: Video unavailable", "ERROR: Private video", "ERROR: HTTP Error 403: Forbidden",
		"ERROR: HTTP Error 429: Too Many Requests", "ERROR: ffmpeg conversion failed", "No space left on device",
		"WARNING: request timed out; retrying\nERROR: Video unavailable",
	} {
		if isConnectionError(message) {
			t.Fatalf("misclassified permanent or HTTP error: %s", message)
		}
	}
}

func TestSharedConnectionGateAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var calls atomic.Int32
	results := make(chan error)
	events := make(chan string, 4)
	gate := newConnectionGate(ctx, func(ctx context.Context) error {
		calls.Add(1)
		select {
		case result := <-results:
			return result
		case <-ctx.Done():
			return ctx.Err()
		}
	}, time.Millisecond, func(e Event) { events <- e.Kind })
	defer gate.Close()
	for i := 0; i < 20; i++ {
		gate.Report()
	}
	select {
	case results <- errors.New("offline"):
	case <-ctx.Done():
		t.Fatal("probe did not start")
	}
	select {
	case event := <-events:
		if event != "offline" {
			t.Fatal(event)
		}
	case <-ctx.Done():
		t.Fatal("no offline event")
	}
	if gate.Generation() != 1 {
		t.Fatal("outage was not tracked")
	}
	// A single canceled waiter must not cancel the shared recovery monitor.
	waitCtx, stopWait := context.WithCancel(ctx)
	stopWait()
	if err := gate.Wait(waitCtx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait cancellation: %v", err)
	}
	resumed := make(chan error, 3)
	for i := 0; i < 3; i++ {
		go func() { resumed <- gate.Wait(ctx, nil) }()
	}
	select {
	case err := <-resumed:
		t.Fatalf("resumed while offline: %v", err)
	default:
	}
	for i := 0; i < 20; i++ {
		gate.Report()
	}
	select {
	case results <- nil:
	case <-ctx.Done():
		t.Fatal("recovery probe did not start")
	}
	for i := 0; i < 3; i++ {
		select {
		case err := <-resumed:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("worker did not resume")
		}
	}
	select {
	case event := <-events:
		if event != "online" {
			t.Fatal(event)
		}
	case <-ctx.Done():
		t.Fatal("no online event")
	}
	if calls.Load() != 2 {
		t.Fatalf("workers duplicated connectivity probes: %d", calls.Load())
	}
}

func TestOutageDoesNotSpendLastAttempt(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var probes atomic.Int32
	gate := newConnectionGate(ctx, func(context.Context) error {
		if probes.Add(1) == 1 {
			return errors.New("offline")
		}
		return nil
	}, time.Millisecond, nil)
	defer gate.Close()
	var attempts []int
	operations := 0
	c := config{attempts: 1, connection: gate}
	err := retryOperation(ctx, c, retryHooks{Attempt: func(attempt int) { attempts = append(attempts, attempt) }}, func() error {
		operations++
		if operations == 1 {
			return errors.New("ERROR: Failed to resolve www.youtube.com")
		}
		return nil
	})
	if err != nil || !reflect.DeepEqual(attempts, []int{1, 1}) {
		t.Fatalf("spent outage attempt: %v %+v", err, attempts)
	}
}

func TestOnlineTransportFailureRemainsBounded(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	gate := newConnectionGate(ctx, func(context.Context) error { return nil }, time.Millisecond, nil)
	defer gate.Close()
	calls := 0
	err := retryOperation(ctx, config{attempts: 2, connection: gate}, retryHooks{}, func() error {
		calls++
		return errors.New("ERROR: CDN connection timed out")
	})
	if err == nil || calls != 2 {
		t.Fatalf("healthy-connection failure retried indefinitely: %v %d", err, calls)
	}
}

func TestPermanentErrorDoesNotProbe(t *testing.T) {
	gate := newConnectionGate(context.Background(), func(context.Context) error { t.Error("permanent error triggered network probe"); return nil }, time.Millisecond, nil)
	defer gate.Close()
	calls := 0
	err := retryOperation(context.Background(), config{attempts: 2, connection: gate}, retryHooks{}, func() error {
		calls++
		return errors.New("WARNING: read timed out\nERROR: Private video")
	})
	if err == nil || calls != 2 {
		t.Fatalf("permanent error: %v %d", err, calls)
	}
}

func TestOutageRecoveryWithRealProcessAndArchive(t *testing.T) {
	tools := fakeTools(t, `{"id":"one","title":"One"}`)
	script := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--version" ]; then echo test-version; exit 0; fi
  if [ "$arg" = "--dump-single-json" ]; then cat "$YTGO_TEST_DIR/metadata.json"; exit 0; fi
done
if [ ! -f "$YTGO_TEST_DIR/interrupted" ]; then
  touch "$YTGO_TEST_DIR/interrupted"
  echo 'ytgo-progress:79%'
  echo "ERROR: Failed to resolve 'www.youtube.com' ([Errno -2] Name or service not known)" >&2
  exit 1
fi
echo 'ytgo-progress:100%'
echo 'ytgo-file:/tmp/One.mp4'
`
	if err := os.WriteFile(filepath.Join(tools, "yt-dlp"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	c := testConfig(t)
	c.attempts = 1
	c.reconnectDelay = time.Millisecond
	var probes atomic.Int32
	c.probeConnection = func(context.Context) error {
		if probes.Add(1) == 1 {
			return errors.New("DNS unavailable")
		}
		return nil
	}
	var mu sync.Mutex
	var events []Event
	c.onEvent = func(e Event) { mu.Lock(); defer mu.Unlock(); events = append(events, e) }
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := run(ctx, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	var attempts []int
	for _, e := range events {
		kinds[e.Kind]++
		if e.Kind == "downloading" {
			attempts = append(attempts, e.Attempt)
		}
	}
	if kinds["failed"] != 0 || kinds["offline"] != 1 || kinds["online"] != 1 || kinds["complete"] != 1 || !reflect.DeepEqual(attempts, []int{1, 1}) {
		t.Fatalf("events: %+v", events)
	}
	archive, err := os.ReadFile(filepath.Join(c.outDir, ".ytgo-archive.txt"))
	if err != nil || !strings.Contains(string(archive), archiveKey(c, "one")) {
		t.Fatalf("recovered download not archived: %s %v", archive, err)
	}
}

func TestProcessOutputDetectsOutageBeforeExit(t *testing.T) {
	var detected bool
	w := &progressWriter{output: &bytes.Buffer{}, onNetworkError: func() { detected = true }}
	if _, err := w.Write([]byte("WARNING: Failed to resolve www.youtube.com\n")); err != nil || !detected {
		t.Fatalf("no live outage signal: %v", err)
	}
}

func TestStopWhileOffline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	offline := make(chan struct{}, 1)
	gate := newConnectionGate(ctx, func(context.Context) error { return errors.New("offline") }, time.Hour,
		func(e Event) {
			if e.Kind == "offline" {
				offline <- struct{}{}
			}
		})
	defer gate.Close()
	finished := make(chan error, 1)
	go func() {
		finished <- retryOperation(ctx, config{attempts: 1, connection: gate}, retryHooks{}, func() error {
			return errors.New("ERROR: Failed to resolve www.youtube.com")
		})
	}()
	select {
	case <-offline:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("no offline state")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Stop did not interrupt the connection wait")
	}
}

func TestPlaylistResolutionRecoversFromOutage(t *testing.T) {
	tools := fakeTools(t, `{"id":"one","title":"One"}`)
	script := `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--version" ]; then echo test-version; exit 0; fi
  if [ "$arg" = "--dump-single-json" ]; then
    if [ ! -f "$YTGO_TEST_DIR/reconnected" ]; then
      touch "$YTGO_TEST_DIR/reconnected"
      echo "ERROR: Failed to resolve www.youtube.com" >&2
      exit 1
    fi
    cat "$YTGO_TEST_DIR/metadata.json"
    exit 0
  fi
done
echo 'ytgo-progress:100%'
`
	if err := os.WriteFile(filepath.Join(tools, "yt-dlp"), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	c := testConfig(t)
	c.attempts = 1
	c.reconnectDelay = time.Millisecond
	var probes atomic.Int32
	c.probeConnection = func(context.Context) error {
		if probes.Add(1) == 1 {
			return errors.New("offline")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := run(ctx, c, &bytes.Buffer{}); err != nil {
		t.Fatalf("metadata did not recover: %v", err)
	}
}
