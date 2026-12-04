package notify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/store"
)

type testSender struct {
	error
	calls int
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
