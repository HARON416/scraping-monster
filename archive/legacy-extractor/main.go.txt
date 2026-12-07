//go:build !desktop

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	started := time.Now()
	chromePath := flag.String("chrome", "", "path to an installed Chrome executable (optional)")
	profile := flag.String("profile", "browser_profile", "directory for persistent browser data")
	pageURL := flag.String("url", "", "open a specific URL instead of prompting for a search (optional)")
	flag.Parse()

	targetURL := *pageURL
	if targetURL == "" {
		var err error
		targetURL, err = promptSearchURL(os.Stdin, os.Stdout)
		if err != nil {
			return err
		}
	}

	profileDir, err := filepath.Abs(*profile)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(profileDir, 0700); err != nil {
		return fmt.Errorf("create browser profile: %w", err)
	}

	chrome := *chromePath
	if chrome == "" {
		var found bool
		chrome, found = launcher.LookPath()
		if !found {
			return fmt.Errorf("Chrome or Chromium not found; install Chrome or set -chrome to its executable path")
		}
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("allocate browser debugging port: %w", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return fmt.Errorf("release browser debugging port: %w", err)
	}
	fmt.Printf("Starting browser: %s\nProfile: %s\n", chrome, profileDir)
	l := newBrowserLauncher(chrome, profileDir, port)
	controlURL, err := l.Launch()
	if err != nil {
		return fmt.Errorf("launch browser (ensure this profile is not already in use): %w", err)
	}
	browser := rod.New().ControlURL(controlURL).NoDefaultDevice()
	if err := browser.Connect(); err != nil {
		l.Kill()
		return fmt.Errorf("connect to browser: %w", err)
	}
	defer browser.Close()

	page, err := browser.Page(proto.TargetCreateTarget{URL: targetURL})
	if err != nil {
		return fmt.Errorf("open page: %w", err)
	}
	if err := page.Timeout(45 * time.Second).WaitLoad(); err != nil {
		log.Printf("page did not finish loading: %v", err)
	}
	fmt.Println("Waiting up to 90 seconds for local results; complete any prompt in Chrome.")
	var results []business
	deadline := time.Now().Add(90 * time.Second)
	lastProgress := time.Time{}
	lastCount := 0
	stableSince := time.Time{}
	for time.Now().Before(deadline) {
		results, err = readBusinesses(page)
		if err != nil {
			return err
		}
		if len(results) > 0 {
			if len(results) != lastCount {
				stableSince = time.Now()
				lastCount = len(results)
			}
			if time.Since(stableSince) >= 2*time.Second {
				break
			}
		}
		if time.Since(lastProgress) >= 10*time.Second {
			info, infoErr := page.Timeout(5 * time.Second).Info()
			if infoErr == nil {
				fmt.Printf("Waiting: %d results; page: %s\n", len(results), info.URL)
			}
			lastProgress = time.Now()
		}
		time.Sleep(time.Second)
	}
	if len(results) == 0 {
		fmt.Println("No matching local result cards appeared. Check the browser for a prompt or a different page layout. Press Ctrl+C to close it.")
		waitForInterrupt()
		return fmt.Errorf("no local results found within 90 seconds")
	}
	fmt.Printf("Opening %d business cards...\n", len(results))
	for i := range results {
		fmt.Printf("[%d/%d] %s\n", i+1, len(results), results[i].Name)
		detail, detailErr := scrapeDetails(page, results[i])
		if detailErr != nil {
			results[i].Error = detailErr.Error()
			fmt.Printf("  Could not read card: %v\n", detailErr)
			continue
		}
		results[i] = detail
		detail.ID = ""
		summary, _ := json.Marshal(detail)
		fmt.Printf("  %s\n", summary)
	}
	for i := range results {
		results[i].ID = ""
	}
	output, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	fmt.Printf("Found %d results:\n%s\n", len(results), output)
	fmt.Printf("Elapsed time: %s\n", time.Since(started).Round(time.Millisecond))
	fmt.Println("Press Ctrl+C to close the browser.")
	waitForInterrupt()
	return nil
}

func waitForInterrupt() {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	<-interrupt
}
