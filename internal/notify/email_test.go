package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"strings"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func emailBooking() domain.Booking {
	return domain.Booking{
		ID: "appointment-42", CalendarToken: strings.Repeat("a", 48),
		BookingInput: domain.BookingInput{
			Date: "2027-03-26", Time: "17:30", Mode: "inperson",
			Email: "student@example.test", Name: "<img src=x>", Phone: "+4740012345",
		},
	}
}

func TestResendSendsHTMLAndTextWithStableIdempotencyKey(t *testing.T) {
	b := emailBooking()
	event := NewEvent(b.ID, "email_confirmation", true, time.Now())
	resend := NewResend("test-token", "KURUMA Tutor <sender@example.test>")
	var first []byte
	var attempts int
	resend.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		attempts++
		if req.Method != "POST" || req.URL.String() != "https://api.resend.com/emails" ||
			req.Header.Get("Authorization") != "Bearer test-token" || req.Header.Get("Idempotency-Key") != event.ID {
			t.Fatal("Resend request missing its provider endpoint or required headers")
		}
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		_ = req.Body.Close()
		if attempts == 1 {
			first = raw
			return &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader("provider details"))}, nil
		}
		if !bytes.Equal(first, raw) {
			t.Fatal("retry changed the idempotent payload")
		}
		var body struct {
			From, Subject, Text, HTML string
			To                        []string
		}
		if err = json.Unmarshal(raw, &body); err != nil {
			t.Fatal(err)
		}
		if body.From != resend.from || len(body.To) != 1 || body.To[0] != b.Email || body.Subject != "Запись подтверждена · KURUMA Tutor" {
			t.Fatal("unexpected Resend envelope")
		}
		const origin = "https://ivankhm.com"
		link := origin + b.CalendarURL()
		if !strings.Contains(body.Text, link) || !strings.Contains(body.HTML, link) ||
			!strings.Contains(body.HTML, "&lt;img src=x&gt;") || strings.Contains(body.HTML, b.Name) ||
			!strings.Contains(body.HTML, "26 марта 2027") || !strings.Contains(body.HTML, "Очно") ||
			strings.Contains(body.HTML, b.Phone) {
			t.Fatal("email content, template escaping or booking details are incorrect")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"provider-42"}`))}, nil
	})
	delivery := Delivery{BaseURL: "https://ivankhm.com", Resend: resend}
	if err := delivery.Send(context.Background(), event, b); err == nil || err.Error() != "resend HTTP 429" {
		t.Fatalf("expected sanitized 429, got %v", err)
	}
	if err := delivery.Send(context.Background(), event, b); err != nil || attempts != 2 {
		t.Fatalf("retry acceptance failed: %v", err)
	}
}

func TestConfirmationUsesMultipartAlternativeForSMTP(t *testing.T) {
	b := emailBooking()
	email, err := bookingEmail(b, "https://ivankhm.com", "email_confirmation")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := email.mimeMessage("sender@example.test", b.Email, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	kind, params, err := mime.ParseMediaType(message.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		t.Fatalf("bad MIME type: %q, %v", kind, err)
	}
	parts := multipart.NewReader(message.Body, params["boundary"])
	for _, expected := range []struct{ name, keyword string }{
		{"text/plain", "Продолжительность"},
		{"text/html", "<!doctype html>"},
	} {
		part, err := parts.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(part)
		if err != nil || !strings.HasPrefix(part.Header.Get("Content-Type"), expected.name+";") || !strings.Contains(string(data), expected.keyword) {
			t.Fatalf("missing MIME alternative %s", expected.name)
		}
	}
	if _, err := parts.NextPart(); err != io.EOF {
		t.Fatalf("unexpected third alternative: %v", err)
	}
}

func TestLocalizedBookingEmails(t *testing.T) {
	for _, tc := range []struct {
		lang, kind, subject, date, action string
	}{
		{"ru", "email_confirmation", "Запись подтверждена", "26 марта 2027 в 17:30", "Добавить в календарь"},
		{"uk", "email_confirmation", "Запис підтверджено", "26 березня 2027 о 17:30", "Додати до календаря"},
		{"ru", "email_cancellation", "Запись отменена", "26 марта 2027 в 17:30", "Выбрать другое время"},
		{"uk", "email_cancellation", "Запис скасовано", "26 березня 2027 о 17:30", "Обрати інший час"},
		{"ru", domain.EmailReminder, "Напоминание о занятии", "26 марта 2027 в 17:30", "Открыть расписание"},
		{"uk", domain.EmailReminder, "Нагадування про заняття", "26 березня 2027 о 17:30", "Відкрити розклад"},
		{"en", "email_confirmation", "Booking confirmed", "26 March 2027 at 17:30", "Add to calendar"},
		{"en", "email_cancellation", "Booking cancelled", "26 March 2027 at 17:30", "Choose another time"},
		{"en", domain.EmailReminder, "Lesson reminder", "26 March 2027 at 17:30", "View the schedule"},
		{"nb", "email_confirmation", "Bestillingen er bekreftet", "26. mars 2027 kl. 17:30", "Legg til i kalenderen"},
		{"nb", "email_cancellation", "Timen er avbestilt", "26. mars 2027 kl. 17:30", "Velg et nytt tidspunkt"},
		{"nb", domain.EmailReminder, "Påminnelse om timen din", "26. mars 2027 kl. 17:30", "Se timeplanen"},
	} {
		t.Run(tc.subject, func(t *testing.T) {
			b := emailBooking()
			b.Lang = tc.lang
			email, err := bookingEmail(b, "https://ivankhm.com", tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			if email.Subject != tc.subject+" · KURUMA Tutor" || !strings.Contains(email.HTML, `lang="`+tc.lang+`"`) {
				t.Fatalf("unexpected subject or locale: %s", email.Subject)
			}
			if !strings.Contains(email.HTML, "prefers-color-scheme: dark") ||
				strings.Contains(email.HTML, `class="mail-hero mail-hero--cancelled"`) != (tc.kind == "email_cancellation") {
				t.Fatal("unexpected email theme or cancellation style")
			}
			for _, body := range []string{email.HTML, email.Text} {
				if !strings.Contains(body, tc.date) || !strings.Contains(body, tc.action) ||
					!strings.Contains(body, "/?lang="+tc.lang) || strings.Contains(body, b.CalendarURL()) != (tc.kind == "email_confirmation") {
					t.Fatal("localized date, action or calendar link is incorrect")
				}
			}
		})
	}
}

func TestResendReminderUsesItsOwnDeliveryKey(t *testing.T) {
	b := emailBooking()
	b.Lang = "uk"
	event := NewEvent(b.ID, domain.EmailReminder, true, time.Now())
	resend := NewResend("test-token", "KURUMA Tutor <sender@example.test>")
	resend.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body struct {
			Subject, Text, HTML string
			To                  []string
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if req.Header.Get("Idempotency-Key") != b.ID+":email_reminder" ||
			len(body.To) != 1 || body.To[0] != b.Email || body.Subject != "Нагадування про заняття · KURUMA Tutor" ||
			!strings.Contains(body.Text, "Ваше заняття незабаром почнеться.") ||
			!strings.Contains(body.HTML, "26 березня 2027 о 17:30") {
			t.Fatal("unexpected reminder request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"provider-reminder"}`))}, nil
	})
	delivery := Delivery{Resend: resend, BaseURL: "https://ivankhm.com"}
	if !delivery.Enabled(event.Kind) {
		t.Fatal("configured email transport must enable reminders")
	}
	if err := delivery.Send(context.Background(), event, b); err != nil {
		t.Fatal(err)
	}
}
