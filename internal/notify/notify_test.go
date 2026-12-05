package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/store"
)

type testSender struct {
	error
	calls int
	kinds []string
}

func TestOutboxSendsCancellationAndSuppressesStaleConfirmation(t *testing.T) {
	repo := store.NewMemory()
	ctx := context.Background()
	now := time.Now().UTC()
	_, err := repo.Update(ctx, func(s *domain.State) (bool, error) {
		s.Bookings = append(s.Bookings, domain.Booking{ID: "example", Status: "cancelled"})
		s.Events = append(s.Events,
			NewEvent("example", "email_confirmation", true, now),
			NewEvent("example", "email_cancellation", true, now),
		)
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sender := &testSender{}
	for range 3 {
		deliverOne(ctx, repo, sender, logger, time.Now)
	}
	state, _ := repo.Read()
	if sender.calls != 1 || state.Events[0].Status != "disabled" || state.Events[1].Status != "sent" {
		t.Fatal("unexpected email delivery after cancellation")
	}
}

func TestTelegramAlertIncludesBookingDetails(t *testing.T) {
	b := emailBooking()
	b.Name = "Ученица <QA> & семья"
	b.StartAt = time.Date(2027, 7, 8, 14, 0, 0, 0, time.UTC)
	b.EndAt = b.StartAt.Add(time.Hour)
	for _, tc := range []struct{ kind, heading, lang, language string }{
		{"telegram_booking", "🟢 <b>Новая запись</b>", "en", "Английский (en)"},
		{"telegram_cancellation", "🟠 <b>Запись отменена</b>", "uk", "Украинский (uk)"},
		{domain.TelegramReminder, "🔔 <b>Скоро занятие</b>", "nb", "Норвежский, букмол (nb)"},
		{"telegram_booking", "🟢 <b>Новая запись</b>", "ru", "Русский (ru)"},
		{"telegram_booking", "🟢 <b>Новая запись</b>", "", "Не указан"},
	} {
		t.Run(tc.kind+"/"+tc.lang, func(t *testing.T) {
			booking := b
			booking.Lang = tc.lang
			telegram := NewTelegram("fake-test-token", "1234")
			telegram.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				var body struct {
					ChatID    string          `json:"chat_id"`
					Text      string          `json:"text"`
					ParseMode string          `json:"parse_mode"`
					Preview   map[string]bool `json:"link_preview_options"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				for _, expected := range []string{
					tc.heading, "<b>08.07.2027, 16:00–17:00</b>", "Ученица &lt;QA&gt; &amp; семья",
					"Очно", "<b>Язык заявки</b>  " + tc.language, "<code>appointment-</code>", `href="https://ivankhm.com/admin"`,
				} {
					if !strings.Contains(body.Text, expected) {
						t.Fatalf("alert missing %q", expected)
					}
				}
				if body.ChatID != telegram.ChatID || body.ParseMode != "HTML" || !body.Preview["is_disabled"] {
					t.Fatal("unexpected Telegram recipient or formatting options")
				}
				for _, private := range []string{b.Phone, b.Email, b.Name} {
					if strings.Contains(body.Text, private) {
						t.Fatal("Telegram alert contains private contact fields or unescaped markup")
					}
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
			})
			sender := Delivery{Telegram: telegram, BaseURL: "https://ivankhm.com"}
			if err := sender.Send(context.Background(), NewEvent(booking.ID, tc.kind, true, time.Now()), booking); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func (s *testSender) Enabled(string) bool { return true }
func (s *testSender) Send(_ context.Context, event domain.Event, _ domain.Booking) error {
	s.calls++
	s.kinds = append(s.kinds, event.Kind)
	return s.error
}
func TestOutboxKeepsBookingOnTransportFailure(t *testing.T) {
	repo := store.NewMemory()
	ctx := context.Background()
	now := time.Now().UTC()
	_, err := repo.Update(ctx, func(s *domain.State) (bool, error) {
		s.Bookings = append(s.Bookings, domain.Booking{ID: "example", Status: "confirmed"})
		s.Events = append(s.Events, NewEvent("example", "email_confirmation", true, now))
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sender := &testSender{error: errors.New("transport unavailable")}
	deliverOne(ctx, repo, sender, log, time.Now)
	state, _ := repo.Read()
	if sender.calls != 1 || state.Bookings[0].Status != "confirmed" || state.Events[0].Status != "failed" || state.Events[0].NextAt.Before(now) {
		t.Fatal("transport failure changed booking or lost retry")
	}
	deliverOne(ctx, repo, sender, log, time.Now)
	if sender.calls != 1 {
		t.Fatal("retry happened before scheduled backoff")
	}
	_, err = repo.Update(ctx, func(s *domain.State) (bool, error) { s.Events[0].NextAt = now; return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	sender.error = nil
	deliverOne(ctx, repo, sender, log, time.Now)
	state, _ = repo.Read()
	if state.Events[0].Status != "sent" || state.Events[0].Attempts != 2 || !state.Events[0].NextAt.IsZero() {
		t.Fatal("successful retry was not recorded")
	}
}
