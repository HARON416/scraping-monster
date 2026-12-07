//go:build desktop

package main

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestExportExcel(t *testing.T) {
	data, err := (&ScrapeService{}).ExportExcel([]string{"title", "phone", "missing"}, []map[string]string{{"title": "=SUM(1,2)", "phone": "00123"}, {"title": "Café"}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"A1": "title", "B1": "phone", "C1": "missing", "A2": "=SUM(1,2)", "B2": "00123", "A3": "Café", "B3": ""} {
		got, err := f.GetCellValue("Results", cell)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", cell, got, err, want)
		}
	}
	formula, err := f.GetCellFormula("Results", "A2")
	if err != nil || formula != "" {
		t.Errorf("unexpected formula %q: %v", formula, err)
	}
}
