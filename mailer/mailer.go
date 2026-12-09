// Package mailer sends email through the email-sender service
// (email-sender.andypratamasamudera.com), the same API Kanban uses: a
// multipart form POST answered with {"is_success": bool, "message": "..."}.
package mailer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

type Mailer struct {
	URL            string // e.g. https://email-sender.andypratamasamudera.com/send-email
	AccessCode     string
	Sender         string // the address mail is sent from
	SenderPassword string
	HTTP           *http.Client
}

// Configured reports whether every setting needed to send is present.
func (m *Mailer) Configured() bool {
	return m != nil && m.URL != "" && m.AccessCode != "" && m.Sender != "" && m.SenderPassword != ""
}

var ErrNotConfigured = errors.New("email sending is not set up on this server (EMAIL_* in .env)")

// Send delivers one HTML email.
func (m *Mailer) Send(ctx context.Context, to, subject, htmlBody string) error {
	if !m.Configured() {
		return ErrNotConfigured
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, f := range [][2]string{
		{"accessCode", m.AccessCode},
		{"emailSender", m.Sender},
		{"senderPassword", m.SenderPassword},
		{"emailRecipient", to},
		{"subject", subject},
		{"body", htmlBody},
	} {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.URL, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	client := m.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("email-sender: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var out struct {
		IsSuccess bool   `json:"is_success"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return fmt.Errorf("email-sender: HTTP %d, unexpected answer %.200q", res.StatusCode, raw)
	}
	if !out.IsSuccess {
		return fmt.Errorf("email-sender: %s", out.Message)
	}
	return nil
}

// CodeEmail is the body of a verification or password-reset email.
func CodeEmail(name, code, purpose string, minutes int) string {
	greeting := "Hi,"
	if strings.TrimSpace(name) != "" {
		greeting = "Hi <b>" + html.EscapeString(name) + "</b>,"
	}
	return `<html><body style="font-family:-apple-system,Segoe UI,Roboto,Arial,sans-serif;background:#09090a;padding:24px;margin:0">
  <div style="max-width:440px;margin:auto;background:#111112;border:1px solid #232325;border-radius:12px;padding:28px;color:#d6d6d6">
    <p style="font-size:13px;color:#8c8c8c;margin:0 0 18px">AI Web</p>
    <p style="margin:0 0 10px">` + greeting + `</p>
    <p style="margin:0">Your ` + html.EscapeString(purpose) + ` code:</p>
    <p style="font-size:30px;letter-spacing:8px;font-weight:600;color:#ffffff;margin:18px 0;font-family:ui-monospace,Menlo,monospace">` + html.EscapeString(code) + `</p>
    <p style="margin:0">It is valid for <b>` + fmt.Sprint(minutes) + ` minutes</b>. Do not share it with anyone.</p>
    <p style="color:#5a5a5a;font-size:12px;margin:24px 0 0">If you did not ask for this code, you can ignore this email.</p>
  </div>
</body></html>`
}
