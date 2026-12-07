# TODO

## Deeper email verification with SMTP

The **Verify emails** action checks syntax, DNS MX records, and address classifications, then attempts SMTP from the desktop host. SMTP failures remain inconclusive and preserve the basic results. The items below track improvements needed for configurable identity and more detailed SMTP results.

### What to prepare

- [ ] A domain you control and can configure in DNS (for example, `your-domain.com`). A domain alone is not sufficient: recipient mail servers also assess the IP address that makes the connection.
- [ ] A sender address under that domain for the SMTP `MAIL FROM` identity (for example, `verify@your-domain.com`) and a fully qualified hostname to use for `EHLO` (for example, `verify.your-domain.com`). Decide whether the sender address should receive replies; the verification check itself does not send an email.
- [ ] A machine or service that can make **outbound TCP connections to port 25** on recipient mail servers. Confirm its provider permits this traffic; many residential and cloud networks block it. Decide whether checks run from each desktop user's network or a controlled, centrally hosted service. A domain purchase does not provide this connection or a suitable IP by itself.
- [ ] If using a controlled public IP, arrange a PTR (reverse DNS) record for that IP pointing to the chosen hostname, and an A/AAAA record for that hostname resolving back to the same IP. PTR is normally configured by the IP or hosting provider, not just the domain registrar. This is recommended for mail-server acceptance, though it does not guarantee acceptance.
- [ ] If direct outbound port 25 is unavailable, identify a service that explicitly permits these checks and provides a suitable SOCKS5 proxy. This is optional; it is not a substitute for confirming the provider's policy or IP reputation. The library's SOCKS proxy does not route DNS lookups by default.
- [ ] Have a few test addresses you control, including a working mailbox, a known nonexistent mailbox, and, if available, a catch-all domain. Do not put credentials or proxy passwords in this file or commit them to the repository.

SPF, DKIM, and DMARC are useful to evaluate when setting up a domain for real email delivery, but they are not a substitute for port 25 access or reverse DNS, and DKIM signing is not part of this no-message SMTP check. Whether a receiving server requires additional sender-domain records varies by provider.

### Implementation

- [ ] Add a clearly labeled optional SMTP verification mode alongside the existing syntax and MX checks. Collect and validate the `FromEmail` and `HelloName` settings, and provide a way to configure or clear them without hard-coding a real identity. Follow the library's guidance to avoid its `user@example.org` and `localhost` defaults at volume.
- [ ] Use `EnableSMTPCheck()`, configure `FromEmail()` and `HelloName()`, and set explicit `ConnectTimeout()` and `OperationTimeout()` values. If SOCKS5 support is added, validate its configuration, store any credentials securely, and document that DNS uses the local resolver unless separately configured.
- [ ] Keep catch-all detection explicit. Report catch-all, blocked connections, timeouts, sender rejection, temporary errors, and ambiguous responses as **unknown**, not as proof that a recipient is invalid. Only describe a mailbox as accepted or rejected when the result actually supports that interpretation.
- [ ] Review the installed library's SMTP result and error handling before mapping outcomes: the current implementation can return `Deliverable: false` after a recipient-command error without preserving that error in the result. Avoid treating that alone as a definitive invalid mailbox; improve or wrap the integration if more detail is needed.
- [ ] Add bounded concurrency, per-domain pacing, cancellation behavior, progress, and clear per-address outcomes. Preserve existing saved syntax/MX results, and identify which check produced each result and when it was run.
- [ ] Test with controlled SMTP fixtures for accepted, rejected, catch-all, sender-rejected, blocked, timeout, and temporary responses. Test direct connectivity and any proxy path separately before enabling real-world checks.

SMTP verification does not send a message, but an accepted recipient response is still not a guarantee of delivery. Some providers hide mailbox existence, use catch-all handling, rate-limit, or reject verification attempts, so an unknown result must remain a normal outcome.

Reference: [AfterShip email-verifier documentation](https://github.com/AfterShip/email-verifier#email-verification-lookup).


### For deeper SMTP checks, you’ll need:

1. **A domain you control**, such as `yourdomain.com`.
2. **A server with a public IP and outbound port 25 access.** Check this with the hosting provider before paying; some providers block port 25.
3. **DNS for a hostname**, such as `verify.yourdomain.com`, pointing to that server’s IP.
4. **Reverse DNS (PTR)** set by the server provider so the IP points back to that hostname.
5. **A sender identity**, such as `verify@yourdomain.com`, to use during the SMTP conversation.

The domain and server are separate: buying a domain alone doesn’t provide the server or port 25 access. You don’t necessarily need an email inbox or a running mail server for these checks—the tool connects to each recipient’s mail server and does not send a message.

When you have the domain and hosting provider in mind, we can check their port 25 and reverse-DNS support before implementation. Even with everything configured, some providers will return an inconclusive result. [AfterShip documentation](https://github.com/AfterShip/email-verifier#email-verification-lookup)

