package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Resend struct {
	apiKey, from string
	client       *http.Client
}

func NewResend(apiKey, from string) Resend {
	return Resend{apiKey: apiKey, from: from, client: &http.Client{
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (r Resend) enabled() bool { return r.apiKey != "" && r.from != "" }

func (r Resend) send(ctx context.Context, to, eventID string, email emailMessage) error {
	payload := struct {
		From    string   `json:"from"`
		To      []string `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"text"`
		HTML    string   `json:"html"`
	}{r.from, []string{to}, email.Subject, email.Text, email.HTML}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(encoded))
	if err != nil {
		return errors.New("resend configuration")
	}
	req.Header.Set("Authorization", "Bearer "+r.apiKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", eventID)
	req.Header.Set("User-Agent", "kuruma-tutor/1.0")
	res, err := r.client.Do(req)
	if err != nil {
		return errors.New("resend connection")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 8192))
		return fmt.Errorf("resend HTTP %d", res.StatusCode)
	}
	var accepted struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&accepted) != nil || accepted.ID == "" {
		return errors.New("resend acceptance unknown")
	}
	return nil
}
