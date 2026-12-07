//go:build desktop

package main

import (
	"strconv"
	"strings"
	"testing"
)

var reviewBenchmarkSink any

func BenchmarkReviewResultsPolling(b *testing.B) {
	s := &ScrapeService{}
	s.reviews.generation = 1
	for i := 0; i < 2500; i++ {
		s.reviews.Results = append(s.reviews.Results, map[string]string{"review_id": strconv.Itoa(i), "Name": "Reviewer", "Description": strings.Repeat("review text ", 20), "Rating": "5", "Images": "[]", "business_name": "Business"})
		s.markReviewRowChanged(i)
	}
	current := s.reviews.revision
	for i := 0; i < 10; i++ {
		s.reviews.Results[i]["Description"] = "updated"
		s.markReviewRowChanged(i)
	}
	b.Run("full_snapshot", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			reviewBenchmarkSink = s.ReviewStatus()
		}
	})
	b.Run("delta_unchanged", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			reviewBenchmarkSink = s.ReviewChanges(1, s.reviews.revision)
		}
	})
	b.Run("delta_10_updated", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			reviewBenchmarkSink = s.ReviewChanges(1, current)
		}
	})
}
