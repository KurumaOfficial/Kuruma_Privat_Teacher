package notify

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/store"
)

func TestWorkerWakesAtReminderTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		repo := store.NewMemory()
		start := time.Now().Add(reminderLead + 2*time.Second)
		_, err := repo.Update(ctx, func(state *domain.State) (bool, error) {
			state.Bookings = append(state.Bookings, domain.Booking{ID: "scheduled", StartAt: start, Status: "confirmed"})
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		logger := slog.New(slog.NewTextHandler(io.Discard, nil))
		go Run(ctx, repo, &testSender{}, nil, logger)

		time.Sleep(2*time.Second - time.Nanosecond)
		synctest.Wait()
		state, err := repo.Read()
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Events) != 0 {
			t.Fatal("worker queued a reminder before its deadline")
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		state, err = repo.Read()
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Events) != 1 || state.Events[0].Kind != domain.TelegramReminder || state.Events[0].Status != "sent" {
			t.Fatal("worker did not wake and send the reminder at its deadline")
		}
	})
}

func TestReminderScheduleAndPersistedDelivery(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	start := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	withEmail := domain.Booking{ID: "with-email", StartAt: start, Status: "confirmed",
		BookingInput: domain.BookingInput{Email: "student@example.test"}}
	withoutEmail := domain.Booking{ID: "without-email", StartAt: start, Status: "confirmed"}
	canceled := domain.Booking{ID: "cancelled", StartAt: start, Status: "cancelled"}
	_, err := repo.Update(ctx, func(state *domain.State) (bool, error) {
		// These appointments were booked before the reminder worker was started.
		state.Bookings = append(state.Bookings, withEmail, withoutEmail, canceled)
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}

	now := start.Add(-reminderLead - time.Nanosecond)
	clock := func() time.Time { return now }
	sender := &testSender{}
	worked, next := deliverOne(ctx, repo, sender, logger, clock)
	state, _ := repo.Read()
	if worked || !next.Equal(start.Add(-reminderLead)) || sender.calls != 0 || len(state.Events) != 0 {
		t.Fatalf("reminders became due early: %v %v", worked, next)
	}

	now = start.Add(-reminderLead)
	if worked, _ = deliverOne(ctx, repo, sender, logger, clock); !worked || !slices.Equal(sender.kinds, []string{domain.EmailReminder}) {
		t.Fatal("the email reminder was not sent at the due time")
	}
	state, _ = repo.Read()
	if len(state.Events) != 3 || state.Events[0].Status != "sent" || state.Events[1].Status != "pending" {
		t.Fatal("delivery and pending reminders were not recorded")
	}

	// A fresh worker continues the same durable queue without resending the email.
	restarted := &testSender{}
	for range 3 {
		deliverOne(ctx, repo, restarted, logger, clock)
	}
	if !slices.Equal(restarted.kinds, []string{domain.TelegramReminder, domain.TelegramReminder}) {
		t.Fatalf("unexpected deliveries after restart: %v", restarted.kinds)
	}
	state, _ = repo.Read()
	for _, event := range state.Events {
		if event.Status != "sent" || event.Attempts != 1 || !event.NextAt.IsZero() ||
			event.ID != event.BookingID+":"+event.Kind || event.BookingID == canceled.ID ||
			(event.BookingID == withoutEmail.ID && event.Kind == domain.EmailReminder) {
			t.Fatalf("unexpected reminder state: %+v", event)
		}
	}
}

func TestReminderRetriesStopAtCancellationOrStart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		ended  bool
	}{
		{"canceled before retry", "cancelled", false},
		{"started before retry", "confirmed", true},
		{"still booked", "confirmed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			repo := store.NewMemory()
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			start := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
			now := start.Add(-5 * time.Minute)
			clock := func() time.Time { return now }
			_, err := repo.Update(ctx, func(state *domain.State) (bool, error) {
				state.Bookings = append(state.Bookings, domain.Booking{ID: "test", StartAt: start, Status: "confirmed"})
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			sender := &testSender{error: errors.New("transport unavailable")}
			deliverOne(ctx, repo, sender, logger, clock)
			state, _ := repo.Read()
			event := state.Events[0]
			if sender.calls != 1 || event.Status != "failed" || !event.NextAt.Equal(now.Add(time.Minute)) {
				t.Fatal("late reminder did not use the normal retry schedule")
			}
			now = event.NextAt.Add(-time.Nanosecond)
			deliverOne(ctx, repo, sender, logger, clock)
			if sender.calls != 1 {
				t.Fatal("retried too early")
			}
			now = event.NextAt
			if tc.ended {
				now = start
			}
			_, err = repo.Update(ctx, func(state *domain.State) (bool, error) {
				state.Bookings[0].Status = tc.status
				return true, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			sender.error = nil
			deliverOne(ctx, repo, sender, logger, clock)
			state, _ = repo.Read()
			wantCalls, wantStatus := 2, "sent"
			if tc.ended || tc.status == "cancelled" {
				wantCalls, wantStatus = 1, "disabled"
			}
			if sender.calls != wantCalls || state.Events[0].Status != wantStatus {
				t.Fatalf("unexpected deliveries or result: %d, %+v", sender.calls, state.Events[0])
			}
		})
	}
}

func TestReminderFailureCloseToStartIsNotRescheduled(t *testing.T) {
	ctx := context.Background()
	repo := store.NewMemory()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	start := time.Date(2027, 1, 9, 15, 0, 0, 0, time.UTC)
	now := start.Add(-30 * time.Second)
	_, err := repo.Update(ctx, func(state *domain.State) (bool, error) {
		state.Bookings = append(state.Bookings, domain.Booking{ID: "last-minute", StartAt: start, Status: "confirmed"})
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sender := &testSender{error: errors.New("transport unavailable")}
	deliverOne(ctx, repo, sender, logger, func() time.Time { return now })
	state, _ := repo.Read()
	if sender.calls != 1 || state.Events[0].Status != "failed" || !state.Events[0].NextAt.IsZero() {
		t.Fatal("a late reminder failure must not be scheduled after the lesson starts")
	}
}
