//go:build desktop

package main

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"mapscraper/internal/ytdownloader"
)

type videoDownload struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	State   string  `json:"state"`
	Percent float64 `json:"percent"`
	Attempt int     `json:"attempt"`
	Path    string  `json:"path"`
	Message string  `json:"message"`
	Details string  `json:"details,omitempty"`
}

type youtubeStatus struct {
	Running              bool                 `json:"running"`
	Phase                string               `json:"phase"`
	Message              string               `json:"message"`
	Directory            string               `json:"directory"`
	Elapsed              string               `json:"elapsed"`
	Items                []videoDownload      `json:"items"`
	Options              ytdownloader.Options `json:"options"`
	WaitingForConnection bool                 `json:"waitingForConnection"`
	HistoryError         string               `json:"historyError,omitempty"`
}

// YouTubeService has an independent pool, so switching research tools does not
// interrupt a download. All event callbacks are synchronized before UI polling.
type YouTubeService struct {
	mu             sync.Mutex
	status         youtubeStatus
	cancel         context.CancelFunc
	done           chan struct{}
	started        time.Time
	qualityURL     string
	qualitySingle  bool
	qualityVideo   ytdownloader.Selection
	qualityAt      time.Time
	qualityRequest uint64
	historyID      string
}

func defaultDownloadDirectory() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Downloads", "Mapscout")
}

func (s *YouTubeService) Status() youtubeStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.status
	if result.Phase == "" {
		result.Phase = "idle"
		result.Directory = defaultDownloadDirectory()
		result.Options = ytdownloader.Options{Format: "mp4", Quality: "1080", Workers: 3, Directory: result.Directory}
	}
	result.Items = append([]videoDownload{}, s.status.Items...)
	if result.Running {
		result.Elapsed = time.Since(s.started).Round(time.Second).String()
	}
	return result
}

func (s *YouTubeService) ChooseDirectory() (string, error) {
	return application.Get().Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
		SetTitle("Choose download folder").SetButtonText("Choose folder").PromptForSingleSelection()
}

func (s *YouTubeService) DetectQualities(url string, single bool) (ytdownloader.QualityInfo, error) {
	s.mu.Lock()
	s.qualityRequest++
	request := s.qualityRequest
	s.mu.Unlock()
	info, err := ytdownloader.DetectQualities(context.Background(), url, single)
	s.mu.Lock()
	if request == s.qualityRequest {
		s.qualityVideo = ytdownloader.Selection{}
		if err == nil && !info.Playlist && info.Video.ID != "" && info.Video.Title != "" {
			s.qualityURL, s.qualitySingle, s.qualityVideo, s.qualityAt = strings.TrimSpace(url), single, info.Video, time.Now()
		}
	}
	s.mu.Unlock()
	return info, err
}

func (s *YouTubeService) Start(o ytdownloader.Options) error {
	if err := ytdownloader.Validate(o); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return fmt.Errorf("A download is already running. Stop it before starting another.")
	}
	id, err := newHistoryID()
	if err != nil {
		return fmt.Errorf("Could not create download history: %w", err)
	}
	started := time.Now()
	initial := youtubeStatus{Running: true, Phase: "resolving", Message: "Reading video and playlist details…", Directory: o.Directory, Options: o, Items: []videoDownload{}}
	if err := saveHistory(downloadHistory{ID: id, Started: started, Status: initial}); err != nil {
		return fmt.Errorf("Could not save download history: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	s.started = started
	s.historyID = id
	s.status = initial
	var video ytdownloader.Selection
	if s.qualityURL == strings.TrimSpace(o.URL) && s.qualitySingle == o.Single && time.Since(s.qualityAt) < 10*time.Minute {
		video = s.qualityVideo
	}
	go s.runDetected(ctx, o, s.done, video)
	return nil
}

func (s *YouTubeService) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.status.Message = "Stopping downloads…"
		s.cancel()
	}
}

func (s *YouTubeService) ServiceShutdown() error {
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	done := s.done
	s.mu.Unlock()
	if done != nil {
		<-done
	}
	return nil
}

func (s *YouTubeService) event(e ytdownloader.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Kind == "resolved" || e.Kind == "complete" || e.Kind == "failed" || e.Kind == "skipped" || e.Kind == "file" {
		defer s.saveHistoryLocked()
	}
	if e.Kind == "offline" {
		s.status.WaitingForConnection = true
		s.status.Phase = "waiting"
		s.status.Message = "Connection interrupted. Waiting for YouTube to become reachable; downloads will resume automatically."
		for i := range s.status.Items {
			item := &s.status.Items[i]
			if item.State == "downloading" || item.State == "retrying" {
				item.State = "waiting"
			}
		}
		return
	}
	if e.Kind == "online" {
		s.status.WaitingForConnection = false
		s.status.Phase, s.status.Message = "resolving", "Connection restored. Reading video and playlist details…"
		if len(s.status.Items) > 0 {
			s.status.Phase, s.status.Message = "downloading", "Connection restored. Downloads are resuming automatically."
		}
		for i := range s.status.Items {
			if s.status.Items[i].State == "waiting" {
				s.status.Items[i].State = "retrying"
			}
		}
		return
	}
	if e.Kind == "resolving_retry" {
		if !s.status.WaitingForConnection {
			s.status.Message = e.Message
		}
		return
	}
	if e.Kind == "resolved" {
		s.status.Directory = e.Folder
		if !s.status.WaitingForConnection {
			s.status.Phase = "downloading"
			s.status.Message = "Downloading videos. You can switch tools while downloads continue."
		}
		for _, item := range e.Entries {
			exists := false
			for _, current := range s.status.Items {
				if current.ID == item.ID {
					exists = true
					break
				}
			}
			if exists {
				continue
			}
			s.status.Items = append(s.status.Items, videoDownload{ID: item.ID, Title: item.Title, State: "queued"})
		}
		return
	}
	for i := range s.status.Items {
		item := &s.status.Items[i]
		if item.ID != e.ID {
			continue
		}
		switch e.Kind {
		case "progress":
			item.Percent = e.Percent
			if (item.State == "waiting" || item.State == "retrying") && !s.status.WaitingForConnection {
				item.State = "downloading"
			}
		case "file":
			item.Path = e.Path
		default:
			item.State = e.Kind
			item.Message = e.Message
			item.Details = e.Details
			if e.Attempt > 0 {
				item.Attempt = e.Attempt
			}
			if e.Kind == "complete" || e.Kind == "skipped" {
				item.Percent = 100
			}
		}
		return
	}
}

func (s *YouTubeService) saveHistoryLocked() {
	if s.historyID == "" {
		return
	}
	if err := saveHistory(downloadHistory{ID: s.historyID, Started: s.started, Status: s.status}); err != nil {
		s.status.HistoryError = "Could not save download history: " + err.Error()
	} else {
		s.status.HistoryError = ""
	}
}

func (s *YouTubeService) History() ([]downloadHistory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	records, err := readHistory()
	if err != nil {
		return nil, err
	}
	result := make([]downloadHistory, 0, len(records))
	for _, record := range records {
		if record.ID == s.historyID && s.status.Running {
			items := make([]videoDownload, 0, len(s.status.Items))
			for _, item := range s.status.Items {
				if item.State == "complete" || item.State == "skipped" || item.State == "failed" || item.State == "stopped" {
					items = append(items, item)
				}
			}
			if len(items) == 0 {
				continue
			}
			record.Status.Items = items
		}
		result = append(result, record)
	}
	return result, nil
}

func (s *YouTubeService) OpenHistoryOutput(runID, videoID string, reveal bool) error {
	records, err := s.History()
	if err != nil {
		return err
	}
	for _, record := range records {
		if record.ID != runID {
			continue
		}
		for _, item := range record.Status.Items {
			if item.ID == videoID && item.State == "complete" && item.Path != "" {
				info, err := os.Stat(item.Path)
				if err != nil || !info.Mode().IsRegular() {
					return fmt.Errorf("This file was moved or removed.")
				}
				return launchOutput(item.Path, reveal)
			}
		}
	}
	return fmt.Errorf("This saved file is unavailable.")
}

func (s *YouTubeService) RetryFailed() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		return fmt.Errorf("Wait for the current downloads to finish.")
	}
	var selected []ytdownloader.Selection
	for _, item := range s.status.Items {
		if item.State == "failed" {
			selected = append(selected, ytdownloader.Selection{ID: item.ID, Title: item.Title})
		}
	}
	if len(selected) == 0 {
		return fmt.Errorf("There are no failed downloads to retry.")
	}
	o := s.status.Options
	o.Directory = s.status.Directory
	if err := ytdownloader.Validate(o); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel, s.done, s.started = cancel, make(chan struct{}), time.Now()
	s.status.Running, s.status.Phase, s.status.Message = true, "downloading", "Retrying failed downloads. Saved videos are kept."
	for i := range s.status.Items {
		item := &s.status.Items[i]
		if item.State == "failed" {
			item.State, item.Message, item.Details, item.Attempt = "queued", "", "", 0
		}
	}
	go s.runSelected(ctx, o, s.done, selected, ytdownloader.Selection{})
	return nil
}

// Output actions use paths recorded by the service, never a frontend-supplied path.
func (s *YouTubeService) OpenOutput(id string, reveal bool) error {
	s.mu.Lock()
	path := ""
	for _, item := range s.status.Items {
		if item.ID == id && item.State == "complete" {
			path = item.Path
			break
		}
	}
	s.mu.Unlock()
	if path == "" {
		return fmt.Errorf("This saved file is unavailable. Open the download folder to find it.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("The saved file was moved or removed. Open the download folder to find it.")
	}
	return launchOutput(path, reveal)
}

func (s *YouTubeService) OpenFolder() error {
	s.mu.Lock()
	path := s.status.Directory
	phase := s.status.Phase
	s.mu.Unlock()
	if path == "" || phase == "" || phase == "idle" {
		return fmt.Errorf("Start a download before opening its folder.")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("The download folder is unavailable.")
	}
	return launchOutput(path, false)
}

func launchOutput(path string, reveal bool) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		if reveal {
			cmd = exec.Command("open", "-R", path)
		} else {
			cmd = exec.Command("open", path)
		}
	case "windows":
		if reveal {
			cmd = exec.Command("explorer", "/select,", path)
		} else {
			cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
		}
	default:
		if reveal {
			uri := (&url.URL{Scheme: "file", Path: path}).String()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd = exec.CommandContext(ctx, "dbus-send", "--session", "--print-reply", "--dest=org.freedesktop.FileManager1", "/org/freedesktop/FileManager1", "org.freedesktop.FileManager1.ShowItems", "array:string:"+uri, "string:")
			if err := cmd.Run(); err == nil {
				return nil
			}
			// File managers without ShowItems support can still open the containing folder.
			path = filepath.Dir(path)
		}
		cmd = exec.Command("xdg-open", path)
	}
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Could not open the saved output: %w", err)
	}
	return nil
}

func (s *YouTubeService) runDetected(ctx context.Context, o ytdownloader.Options, done chan struct{}, video ytdownloader.Selection) {
	s.runSelected(ctx, o, done, nil, video)
}

func (s *YouTubeService) runSelected(ctx context.Context, o ytdownloader.Options, done chan struct{}, selected []ytdownloader.Selection, video ytdownloader.Selection) {
	defer close(done)
	var err error
	if selected == nil {
		err = ytdownloader.RunDetected(ctx, o, video, s.event)
	} else {
		err = ytdownloader.Retry(ctx, o, selected, s.event)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.Running = false
	s.status.WaitingForConnection = false
	s.status.Elapsed = time.Since(s.started).Round(time.Second).String()
	s.cancel = nil
	s.status.Phase, s.status.Message = "complete", "Downloads complete. Files are saved in your download folder."
	if ctx.Err() != nil {
		s.status.Phase, s.status.Message = "stopped", "Downloads stopped. Start again with the same folder and settings to resume."
	} else if err != nil {
		s.status.Phase, s.status.Message = "error", err.Error()
	}
	for i := range s.status.Items {
		item := &s.status.Items[i]
		if item.State == "downloading" || item.State == "retrying" || item.State == "queued" || item.State == "waiting" {
			item.State = "stopped"
		}
	}
	s.saveHistoryLocked()
}
