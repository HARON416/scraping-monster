//go:build desktop

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type downloadHistory struct {
	ID      string        `json:"id"`
	Started time.Time     `json:"started"`
	Status  youtubeStatus `json:"status"`
}

func historyDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Mapscout", "youtube-history"), nil
}

func newHistoryID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func saveHistory(record downloadHistory) error {
	dir, err := historyDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".history-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, record.ID+".json"))
}

func readHistory() ([]downloadHistory, error) {
	dir, err := historyDir()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return []downloadHistory{}, nil
	}
	if err != nil {
		return nil, err
	}
	records := []downloadHistory{}
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return nil, err
		}
		var record downloadHistory
		if err = json.Unmarshal(data, &record); err != nil {
			return nil, fmt.Errorf("read download history: %w", err)
		}
		if record.Status.Running {
			record.Status.Running = false
			for i := range record.Status.Items {
				switch record.Status.Items[i].State {
				case "queued", "downloading", "retrying", "waiting":
					record.Status.Items[i].State = "stopped"
				}
			}
		}
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Started.After(records[j].Started) })
	return records, nil
}
