//go:build desktop

package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// SaveTextExport prompts for a destination for a CSV or JSON export.
func (s *ScrapeService) SaveTextExport(format, content string) (string, error) {
	if format != "csv" && format != "json" {
		return "", fmt.Errorf("unsupported export format")
	}
	label := strings.ToUpper(format)
	path, err := application.Get().Dialog.SaveFile().SetFilename("mapscout-results."+format).AddFilter(label+" files", "*."+format).PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("choose where to save %s file: %w", label, err)
	}
	if path == "" {
		return "", nil
	}
	if err := os.WriteFile(path, []byte(content), 0666); err != nil {
		return "", fmt.Errorf("save %s file: %w", label, err)
	}
	return path, nil
}
