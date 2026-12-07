//go:build desktop

package main

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/xuri/excelize/v2"
)

// ExportExcel creates a workbook from the currently displayed export columns and records.
func (s *ScrapeService) ExportExcel(columns []string, records []map[string]string) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Results"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, fmt.Errorf("create Excel sheet: %w", err)
	}
	for row := 0; row <= len(records); row++ {
		values := make([]interface{}, len(columns))
		for col, key := range columns {
			if row == 0 {
				values[col] = key
			} else {
				values[col] = records[row-1][key]
			}
		}
		cell, err := excelize.CoordinatesToCellName(1, row+1)
		if err != nil {
			return nil, fmt.Errorf("create Excel row: %w", err)
		}
		if err := f.SetSheetRow(sheet, cell, &values); err != nil {
			return nil, fmt.Errorf("write Excel row: %w", err)
		}
	}
	data, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("generate Excel file: %w", err)
	}
	return data.Bytes(), nil
}

// SaveExcel prompts for a destination and reports an empty path when cancelled.
func (s *ScrapeService) SaveExcel(columns []string, records []map[string]string) (string, error) {
	path, err := application.Get().Dialog.SaveFile().SetFilename("mapscout-results.xlsx").AddFilter("Excel workbook", "*.xlsx").PromptForSingleSelection()
	if err != nil {
		return "", fmt.Errorf("choose where to save Excel file: %w", err)
	}
	if path == "" {
		return "", nil
	}
	data, err := s.ExportExcel(columns, records)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0666); err != nil {
		return "", fmt.Errorf("save Excel file: %w", err)
	}
	return path, nil
}
