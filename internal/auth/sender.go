package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"time"
)

var mailTmpl = template.Must(template.New("mail").Parse(
	`<p>您的登录验证码是 <b>{{.Code}}</b>，{{.Minutes}} 分钟内有效。</p>`))

// Sender posts verification codes to the configured mail endpoint.
type Sender struct {
	url    string
	ttl    time.Duration
	client *http.Client
}

func NewSender(url string, codeTTL, timeout time.Duration) *Sender {
	return &Sender{url: url, ttl: codeTTL, client: &http.Client{Timeout: timeout}}
}

func (s *Sender) Send(ctx context.Context, email, code string) error {
	var html bytes.Buffer
	minutes := int(s.ttl.Minutes())
	if minutes < 1 {
		minutes = 1
	}
	if err := mailTmpl.Execute(&html, map[string]any{"Code": code, "Minutes": minutes}); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"email": email, "html": html.String()})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send code: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("send code: status %d", resp.StatusCode)
	}
	return nil
}
