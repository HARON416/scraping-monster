package main

import (
	"bytes"
	"net/url"
	"strings"
	"testing"
)

func TestPromptSearchURL(t *testing.T) {
	var prompts bytes.Buffer
	got, err := promptSearchURL(strings.NewReader("\nCafés & tea\nKenya\nNairobi / Westlands\n"), &prompts)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "www.google.com" || parsed.Path != "/search" || parsed.Query().Get("udm") != "local" || parsed.Query().Get("q") != "Cafés & tea in Nairobi / Westlands, Kenya" {
		t.Fatalf("unexpected URL: %s", got)
	}
	if !strings.Contains(prompts.String(), "Please enter a value.") {
		t.Fatal("missing retry prompt")
	}
}

func TestPromptSearchURLIncompleteInput(t *testing.T) {
	_, err := promptSearchURL(strings.NewReader("dealers\nCanada\n"), &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "State or city") {
		t.Fatalf("expected missing location error, got %v", err)
	}
}
