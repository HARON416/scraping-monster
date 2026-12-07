//go:build desktop

package main

import (
	"mapscraper/internal/ytdownloader"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestYouTubeServiceLifecycle(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	tools := t.TempDir()
	for name, content := range map[string]string{
		"ffmpeg": "#!/bin/sh\necho ffmpeg-test\n",
		"deno":   "#!/bin/sh\necho deno-test\n",
		"yt-dlp": `#!/bin/sh
for arg in "$@"; do
  if [ "$arg" = "--version" ]; then echo yt-dlp-test; exit 0; fi
  if [ "$arg" = "--dump-single-json" ]; then echo '{"id":"one","title":"A video"}'; exit 0; fi
done
echo 'ytgo-progress:50%'
sleep 30
`,
	} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	s := &YouTubeService{}
	initial := s.Status()
	if initial.Phase != "idle" || initial.Options.Workers != 3 || initial.Items == nil {
		t.Fatalf("initial %+v", initial)
	}
	o := ytdownloader.Options{URL: "https://youtube.com/watch?v=one", Format: "mp4", Quality: "1080", Workers: 2, Directory: t.TempDir()}
	if err := s.Start(o); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.ServiceShutdown() })
	if err := s.Start(o); err == nil {
		t.Fatal("concurrent run accepted")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		state := s.Status()
		if len(state.Items) == 1 && state.Items[0].Percent == 50 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no progress: %+v", state)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Status owns its slice: callers must not mutate the running queue.
	snapshot := s.Status()
	snapshot.Items[0].State = "corrupted"
	if s.Status().Items[0].State == "corrupted" {
		t.Fatal("mutable status snapshot")
	}
	s.Stop()
	finished := make(chan struct{})
	go func() { _ = s.ServiceShutdown(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown did not cancel downloader and its children")
	}
	state := s.Status()
	if state.Running || state.Phase != "stopped" || state.Items[0].State != "stopped" {
		t.Fatalf("stopped: %+v", state)
	}
}

func TestDownloadHistorySurvivesRestart(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	started := time.Now().Add(-time.Minute).UTC()
	s := &YouTubeService{historyID: "run-one", started: started, status: youtubeStatus{Running: true, Phase: "downloading", Items: []videoDownload{{ID: "one", Title: "One", State: "complete", Path: "/tmp/one.mp4"}, {ID: "two", State: "downloading"}}}}
	s.saveHistoryLocked()
	if s.status.HistoryError != "" {
		t.Fatal(s.status.HistoryError)
	}
	restarted := &YouTubeService{}
	records, err := restarted.History()
	if err != nil || len(records) != 1 || records[0].Status.Items[0].Path != "/tmp/one.mp4" || records[0].Status.Items[1].State != "stopped" {
		t.Fatalf("restored history: %+v, %v", records, err)
	}
	s.status.Running = false
	s.status.Items[1].State = "failed"
	s.saveHistoryLocked()
	records, err = restarted.History()
	if err != nil || len(records) != 1 || records[0].Status.Items[1].State != "failed" {
		t.Fatalf("updated history: %+v, %v", records, err)
	}
}

func TestHistoryIncludesFinishedItemsFromActiveRun(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s := &YouTubeService{historyID: "active", started: time.Now(), status: youtubeStatus{Running: true, Items: []videoDownload{{ID: "done", State: "complete"}, {ID: "pending", State: "downloading"}}}}
	s.saveHistoryLocked()
	records, err := s.History()
	if err != nil || len(records) != 1 || len(records[0].Status.Items) != 1 || records[0].Status.Items[0].ID != "done" {
		t.Fatalf("active history: %+v, %v", records, err)
	}
	s.status.Running = false
	s.saveHistoryLocked()
	records, err = s.History()
	if err != nil || len(records) != 1 || len(records[0].Status.Items) != 2 {
		t.Fatalf("finished history: %+v, %v", records, err)
	}
}

func TestYouTubeConnectionStatesPreserveProgress(t *testing.T) {
	s := &YouTubeService{status: youtubeStatus{Running: true, Phase: "downloading", Items: []videoDownload{
		{ID: "one", State: "downloading", Percent: 79, Attempt: 1},
		{ID: "two", State: "queued"},
		{ID: "three", State: "complete", Percent: 100},
	}}}
	s.event(ytdownloader.Event{Kind: "offline"})
	state := s.Status()
	if !state.WaitingForConnection || state.Phase != "waiting" || state.Items[0].State != "waiting" || state.Items[0].Percent != 79 || state.Items[1].State != "queued" || state.Items[2].State != "complete" {
		t.Fatalf("offline: %+v", state)
	}
	s.event(ytdownloader.Event{Kind: "online"})
	s.event(ytdownloader.Event{Kind: "downloading", ID: "one", Attempt: 1})
	state = s.Status()
	if state.WaitingForConnection || state.Phase != "downloading" || state.Items[0].Percent != 79 || state.Items[0].Attempt != 1 {
		t.Fatalf("resumed: %+v", state)
	}
	s.event(ytdownloader.Event{Kind: "failed", ID: "one", Message: "This video is private.", Details: "ERROR: Private video"})
	state = s.Status()
	if state.Items[0].Message != "This video is private." || state.Items[0].Details != "ERROR: Private video" {
		t.Fatalf("failure summary: %+v", state.Items[0])
	}
}

func TestYouTubeRetryPreservesSavedRows(t *testing.T) {
	tools := t.TempDir()
	for name, content := range map[string]string{
		"ffmpeg": "#!/bin/sh\necho test\n", "deno": "#!/bin/sh\necho test\n",
		"yt-dlp": `#!/bin/sh
for arg in "$@"; do
 if [ "$arg" = "--version" ]; then echo test; exit 0; fi
 if [ "$arg" = "--dump-single-json" ]; then exit 42; fi
done
echo 'ytgo-progress:100%'
`,
	} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte(content), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := t.TempDir()
	saved := videoDownload{ID: "saved", Title: "Saved", State: "complete", Percent: 100, Path: filepath.Join(dir, "Saved.mp4"), Attempt: 2}
	s := &YouTubeService{status: youtubeStatus{Phase: "error", Directory: dir, Options: ytdownloader.Options{URL: "https://youtube.com/playlist?list=test", Format: "mp4", Quality: "best", Workers: 2, Directory: "/unused/base"}, Items: []videoDownload{saved, {ID: "failed", Title: "Failed", State: "failed", Message: "old failure"}}}}
	if err := s.RetryFailed(); err != nil {
		t.Fatal(err)
	}
	if err := s.RetryFailed(); err == nil {
		t.Fatal("concurrent retry accepted")
	}
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retry did not finish")
	}
	status := s.Status()
	if status.Running || status.Phase != "complete" || len(status.Items) != 2 || status.Items[0] != saved || status.Items[1].State != "complete" || status.Directory != dir {
		t.Fatalf("retry: %+v", status)
	}
	if err := s.RetryFailed(); err == nil {
		t.Fatal("retry without failures accepted")
	}
}

func TestYouTubeOutputActions(t *testing.T) {
	tools, dir := t.TempDir(), t.TempDir()
	log := filepath.Join(tools, "opened")
	for _, name := range []string{"xdg-open", "dbus-send"} {
		if err := os.WriteFile(filepath.Join(tools, name), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$OUTPUT_LOG\"\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OUTPUT_LOG", log)
	path := filepath.Join(dir, "A video with spaces.mp4")
	if err := os.WriteFile(path, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &YouTubeService{status: youtubeStatus{Phase: "complete", Directory: dir, Items: []videoDownload{{ID: "one", State: "complete", Path: path}, {ID: "failed", State: "failed", Path: path}}}}
	if err := s.OpenOutput("one", false); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenOutput("one", true); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenFolder(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(log)
	if !strings.Contains(string(before), path) || !strings.Contains(string(before), "ShowItems") || !strings.Contains(string(before), "A%20video%20with%20spaces.mp4") {
		t.Fatalf("launcher arguments: %s", before)
	}
	for _, id := range []string{"missing", "failed"} {
		if err := s.OpenOutput(id, false); err == nil {
			t.Fatalf("opened %s", id)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.OpenOutput("one", false); err == nil {
		t.Fatal("opened missing file")
	}
	after, _ := os.ReadFile(log)
	if string(before) != string(after) {
		t.Fatal("invalid output launched")
	}
}
