package ytdownloader

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Options exposes the original ytgo worker pool to the desktop application.
type Options struct {
	URL       string `json:"url"`
	Format    string `json:"format"`
	Quality   string `json:"quality"`
	Workers   int    `json:"workers"`
	Single    bool   `json:"single"`
	Directory string `json:"directory"`
}

type Event struct {
	Kind    string
	ID      string
	Title   string
	Folder  string
	Entries []entry
	Attempt int
	Percent float64
	Path    string
	Message string
	Details string
}

func emit(c config, event Event) {
	if c.onEvent != nil {
		c.onEvent(event)
	}
}

func Validate(o Options) error {
	_, err := youtubeURL(o.URL)
	if err != nil {
		return err
	}
	if o.Format != "mp4" && o.Format != "mp3" {
		return fmt.Errorf("Choose MP4 video or MP3 audio.")
	}
	if o.Quality != "best" {
		n, err := strconv.Atoi(o.Quality)
		if err != nil || n < 1 {
			return fmt.Errorf("Choose a video quality.")
		}
	}
	if o.Workers < 1 || o.Workers > 10 {
		return fmt.Errorf("Choose between 1 and 10 concurrent downloads.")
	}
	if strings.TrimSpace(o.Directory) == "" {
		return fmt.Errorf("Choose a download folder.")
	}
	return nil
}

func youtubeURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, fmt.Errorf("Enter a YouTube video or playlist URL.")
	}
	host := strings.ToLower(u.Hostname())
	if host != "youtube.com" && !strings.HasSuffix(host, ".youtube.com") && host != "youtu.be" {
		return nil, fmt.Errorf("Enter a URL from youtube.com or youtu.be.")
	}
	return u, nil
}

type QualityInfo struct {
	Playlist bool      `json:"playlist"`
	Heights  []int     `json:"heights"`
	Video    Selection `json:"-"`
}

var qualityNote = regexp.MustCompile(`^(\d+)p(?:\D|$)`)

// DetectQualities inspects a single video without downloading its media.
func DetectQualities(ctx context.Context, raw string, single bool) (QualityInfo, error) {
	u, err := youtubeURL(raw)
	if err != nil {
		return QualityInfo{}, err
	}
	if u.Query().Get("list") != "" && !single {
		return QualityInfo{Playlist: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "yt-dlp", "--ignore-config", "--socket-timeout", "10", "--retries", "0", "--dump-single-json", "--no-playlist", "--", strings.TrimSpace(raw))
	configureDownloadProcess(cmd)
	out, err := cmd.Output()
	if err != nil {
		return QualityInfo{}, fmt.Errorf("Could not detect video qualities.")
	}
	var info struct {
		ID      string `json:"id"`
		Title   string `json:"title"`
		Formats []struct {
			Height int    `json:"height"`
			Vcodec string `json:"vcodec"`
			Note   string `json:"format_note"`
		} `json:"formats"`
	}
	if err := json.Unmarshal(out, &info); err != nil {
		return QualityInfo{}, fmt.Errorf("Could not read video qualities.")
	}
	seen := map[int]bool{}
	tiers := map[int]int{}
	for _, f := range info.Formats {
		if match := qualityNote.FindStringSubmatch(f.Note); match != nil && f.Height > 0 && f.Vcodec != "none" && f.Vcodec != "" {
			if tier, err := strconv.Atoi(match[1]); err == nil && tier > 0 {
				tiers[f.Height] = tier
			}
		}
	}
	for _, f := range info.Formats {
		if f.Height > 0 && f.Vcodec != "none" && f.Vcodec != "" {
			height := f.Height
			if tier := tiers[height]; tier > 0 {
				height = tier
			}
			seen[height] = true
		}
	}
	heights := make([]int, 0, len(seen))
	for height := range seen {
		heights = append(heights, height)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(heights)))
	if len(heights) == 0 {
		return QualityInfo{}, fmt.Errorf("No video qualities found.")
	}
	return QualityInfo{Heights: heights, Video: Selection{ID: info.ID, Title: info.Title}}, nil
}

// Selection identifies a previously resolved video for targeted recovery.
type Selection struct{ ID, Title string }

func Run(ctx context.Context, o Options, onEvent func(Event)) error {
	return runSelection(ctx, o, nil, onEvent)
}

// RunDetected reuses metadata already fetched for a single video.
func RunDetected(ctx context.Context, o Options, video Selection, onEvent func(Event)) error {
	if video.ID == "" || video.Title == "" {
		return Run(ctx, o, onEvent)
	}
	return runSelection(ctx, o, []entry{{ID: video.ID, Title: video.Title}}, onEvent)
}

// Retry downloads only the supplied entries into the already resolved folder.
func Retry(ctx context.Context, o Options, selected []Selection, onEvent func(Event)) error {
	if len(selected) == 0 {
		return fmt.Errorf("There are no failed downloads to retry.")
	}
	entries := make([]entry, 0, len(selected))
	for _, item := range selected {
		entries = append(entries, entry{ID: item.ID, Title: item.Title})
	}
	return runSelection(ctx, o, entries, onEvent)
}

func runSelection(ctx context.Context, o Options, selected []entry, onEvent func(Event)) error {
	if err := Validate(o); err != nil {
		return err
	}
	dir, err := filepath.Abs(expandHome(o.Directory))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("Create download folder: %w", err)
	}
	height := 0
	if o.Quality != "best" {
		height, _ = strconv.Atoi(o.Quality)
	}
	mode := "video"
	if o.Format == "mp3" {
		mode = "audio"
	}
	// Dependency updates stay explicit in the source CLI; never run sudo or
	// silently replace installed tools from a desktop download action.
	c := config{selected: selected, mode: mode, outDir: dir, url: strings.TrimSpace(o.URL), workers: o.Workers,
		height: height, qualityTier: true, single: o.Single, attempts: 5, retryDelay: 5 * time.Second,
		socketTimeout: 60, networkRetries: "3", fragmentRetries: "3", updates: "off", onEvent: onEvent}
	return run(ctx, c, io.Discard)
}

// yt-dlp may split a progress line across writes, and stdout/stderr can race.
type progressWriter struct {
	mu             sync.Mutex
	output         io.Writer
	onEvent        func(Event)
	onNetworkError func()
	id             string
	pending        string
}

func (w *progressWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.output.Write(p)
	w.pending += string(p)
	for {
		line, rest, ok := strings.Cut(w.pending, "\n")
		if !ok {
			break
		}
		w.pending = rest
		line = strings.TrimSpace(line)
		if w.onNetworkError != nil && isConnectionError(line) {
			w.onNetworkError()
		}
		if value, ok := strings.CutPrefix(line, "ytgo-progress:"); ok {
			percent, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(value, "%")), 64)
			if w.onEvent != nil && err == nil && !math.IsNaN(percent) && !math.IsInf(percent, 0) {
				w.onEvent(Event{Kind: "progress", ID: w.id, Percent: math.Max(0, math.Min(100, percent))})
			}
		} else if path, ok := strings.CutPrefix(line, "ytgo-file:"); ok && w.onEvent != nil {
			w.onEvent(Event{Kind: "file", ID: w.id, Path: path})
		}
	}
	if len(w.pending) > 16384 {
		w.pending = w.pending[len(w.pending)-16384:]
	}
	return n, err
}
