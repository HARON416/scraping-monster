package main

import "github.com/go-rod/rod/lib/launcher"

// Use Postika's user-mode flags with New's initialized process lifecycle.
func newBrowserLauncher(chrome, profileDir string, port int) *launcher.Launcher {
	l := launcher.New()
	l.Flags = launcher.NewUserMode().Flags
	return l.Bin(chrome).Leakless(true).NoSandbox(true).Headless(false).
		Devtools(false).UserDataDir(profileDir).RemoteDebuggingPort(port).
		Set("disable-notifications").Set("start-maximized")
}
