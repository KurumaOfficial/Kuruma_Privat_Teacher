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
		deliverOne(ctx, repo, sender, logger)
	}
	state, _ := repo.Read()
	if sender.calls != 1 || state.Events[0].Status != "disabled" || state.Events[1].Status != "sent" {
		t.Fatal("unexpected email delivery after cancellation")
	}
}

func TestTelegramAlertIncludesBookingDetails(t *testing.T) {
	b := emailBooking()
	b.Name, b.Lang = "Ученица QA", "uk"
	b.StartAt = time.Date(2027, 7, 8, 14, 0, 0, 0, time.UTC)
	b.EndAt = b.StartAt.Add(time.Hour)
	telegram := NewTelegram("fake-test-token", "1234")
	telegram.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var body map[string]string
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{"Запись отменена", b.Name, "08.07.2027, 16:00–17:00", "Очно", "Украинский", "https://ivankhm.com/admin"} {
			if !strings.Contains(body["text"], expected) {
				t.Fatalf("alert missing %q", expected)
			}
		}
		if body["chat_id"] != telegram.ChatID || strings.Contains(body["text"], b.Phone) || strings.Contains(body["text"], b.Email) {
			t.Fatal("unexpected Telegram recipient or contact fields")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
	})
	sender := Delivery{Telegram: telegram, BaseURL: "https://ivankhm.com"}
	if err := sender.Send(context.Background(), NewEvent(b.ID, "telegram_cancellation", true, time.Now()), b); err != nil {
		t.Fatal(err)
	}
}

func (s *testSender) Enabled(string) bool { return true }
func (s *testSender) Send(context.Context, domain.Event, domain.Booking) error {
	s.calls++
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
	deliverOne(ctx, repo, sender, log)
	state, _ := repo.Read()
	if sender.calls != 1 || state.Bookings[0].Status != "confirmed" || state.Events[0].Status != "failed" || state.Events[0].NextAt.Before(now) {
		t.Fatal("transport failure changed booking or lost retry")
	}
	deliverOne(ctx, repo, sender, log)
	if sender.calls != 1 {
		t.Fatal("retry happened before scheduled backoff")
	}
	_, err = repo.Update(ctx, func(s *domain.State) (bool, error) { s.Events[0].NextAt = now; return true, nil })
	if err != nil {
		t.Fatal(err)
	}
	sender.error = nil
	deliverOne(ctx, repo, sender, log)
	state, _ = repo.Read()
	if state.Events[0].Status != "sent" || state.Events[0].Attempts != 2 || !state.Events[0].NextAt.IsZero() {
		t.Fatal("successful retry was not recorded")
	}
}
