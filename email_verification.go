//go:build desktop

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	emailverifier "github.com/AfterShip/email-verifier"
)

type verificationProgress struct {
	Running      bool   `json:"running"`
	Total        int    `json:"total"`
	Done         int    `json:"done"`
	Invalid      int    `json:"invalid"`
	NoMX         int    `json:"noMX"`
	DomainFound  int    `json:"domainFound"`
	Unknown      int    `json:"unknown"`
	SMTPAccepted int    `json:"smtpAccepted"`
	SMTPRejected int    `json:"smtpRejected"`
	SMTPUnknown  int    `json:"smtpUnknown"`
	Message      string `json:"message"`
}
type verificationResult struct {
	Status      string    `json:"status"`
	CheckedAt   time.Time `json:"checkedAt"`
	Labels      []string  `json:"labels,omitempty"`
	SMTPOutcome string    `json:"smtpOutcome,omitempty"`
}
type verificationSaved map[string]verificationResult

func rowEmails(row business) []string {
	var values []string
	raw := strings.TrimSpace(row.Fields["emails"])
	if raw == "" {
		return nil
	}
	if json.Unmarshal([]byte(raw), &values) != nil {
		values = []string{raw}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		key := strings.ToLower(value)
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, value)
		}
	}
	return out
}
func refreshVerification(row *business, saved verificationSaved) {
	emails := rowEmails(*row)
	if len(emails) == 0 {
		delete(row.Fields, "email_verification")
		return
	}
	parts := make([]string, 0, len(emails))
	for _, email := range emails {
		result, ok := saved[strings.ToLower(email)]
		status := "Not checked"
		if ok {
			status = result.Status
			if len(result.Labels) > 0 {
				status += " (" + strings.Join(result.Labels, ", ") + ")"
			}
		}
		parts = append(parts, email+": "+status)
	}
	row.Fields["email_verification"] = strings.Join(parts, "; ")
}
func readVerifications(dir string) (verificationSaved, error) {
	saved := verificationSaved{}
	b, err := os.ReadFile(filepath.Join(dir, "email-verification.json"))
	if os.IsNotExist(err) {
		return saved, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &saved); err != nil {
		return nil, err
	}
	if saved == nil {
		saved = verificationSaved{}
	}
	return saved, nil
}
func writeVerifications(dir string, saved verificationSaved) error {
	b, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".verification-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "email-verification.json"))
}
func (s *ScrapeService) applySavedVerifications(dir string) error {
	saved, err := readVerifications(dir)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.verificationResults = saved
	for i := range s.status.Results {
		refreshVerification(&s.status.Results[i], saved)
	}
	return nil
}

// verifyEmail runs on the desktop host, retaining DNS results if SMTP fails.
func verifyEmail(ctx context.Context, email string) verificationResult {
	result := verificationResult{Status: "Unknown (DNS error)", CheckedAt: time.Now().UTC()}
	resolver := &net.Resolver{PreferGo: true, Dial: func(_ context.Context, network, address string) (net.Conn, error) {
		dialer := net.Dialer{Timeout: 4 * time.Second}
		conn, err := dialer.DialContext(ctx, network, address)
		if err == nil {
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		}
		return conn, err
	}}
	verifier := emailverifier.NewVerifier().Resolver(resolver)
	result = classifyEmail(email, verifier, result.CheckedAt)
	syntax := verifier.ParseAddress(email)
	if !syntax.Valid {
		return result
	}
	if verifier.IsDisposable(syntax.Domain) {
		result.Labels = append(result.Labels, "disposable domain")
	}
	if verifier.IsRoleAccount(syntax.Username) {
		result.Labels = append(result.Labels, "role account")
	}
	if verifier.IsFreeDomain(syntax.Domain) {
		result.Labels = append(result.Labels, "free provider")
	}
	if result.Status != "MX records found; mailbox unverified" || ctx.Err() != nil {
		return result
	}
	outcome, reason := checkMailboxSMTP(ctx, resolver, syntax.Domain, email)
	result.SMTPOutcome = outcome
	switch outcome {
	case "accepted":
		result.Status = "SMTP recipient accepted; delivery not guaranteed"
	case "rejected":
		result.Status = "SMTP recipient rejected (mailbox not found)"
	default:
		result.Labels = append(result.Labels, "SMTP inconclusive: "+reason)
	}
	return result
}

type emailSyntaxMXChecker interface {
	ParseAddress(string) emailverifier.Syntax
	CheckMX(string) (*emailverifier.Mx, error)
}

func classifyEmail(email string, verifier emailSyntaxMXChecker, checkedAt time.Time) verificationResult {
	result := verificationResult{Status: "Unknown (DNS error)", CheckedAt: checkedAt}
	syntax := verifier.ParseAddress(email)
	if !syntax.Valid {
		result.Status = "Invalid syntax"
		return result
	}
	mx, err := verifier.CheckMX(syntax.Domain)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			result.Status = "No MX records; mailbox unverified"
		}
		return result
	}
	if mx == nil || !mx.HasMXRecord {
		result.Status = "No MX records; mailbox unverified"
		return result
	}
	usable := false
	for _, record := range mx.Records {
		if record != nil && strings.TrimSpace(record.Host) != "" && record.Host != "." {
			usable = true
			break
		}
	}
	if !usable {
		result.Status = "No MX records; mailbox unverified"
		return result
	}
	result.Status = "MX records found; mailbox unverified"
	return result
}

func (s *ScrapeService) StartEmailVerification(indices []int) error {
	saved, err := loadSavedSearch()
	if err != nil || saved.Dir == "" {
		return fmt.Errorf("Could not access the saved search for email verification.")
	}
	existing, err := readVerifications(saved.Dir)
	if err != nil {
		return fmt.Errorf("Could not read saved email checks: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.Running || s.emailCancel != nil || s.verificationCancel != nil || s.reviewCancel != nil {
		return fmt.Errorf("Wait for the current processing to finish.")
	}
	rowSet := map[int]bool{}
	emailRows := map[string][]int{}
	for _, index := range indices {
		if index < 0 || index >= len(s.status.Results) {
			return fmt.Errorf("Results changed; try again.")
		}
		if rowSet[index] {
			continue
		}
		rowSet[index] = true
		for _, email := range rowEmails(s.status.Results[index]) {
			key := strings.ToLower(email)
			emailRows[key] = append(emailRows[key], index)
		}
	}
	if len(emailRows) == 0 {
		return fmt.Errorf("There are no email addresses to check in the selected results.")
	}
	keys := make([]string, 0, len(emailRows))
	for key := range emailRows {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	ctx, cancel := context.WithCancel(context.Background())
	s.verificationCancel = cancel
	s.verificationResults = existing
	s.status.EmailVerification = verificationProgress{Running: true, Total: len(keys), Message: "Checking email addresses and mail servers…"}
	go s.runEmailVerification(ctx, saved.Dir, existing, emailRows, keys, verifyEmail)
	return nil
}
func (s *ScrapeService) StopEmailVerification() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verificationCancel != nil {
		s.verificationCancel()
	}
}
func (s *ScrapeService) runEmailVerification(ctx context.Context, dir string, saved verificationSaved, emailRows map[string][]int, keys []string, verify func(context.Context, string) verificationResult) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.verificationCancel = nil
		s.status.EmailVerification.Running = false
		if ctx.Err() != nil {
			s.status.EmailVerification.Message = "Email checks stopped."
		} else if s.status.EmailVerification.Message == "Checking email addresses and mail servers…" || s.status.EmailVerification.Message == "Checking email syntax and mail domains…" {
			s.status.EmailVerification.Message = "Email checks complete. SMTP results may be inconclusive."
		}
	}()
	type outcome struct {
		email  string
		result verificationResult
	}
	jobs := make(chan string, len(keys))
	results := make(chan outcome, 4)
	for _, key := range keys {
		jobs <- key
	}
	close(jobs)
	var workers sync.WaitGroup
	for i := 0; i < 4; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for email := range jobs {
				if runCtx.Err() != nil {
					return
				}
				r := verify(runCtx, email)
				if runCtx.Err() != nil {
					return
				}
				results <- outcome{email, r}
			}
		}()
	}
	go func() { workers.Wait(); close(results) }()
	storageFailed := false
	for item := range results {
		if storageFailed {
			continue
		}
		saved[item.email] = item.result
		if err := writeVerifications(dir, saved); err != nil {
			s.mu.Lock()
			s.status.EmailVerification.Message = "Could not save email checks. Check your storage."
			s.mu.Unlock()
			storageFailed = true
			cancel()
			continue
		}
		s.mu.Lock()
		s.verificationResults = saved
		for _, index := range emailRows[item.email] {
			refreshVerification(&s.status.Results[index], saved)
		}
		switch item.result.Status {
		case "Invalid syntax":
			s.status.EmailVerification.Invalid++
		case "No MX records; mailbox unverified":
			s.status.EmailVerification.NoMX++
		case "MX records found; mailbox unverified", "SMTP recipient accepted; delivery not guaranteed", "SMTP recipient rejected (mailbox not found)":
			s.status.EmailVerification.DomainFound++
		default:
			s.status.EmailVerification.Unknown++
		}
		switch item.result.SMTPOutcome {
		case "accepted":
			s.status.EmailVerification.SMTPAccepted++
		case "rejected":
			s.status.EmailVerification.SMTPRejected++
		case "unknown":
			s.status.EmailVerification.SMTPUnknown++
		}
		s.status.EmailVerification.Done++
		s.mu.Unlock()
	}
}
