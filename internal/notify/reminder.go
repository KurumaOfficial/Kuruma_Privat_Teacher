package notify

import (
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

const reminderLead = 10 * time.Minute

// Bookings provide the schedule, including bookings made before reminders were
// introduced. Only due reminders need a durable row in the outbox.
func dueReminders(state *domain.State, now time.Time, emailEnabled, telegramEnabled bool) ([]domain.Event, time.Time) {
	if !emailEnabled && !telegramEnabled {
		return nil, time.Time{}
	}
	queued := make(map[string]struct{})
	for _, event := range state.Events {
		if event.IsReminder() {
			queued[event.ID] = struct{}{}
		}
	}
	var due []domain.Event
	var next time.Time
	for _, booking := range state.Bookings {
		if booking.Status != "confirmed" || !booking.StartAt.After(now) {
			continue
		}
		at := booking.StartAt.Add(-reminderLead)
		for _, channel := range []struct {
			kind    string
			enabled bool
		}{
			{domain.EmailReminder, emailEnabled && booking.Email != ""},
			{domain.TelegramReminder, telegramEnabled},
		} {
			if !channel.enabled {
				continue
			}
			if _, exists := queued[booking.ID+":"+channel.kind]; exists {
				continue
			}
			if at.After(now) {
				next = earlier(next, at)
			} else {
				due = append(due, NewEvent(booking.ID, channel.kind, true, now))
			}
		}
	}
	return due, next
}

func earlier(current, candidate time.Time) time.Time {
	if current.IsZero() || candidate.Before(current) {
		return candidate
	}
	return current
}
