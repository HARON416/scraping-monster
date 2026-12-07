package ytdownloader

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestDetectQualities(t *testing.T) {
	fakeTools(t, `{"formats":[{"height":720,"vcodec":"avc1"},{"height":1080,"vcodec":"vp9"},{"height":720,"vcodec":"vp9"},{"height":1440,"vcodec":"none"},{"height":0,"vcodec":"avc1"}]}`)
	info, err := DetectQualities(context.Background(), "https://youtube.com/watch?v=one", false)
	if err != nil || !reflect.DeepEqual(info.Heights, []int{1080, 720}) || info.Playlist {
		t.Fatalf("video qualities: %+v, %v", info, err)
	}
	info, err = DetectQualities(context.Background(), "https://youtube.com/watch?v=one&list=two", false)
	if err != nil || !info.Playlist {
		t.Fatalf("playlist: %+v, %v", info, err)
	}
	info, err = DetectQualities(context.Background(), "https://youtube.com/watch?v=one&list=two", true)
	if err != nil || info.Playlist || len(info.Heights) != 2 {
		t.Fatalf("single video: %+v, %v", info, err)
	}
	if _, err = DetectQualities(context.Background(), "https://youtube.com.example.org/watch?v=one", false); err == nil {
		t.Fatal("accepted invalid host")
	}
}

func TestWidescreenQualityTiers(t *testing.T) {
	fakeTools(t, `{"formats":[{"height":1600,"vcodec":"vp9","format_note":"2160p"},{"height":1600,"vcodec":"avc1"},{"height":800,"vcodec":"av01","format_note":"1080p"},{"height":356,"vcodec":"avc1","format_note":"480p"}]}`)
	info, err := DetectQualities(context.Background(), "https://youtu.be/Sv6IwSkIuVQ", false)
	if err != nil || !reflect.DeepEqual(info.Heights, []int{2160, 1080, 480}) {
		t.Fatalf("quality tiers: %+v, %v", info, err)
	}
	args := strings.Join(downloadArgs(config{mode: "video", height: 1080, qualityTier: true}, t.TempDir(), "one"), " ")
	if !strings.Contains(args, "height<=1080][width<=1920") {
		t.Fatalf("quality tier filter: %s", args)
	}
}

func TestRunDetectedSkipsSecondLookup(t *testing.T) {
	dir := fakeTools(t, `{"id":"one","title":"One","formats":[{"height":720,"vcodec":"avc1"}]}`)
	info, err := DetectQualities(context.Background(), "https://youtu.be/one", false)
	if err != nil || info.Video.ID != "one" || info.Video.Title != "One" {
		t.Fatalf("detected metadata: %+v, %v", info, err)
	}
	if err := os.Remove(filepath.Join(dir, "resolve-args")); err != nil {
		t.Fatal(err)
	}
	o := Options{URL: "https://youtu.be/one", Format: "mp4", Quality: "best", Workers: 1, Directory: t.TempDir()}
	var events []Event
	if err := RunDetected(context.Background(), o, info.Video, func(e Event) { events = append(events, e) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "resolve-args")); !os.IsNotExist(err) {
		t.Fatalf("unexpected second metadata lookup: %v", err)
	}
	if len(events) == 0 || events[0].Kind != "resolved" || events[0].Entries[0].Title != "One" {
		t.Fatalf("events: %+v", events)
	}
}

func TestDesktopURLValidation(t *testing.T) {
	o := Options{URL: "https://www.youtube.com/watch?v=one", Format: "mp4", Quality: "1080", Workers: 3, Directory: t.TempDir()}
	for _, value := range []string{"https://youtu.be/one", "https://music.youtube.com/playlist?list=one", "https://www.youtube.com/watch?v=one"} {
		o.URL = value
		if err := Validate(o); err != nil {
			t.Fatalf("%s: %v", value, err)
		}
	}
	for _, value := range []string{"file:///etc/passwd", "https://youtube.com.example.org/watch?v=one", "https://example.org", "https://youtube.com@evil.example", "--help", "youtube.com/watch?v=one"} {
		o.URL = value
		if err := Validate(o); err == nil {
			t.Fatalf("accepted %s", value)
		}
	}
}

func TestProgressAcrossWrites(t *testing.T) {
	var events []Event
	w := &progressWriter{output: io.Discard, id: "one", onEvent: func(e Event) { events = append(events, e) }}
	for _, chunk := range []string{"normal output\nytgo-pro", "gress: 42.", "5%\nytgo-progress:NA%\nytgo-progress:NaN%\nytgo-progress:Inf%\nytgo-progress:120%\nytgo-file:/tmp/My video.mp4\n"} {
		if _, err := w.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	if len(events) != 3 || events[0].Percent != 42.5 || events[1].Percent != 100 || events[2].Path != "/tmp/My video.mp4" {
		t.Fatalf("events: %+v", events)
	}
}

func TestDesktopEventsAndArchive(t *testing.T) {
	fakeTools(t, `{"_type":"playlist","title":"Playlist","entries":[{"id":"one","title":"One"},{"id":"two","title":"Two"}]}`)
	o := Options{URL: "https://youtube.com/playlist?list=test", Format: "mp4", Quality: "1080", Workers: 2, Directory: t.TempDir()}
	var mu sync.Mutex
	var events []Event
	callback := func(e Event) { mu.Lock(); defer mu.Unlock(); events = append(events, e) }
	if err := Run(context.Background(), o, callback); err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 || events[0].Kind != "resolved" || events[0].Folder != filepath.Join(o.Directory, "Playlist") {
		t.Fatalf("events: %+v", events)
	}
	completed := 0
	for _, e := range events {
		if e.Kind == "complete" {
			completed++
		}
	}
	if completed != 2 {
		t.Fatalf("completed %d", completed)
	}
	events = nil
	if err := Run(context.Background(), o, callback); err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[1].Kind != "skipped" || events[2].Kind != "skipped" {
		t.Fatalf("archive events: %+v", events)
	}
	if args := strings.Join(downloadArgs(config{mode: "video", height: 1080}, o.Directory, "one"), " "); !strings.Contains(args, "--progress-template download:ytgo-progress:") {
		t.Fatal("missing progress protocol")
	}
}

func TestRetryUsesResolvedFolderAndSelectedEntries(t *testing.T) {
	// Metadata intentionally contains another video: retry must never resolve it.
	fakeTools(t, `{"_type":"playlist","title":"Wrong nested folder","entries":[{"id":"unexpected","title":"Unexpected"}]}`)
	o := Options{URL: "https://youtube.com/playlist?list=test", Format: "mp4", Quality: "1080", Workers: 2, Directory: t.TempDir()}
	var mu sync.Mutex
	var events []Event
	callback := func(e Event) { mu.Lock(); defer mu.Unlock(); events = append(events, e) }
	if err := Retry(context.Background(), o, []Selection{{ID: "failed", Title: "Failed video"}}, callback); err != nil {
		t.Fatal(err)
	}
	if events[0].Folder != o.Directory || len(events[0].Entries) != 1 || events[0].Entries[0].ID != "failed" {
		t.Fatalf("retry resolved again: %+v", events)
	}
	for _, e := range events {
		if e.ID != "" && e.ID != "failed" {
			t.Fatalf("unselected download: %+v", e)
		}
	}
	events = nil
	if err := Retry(context.Background(), o, []Selection{{ID: "failed", Title: "Failed video"}}, callback); err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[1].Kind != "skipped" {
		t.Fatalf("retry ignored archive: %+v", events)
	}
	if err := Retry(context.Background(), o, nil, callback); err == nil {
		t.Fatal("empty selection accepted")
	}
}
