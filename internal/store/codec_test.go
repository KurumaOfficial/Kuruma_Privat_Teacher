package store

import (
	"strings"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

func TestParseEventRecoversLegacyCancellationBookingID(t *testing.T) {
	id := strings.Repeat("a", 64)
	row := []string{id + ":telegram_cancellation", "reused request buffer", "telegram_cancellation", "sent", "1", "", "2026-12-04T13:00:00Z"}
	event, err := parseEvent(row)
	if err != nil || event.BookingID != id || event.ID != row[0] {
		t.Fatalf("could not recover the original cancellation reference: %v", err)
	}
	row[0] = "not-a-booking:telegram_cancellation"
	if _, err = parseEvent(row); err == nil {
		t.Fatal("accepted a cancellation without a valid event identifier")
	}
	row[0], row[2] = id+":email_confirmation", "email_confirmation"
	if _, err = parseEvent(row); err == nil {
		t.Fatal("accepted a mismatched email event booking identifier")
	}
}

func TestReminderEventsRoundTrip(t *testing.T) {
	id := strings.Repeat("a", 64)
	now := time.Date(2027, 1, 9, 14, 50, 0, 0, time.UTC)
	for _, kind := range []string{domain.EmailReminder, domain.TelegramReminder} {
		event := domain.Event{ID: id + ":" + kind, BookingID: id, Kind: kind, Status: "pending", NextAt: now, UpdatedAt: now}
		decoded, err := parseEvent(eventRow(event))
		if err != nil || decoded != event {
			t.Fatalf("reminder did not survive Sheets encoding: %+v, %v", decoded, err)
		}
	}
}
