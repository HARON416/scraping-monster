//go:build desktop

package main

import (
	"context"
	"log/slog"
)

// Wails logs requests canceled by a webview reload as proxy errors. Keep other
// proxy failures visible, including connection failures and timeouts.
type devLogHandler struct{ slog.Handler }

func (h devLogHandler) Handle(ctx context.Context, record slog.Record) error {
	if record.Message == "[ExternalAssetHandler] Proxy error" {
		canceled := false
		record.Attrs(func(attr slog.Attr) bool {
			if attr.Key == "error" && attr.Value.String() == context.Canceled.Error() {
				canceled = true
			}
			return true
		})
		if canceled {
			return nil
		}
	}
	return h.Handler.Handle(ctx, record)
}

func (h devLogHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return devLogHandler{h.Handler.WithAttrs(attrs)}
}

func (h devLogHandler) WithGroup(name string) slog.Handler {
	return devLogHandler{h.Handler.WithGroup(name)}
}
