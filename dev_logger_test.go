//go:build desktop

package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestDevLoggerFiltersOnlyCanceledProxyRequests(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(devLogHandler{slog.NewTextHandler(&output, nil)})
	logger.Error("[ExternalAssetHandler] Proxy error", "error", "context canceled")
	logger.Error("[ExternalAssetHandler] Proxy error", "error", "connection refused")
	logger.Error("other error", "error", "context canceled")
	got := output.String()
	if strings.Count(got, "\n") != 2 || !strings.Contains(got, "connection refused") || !strings.Contains(got, "other error") {
		t.Fatalf("unexpected logged messages: %s", got)
	}
}
