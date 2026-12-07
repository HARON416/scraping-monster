package main

import (
	"testing"

	"github.com/go-rod/rod/lib/launcher/flags"
)

func TestBrowserLaunchConfiguration(t *testing.T) {
	l := newBrowserLauncher("/chrome", "/profile", 43210)
	if l.Get(flags.Bin) != "/chrome" || l.Get(flags.UserDataDir) != "/profile" || l.Get(flags.RemoteDebuggingPort) != "43210" {
		t.Fatal("browser path, profile or port was lost")
	}
	if l.Has(flags.Headless) || l.Has("enable-automation") {
		t.Fatal("expected visible browser with user-mode flags")
	}
}
