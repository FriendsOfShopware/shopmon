package mail

import (
	"errors"
	"testing"

	"github.com/shyim/go-mailer/mailertest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewService(t *testing.T) {
	svc, err := NewService(Config{
		DSN:  "smtp://localhost:587",
		From: "noreply@example.com",
	})
	require.NoError(t, err)
	assert.NotNil(t, svc)
	assert.Equal(t, "noreply@example.com", svc.from.Email())
}

func TestNewServiceInvalidDSN(t *testing.T) {
	_, err := NewService(Config{DSN: "://nope", From: "noreply@example.com"})
	assert.Error(t, err)
}

func TestNewServiceInvalidFrom(t *testing.T) {
	_, err := NewService(Config{DSN: "smtp://localhost:587", From: "not an address"})
	assert.Error(t, err)
}

func TestSend(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "reply@example.com", "")
	require.NoError(t, err)

	err = svc.Send(t.Context(), "recipient@example.com",
		Email{Subject: "Test Subject", HTML: "<p>Hello</p>"})
	require.NoError(t, err)

	mailertest.AssertEmailCount(t, rec, 1)
	sent, ok := rec.Last()
	require.True(t, ok)
	msg := string(sent.Bytes())
	assert.Contains(t, msg, "From: sender@example.com")
	assert.Contains(t, msg, "To: recipient@example.com")
	assert.Contains(t, msg, "Subject: Test Subject")
	assert.Contains(t, msg, "Reply-To: reply@example.com")
	assert.Contains(t, msg, "MIME-Version: 1.0")
	assert.Contains(t, msg, "text/html")
	assert.Contains(t, msg, "<p>Hello</p>")
}

func TestSendNoReplyTo(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "")
	require.NoError(t, err)

	err = svc.Send(t.Context(), "recipient@example.com",
		Email{Subject: "Test Subject", HTML: "<p>Hello</p>"})
	require.NoError(t, err)

	sent, ok := rec.Last()
	require.True(t, ok)
	assert.NotContains(t, string(sent.Bytes()), "Reply-To:")
}

func TestSendTextAndHTML(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "")
	require.NoError(t, err)

	err = svc.Send(t.Context(), "recipient@example.com",
		Email{Subject: "Subject", Text: "plain body", HTML: "<p>rich body</p>"})
	require.NoError(t, err)

	sent, ok := rec.Last()
	require.True(t, ok)
	msg := string(sent.Bytes())
	assert.Contains(t, msg, "text/plain")
	assert.Contains(t, msg, "plain body")
	assert.Contains(t, msg, "text/html")
	assert.Contains(t, msg, "<p>rich body</p>")
}

func TestSendInvalidRecipient(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "")
	require.NoError(t, err)

	err = svc.Send(t.Context(), "not an address", Email{Subject: "Subject", Text: "body"})
	assert.Error(t, err)
	mailertest.AssertNotSent(t, rec)
}

func TestSendTransportError(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "")
	require.NoError(t, err)

	rec.FailNext(errors.New("relay unavailable"))
	err = svc.Send(t.Context(), "recipient@example.com", Email{Subject: "Subject", Text: "body"})
	assert.Error(t, err)
	mailertest.AssertNotSent(t, rec)
}

func TestBuildEmailUsesFrontendURL(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.test")
	require.NoError(t, err)

	email := svc.BuildConfirmationEmail("Alice", "https://app.example.test/account/confirm/tok")
	assert.Equal(t, "Confirm your email address", email.Subject)
	assert.Contains(t, email.HTML, "https://app.example.test")
}

func TestBuildAlertEmailHTML(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.com")
	require.NoError(t, err)

	intro := "There is an alert for environment **Production**:"
	message := "Status improved from yellow to green\n\n- PHP value opcache.enable_file_override (current: 0, recommended: 1)\n- The queue storage in database does not scale well with multiple workers (current: doctrine, recommended: redis or rabbitmq)"

	email := svc.BuildAlertEmail("Shyim", "Environment Production recovered", intro, message, nil)

	// Verify HTML output contains rendered markdown tags and branded layout elements
	assert.Contains(t, email.HTML, "<strong style=\"color:#0f172a;font-weight:600\">Production</strong>")
	assert.Contains(t, email.HTML, "<ul style=\"margin-top:8px;margin-bottom:16px;padding-left:20px\">")
	assert.Contains(t, email.HTML, "PHP value opcache.enable_file_override")
	assert.Contains(t, email.HTML, "Best regards,")
	assert.Contains(t, email.HTML, "Shopmon Team")

	// Verify plain-text output remains free of raw HTML tags
	assert.NotContains(t, email.Text, "<p>")
	assert.NotContains(t, email.Text, "<strong>")
	assert.NotContains(t, email.Text, "<ul>")
	assert.NotContains(t, email.Text, "<li>")
	assert.Contains(t, email.Text, "There is an alert for environment **Production**:")
	assert.Contains(t, email.Text, "Status improved from yellow to green")
}

func TestBuildAlertEmailAction(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.com")
	require.NoError(t, err)

	email := svc.BuildAlertEmail("Shyim", "1 new security advisory affects Demo",
		"There is an alert for environment **Demo**:",
		"1 new advisory affects this environment",
		&AlertAction{Text: "View advisory", URL: "https://app.example.com/app/advisories/CVE-2026-1234"})

	assert.Contains(t, email.HTML, "View advisory")
	assert.Contains(t, email.HTML, "https://app.example.com/app/advisories/CVE-2026-1234")
	assert.Contains(t, email.Text, "View advisory")
	assert.Contains(t, email.Text, "https://app.example.com/app/advisories/CVE-2026-1234")
}

func TestEmailHTMLInjectionPrevention(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.com")
	require.NoError(t, err)

	maliciousShop := "<script>alert('xss')</script>"
	email := svc.BuildAlertEmail("Attacker", "Alert", "Alert for **"+maliciousShop+"**", "message", nil)

	// Verify raw HTML tags are escaped and cannot inject script/HTML elements
	assert.NotContains(t, email.HTML, "<script>")
	assert.Contains(t, email.HTML, "&lt;script&gt;")
}

func TestBuildEmailDefaultProductLink(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "")
	require.NoError(t, err)

	email := svc.BuildPasswordResetEmail("Bob", "https://app.example.test/reset/tok")
	assert.Contains(t, email.HTML, defaultProductLink)
}

func TestBuildOrgInviteEmailExplainsSignup(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.com")
	require.NoError(t, err)

	email := svc.BuildOrgInviteEmail("Owner", "Acme", "https://app.example.com/accept/1", "https://app.example.com/reject/1")

	// The custom theme drops action instructions, so the hint must live in the
	// body to reach invitees without an account.
	assert.Contains(t, email.HTML, "No Shopmon account yet?")
	assert.Contains(t, email.Text, "No Shopmon account yet?")
	assert.Contains(t, email.HTML, "https://app.example.com/accept/1")
}

func TestBuildPasskeyAddedEmailEscapesPasskeyName(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.test")
	require.NoError(t, err)

	// Whoever adds the passkey names it, so the name must not inject markup or links.
	email := svc.BuildPasskeyAddedEmail("Alice", "<b>YubiKey</b> [Secure account](https://evil.example)", "https://app.example.test/app/settings")
	assert.Equal(t, "A new passkey was added to your account", email.Subject)
	assert.Contains(t, email.HTML, "https://app.example.test/app/settings")
	assert.NotContains(t, email.HTML, "<b>YubiKey</b>")
	assert.NotContains(t, email.HTML, "evil.example")
	assert.Contains(t, email.Text, "named bYubiKeyb Secure accounthttpsevilexample was just added")
}

func TestBuildEmailKeepsQuotesReadable(t *testing.T) {
	rec := mailertest.NewRecordingTransport("")
	svc, err := NewServiceWithTransport(rec, "sender@example.com", "", "https://app.example.test")
	require.NoError(t, err)

	email := svc.BuildAlertEmail("Alice", "Subject", `Shop "Demo" didn't respond & <b>failed</b>`, "**Check** it", nil)

	// blackfriday turns straight quotes into typographic ones.
	assert.Contains(t, email.HTML, "Shop “Demo” didn’t respond &amp; &lt;b&gt;failed&lt;/b&gt;")
	assert.NotContains(t, email.HTML, "&amp;#")
	assert.NotContains(t, email.HTML, "<b>failed</b>")
	assert.Contains(t, email.HTML, "<strong")

	confirmation := svc.BuildConfirmationEmail("Alice", "https://app.example.test/account/confirm/tok")
	assert.NotContains(t, confirmation.HTML, "&amp;#39;")
}
