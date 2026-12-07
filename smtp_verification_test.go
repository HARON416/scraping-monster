//go:build desktop

package main

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
)

func TestSMTPConversation(t *testing.T) {
	cases := []struct{ name, recipient, probe, want, reason string }{
		{"accepted", "250 accepted", "550 5.1.1 No such mailbox", "accepted", "recipient accepted"},
		{"missing", "550 5.1.1 No such mailbox", "", "rejected", "recipient returned SMTP 550 5.1.1"},
		{"catch all", "250 accepted", "250 accepted", "unknown", "server accepted a random address (possible catch-all)"},
		{"policy", "550 5.7.1 denied", "", "unknown", "recipient returned SMTP 550"},
		{"temporary", "451 4.7.1 try later", "", "unknown", "recipient returned SMTP 451"},
		{"ambiguous probe", "250 accepted", "550 denied", "unknown", "catch-all check returned SMTP 550"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client, server := net.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				defer server.Close()
				fmt.Fprint(server, "220 test ESMTP\r\n")
				scanner := bufio.NewScanner(server)
				count := 0
				for scanner.Scan() {
					line := scanner.Text()
					response := "250 ok"
					if strings.HasPrefix(line, "RCPT TO:") {
						count++
						if count == 1 {
							response = tc.recipient
						} else {
							response = tc.probe
						}
					}
					if _, err := fmt.Fprint(server, response+"\r\n"); err != nil {
						return
					}
				}
			}()
			got, reason := smtpConversation(context.Background(), client, "mx.example.test", "example.test", "user@example.test")
			<-done
			if got != tc.want || reason != tc.reason {
				t.Fatalf("got %q %q, want %q %q", got, reason, tc.want, tc.reason)
			}
		})
	}
}
