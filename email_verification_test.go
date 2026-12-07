//go:build desktop

package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	emailverifier "github.com/AfterShip/email-verifier"
)

type stubMXChecker struct {
	*emailverifier.Verifier
	mx  *emailverifier.Mx
	err error
}

func (s stubMXChecker) CheckMX(string) (*emailverifier.Mx, error) { return s.mx, s.err }

func TestEmailVerificationSyntaxAndDNSOutcomes(t *testing.T) {
	cases := []struct {
		email string
		mx    *emailverifier.Mx
		err   error
		want  string
	}{
		{"not-an-email", nil, nil, "Invalid syntax"},
		{"a@example.test", &emailverifier.Mx{HasMXRecord: true, Records: []*net.MX{{Host: "mx.example.test."}}}, nil, "MX records found; mailbox unverified"},
		{"a@example.test", &emailverifier.Mx{HasMXRecord: true, Records: []*net.MX{{Host: "."}}}, nil, "No MX records; mailbox unverified"},
		{"a@example.test", nil, &net.DNSError{IsNotFound: true}, "No MX records; mailbox unverified"},
		{"a@example.test", nil, errors.New("timeout"), "Unknown (DNS error)"},
	}
	for _, tc := range cases {
		got := classifyEmail(tc.email, stubMXChecker{Verifier: emailverifier.NewVerifier(), mx: tc.mx, err: tc.err}, time.Now())
		if got.Status != tc.want {
			t.Errorf("%s: %q want %q", tc.email, got.Status, tc.want)
		}
	}
}
func TestEmailVerificationSavesAndRestoresMultipleAddresses(t *testing.T) {
	rows := []business{{Fields: map[string]string{"emails": `["one@example.test","TWO@example.test"]`}}, {Fields: map[string]string{"emails": `["one@example.test"]`}}}
	s := &ScrapeService{status: scrapeStatus{Results: rows, EmailVerification: verificationProgress{Running: true, Total: 2, Message: "Checking email syntax and mail domains…"}}}
	var mu sync.Mutex
	calls := map[string]int{}
	check := func(_ context.Context, email string) verificationResult {
		mu.Lock()
		calls[email]++
		mu.Unlock()
		return verificationResult{Status: "MX records found; mailbox unverified", CheckedAt: time.Now()}
	}
	dir := t.TempDir()
	s.runEmailVerification(context.Background(), dir, verificationSaved{}, map[string][]int{"one@example.test": {0, 1}, "two@example.test": {0}}, []string{"one@example.test", "two@example.test"}, check)
	got := s.Status()
	if got.EmailVerification.Done != 2 || got.EmailVerification.DomainFound != 2 || calls["one@example.test"] != 1 {
		t.Fatalf("progress %+v calls %v", got.EmailVerification, calls)
	}
	if !strings.Contains(got.Results[0].Fields["email_verification"], "TWO@example.test: MX records") || !strings.Contains(got.Results[1].Fields["email_verification"], "one@example.test: MX records") {
		t.Fatalf("results %+v", got.Results)
	}
	restored := &ScrapeService{status: scrapeStatus{Results: rows}}
	if err := restored.applySavedVerifications(dir); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(restored.Status().Results[0].Fields["email_verification"], "mailbox unverified") {
		t.Fatal("verification not restored")
	}
	mergeEmailFields(&restored.status.Results[0], []emailCandidate{{"new@example.test", "https://example.test"}})
	refreshVerification(&restored.status.Results[0], restored.verificationResults)
	if !strings.Contains(restored.Status().Results[0].Fields["email_verification"], "new@example.test: Not checked") {
		t.Fatal("new email inherited an old status")
	}
}

func TestStartEmailVerificationDeduplicatesSelectedAddresses(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, err := jobsRoot()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := writeSavedSearch(root, savedSearch{Dir: dir, Options: SearchOptions{Query: "test", Mode: "detailed"}}); err != nil {
		t.Fatal(err)
	}
	s := &ScrapeService{status: scrapeStatus{Results: []business{{Fields: map[string]string{"emails": `["bad","BAD"]`}}, {Fields: map[string]string{"emails": `["bad"]`}}}}}
	if err := s.StartEmailVerification([]int{0, 1, 0}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for s.Status().EmailVerification.Running && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got := s.Status()
	if got.EmailVerification.Running || got.EmailVerification.Total != 1 || got.EmailVerification.Done != 1 || got.EmailVerification.Invalid != 1 {
		t.Fatalf("progress %+v", got.EmailVerification)
	}
	for _, row := range got.Results {
		if !strings.Contains(row.Fields["email_verification"], "Invalid syntax") {
			t.Fatalf("result %v", row.Fields)
		}
	}
}

func TestEmailVerificationStopLeavesUnfinishedUnchanged(t *testing.T) {
	row := business{Fields: map[string]string{"emails": `["a@example.test"]`}}
	s := &ScrapeService{status: scrapeStatus{Results: []business{row}, EmailVerification: verificationProgress{Running: true, Total: 1, Message: "Checking email syntax and mail domains…"}}}
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	done := make(chan struct{})
	dir := t.TempDir()
	verify := func(ctx context.Context, _ string) verificationResult {
		close(started)
		<-ctx.Done()
		return verificationResult{Status: "Unknown (DNS error)"}
	}
	go func() {
		s.runEmailVerification(ctx, dir, verificationSaved{}, map[string][]int{"a@example.test": {0}}, []string{"a@example.test"}, verify)
		close(done)
	}()
	<-started
	cancel()
	<-done
	got := s.Status()
	if got.EmailVerification.Running || got.EmailVerification.Done != 0 || got.EmailVerification.Message != "Email checks stopped." {
		t.Fatalf("progress %+v", got.EmailVerification)
	}
	if got.Results[0].Fields["email_verification"] != "" {
		t.Fatalf("unfinished result %v", got.Results[0].Fields)
	}
}

func TestEmailVerificationSMTPProgress(t *testing.T) {
	s := &ScrapeService{status: scrapeStatus{Results: []business{{Fields: map[string]string{"emails": `["a@example.test","b@example.test","c@example.test"]`}}}, EmailVerification: verificationProgress{Running: true}}}
	outcomes := map[string]verificationResult{
		"a@example.test": {Status: "SMTP recipient accepted; delivery not guaranteed", SMTPOutcome: "accepted"},
		"b@example.test": {Status: "SMTP recipient rejected (mailbox not found)", SMTPOutcome: "rejected"},
		"c@example.test": {Status: "MX records found; mailbox unverified", SMTPOutcome: "unknown", Labels: []string{"SMTP inconclusive: recipient returned SMTP 451"}},
	}
	s.runEmailVerification(context.Background(), t.TempDir(), verificationSaved{}, map[string][]int{"a@example.test": {0}, "b@example.test": {0}, "c@example.test": {0}}, []string{"a@example.test", "b@example.test", "c@example.test"}, func(_ context.Context, email string) verificationResult { return outcomes[email] })
	progress := s.Status().EmailVerification
	if progress.SMTPAccepted != 1 || progress.SMTPRejected != 1 || progress.SMTPUnknown != 1 || progress.DomainFound != 3 {
		t.Fatalf("unexpected progress: %+v", progress)
	}
	if !strings.Contains(s.Status().Results[0].Fields["email_verification"], "recipient returned SMTP 451") {
		t.Fatal("missing SMTP reason")
	}
}
