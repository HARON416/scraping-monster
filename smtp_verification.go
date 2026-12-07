//go:build desktop

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

// A specific 5.1.1 response is evidence about the recipient; generic 550s
// may instead be policy blocks. Other replies remain inconclusive.
func mailboxMissing(err error) bool {
	var reply *textproto.Error
	return errors.As(err, &reply) && reply.Code == 550 && strings.HasPrefix(strings.TrimSpace(reply.Msg), "5.1.1") && (len(strings.TrimSpace(reply.Msg)) == 5 || strings.TrimSpace(reply.Msg)[5] == ' ')
}

func smtpReason(stage string, err error) string {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return fmt.Sprintf("%s returned SMTP %d", stage, reply.Code)
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return stage + " timed out"
	}
	return stage + " failed"
}

func checkMailboxSMTP(ctx context.Context, resolver *net.Resolver, domain, address string) (string, string) {
	mx, err := resolver.LookupMX(ctx, domain)
	if err != nil {
		return "unknown", "mail server lookup failed"
	}
	var lastReason = "no reachable mail server on port 25"
	for _, record := range mx {
		if record == nil || record.Host == "." || record.Host == "" {
			continue
		}
		dialer := net.Dialer{Timeout: 4 * time.Second, Resolver: resolver}
		conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(record.Host, "25"))
		if err != nil {
			lastReason = smtpReason("connection to port 25", err)
			continue
		}
		outcome, reason := smtpConversation(ctx, conn, record.Host, domain, address)
		if outcome != "unknown" {
			return outcome, reason
		}
		lastReason = reason
		if ctx.Err() != nil {
			break
		}
	}
	return "unknown", lastReason
}

func smtpConversation(ctx context.Context, conn net.Conn, host, domain, address string) (string, string) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	client, err := smtp.NewClient(conn, strings.TrimSuffix(host, "."))
	if err != nil {
		return "unknown", smtpReason("server greeting", err)
	}
	defer client.Close()
	if err = client.Hello("softwrhq.com"); err != nil {
		return "unknown", smtpReason("SMTP greeting", err)
	}
	if err = client.Mail("verify@softwrhq.com"); err != nil {
		return "unknown", smtpReason("sender", err)
	}
	if err = client.Rcpt(address); err != nil {
		if mailboxMissing(err) {
			return "rejected", "recipient returned SMTP 550 5.1.1"
		}
		return "unknown", smtpReason("recipient", err)
	}
	// Probe a random address to avoid calling a catch-all acceptance a mailbox confirmation.
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "unknown", "could not run catch-all check"
	}
	if err = client.Reset(); err != nil {
		return "unknown", smtpReason("catch-all reset", err)
	}
	if err = client.Mail("verify@softwrhq.com"); err != nil {
		return "unknown", smtpReason("catch-all sender", err)
	}
	err = client.Rcpt("verify-" + hex.EncodeToString(random[:]) + "@" + domain)
	if err == nil {
		return "unknown", "server accepted a random address (possible catch-all)"
	}
	if mailboxMissing(err) {
		return "accepted", "recipient accepted"
	}
	return "unknown", smtpReason("catch-all check", err)
}
