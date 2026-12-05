package store

import (
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
func readTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339Nano, value)
	return t.UTC(), err
}
func validHex(s string, n int) bool {
	_, err := hex.DecodeString(s)
	return err == nil && len(s) == n
}
func bookingRow(b domain.Booking) []string {
	return []string{b.ID, b.Date, b.Time, timestamp(b.StartAt), timestamp(b.EndAt), b.Name, b.Email, b.Topic, b.Note, b.Status, timestamp(b.CreatedAt), timestamp(b.CancelledAt), b.PayloadHash, b.CalendarToken, b.Phone, b.Mode, b.Lang}
}
func blockRow(b domain.Block) []string {
	return []string{b.Date, b.Reason, strconv.FormatBool(b.Active), timestamp(b.UpdatedAt)}
}
func eventRow(e domain.Event) []string {
	return []string{e.ID, e.BookingID, e.Kind, e.Status, strconv.Itoa(e.Attempts), timestamp(e.NextAt), timestamp(e.UpdatedAt)}
}
func parseState(groups [][][]string) (version, error) {
	for i, rows := range groups {
		if len(rows) == 0 || !slices.Equal(rows[0], headers[i]) {
			return version{}, errSchema
		}
	}
	guard, token, err := parseMarker(groups[meta][1:])
	if err != nil {
		return version{}, err
	}
	state := domain.NewState()
	if len(groups[weekly]) != 8 {
		return version{}, errSchema
	}
	w := make(map[string][]string)
	for i, row := range groups[weekly][1:] {
		if len(row) == 0 || row[0] != strconv.Itoa(i) || len(row) > 2 {
			return version{}, errSchema
		}
		w[row[0]] = []string{}
		if len(row) == 2 && row[1] != "" {
			w[row[0]] = strings.Split(row[1], ",")
		}
	}
	state.Weekly, err = domain.NormalizeWeekly(w)
	if err != nil {
		return version{}, errSchema
	}
	bookingIDs := make(map[string]bool)
	tokens := make(map[string]bool)
	for _, row := range groups[bookings][1:] {
		b, err := parseBooking(row)
		if err != nil || bookingIDs[b.ID] || tokens[b.CalendarToken] {
			return version{}, errSchema
		}
		bookingIDs[b.ID] = true
		tokens[b.CalendarToken] = true
		state.Bookings = append(state.Bookings, b)
	}
	dates := make(map[string]bool)
	for _, row := range groups[blocks][1:] {
		if len(row) != 4 || dates[row[0]] {
			return version{}, errSchema
		}
		_, dateErr := domain.ParseDate(row[0])
		reason, reasonErr := domain.Text(row[1], 1, 90, false)
		active, activeErr := strconv.ParseBool(row[2])
		updated, updatedErr := readTime(row[3])
		if dateErr != nil || reasonErr != nil || activeErr != nil || updatedErr != nil || updated.IsZero() {
			return version{}, errSchema
		}
		dates[row[0]] = true
		state.Blocks = append(state.Blocks, domain.Block{Date: row[0], Reason: reason, Active: active, UpdatedAt: updated})
	}
	eventIDs := make(map[string]bool)
	for _, row := range groups[outbox][1:] {
		e, err := parseEvent(row)
		if err != nil || eventIDs[e.ID] || !bookingIDs[e.BookingID] {
			return version{}, errSchema
		}
		state.Events = append(state.Events, e)
		eventIDs[e.ID] = true
	}
	return version{state, guard, token}, nil
}
func parseBooking(row []string) (domain.Booking, error) {
	var b domain.Booking
	if len(row) < 14 || len(row) > len(headers[bookings]) || !validHex(row[0], 64) || !validHex(row[12], 64) || !validHex(row[13], 48) {
		return b, errSchema
	}
	input := domain.BookingInput{Date: row[1], Time: row[2], Name: row[5], Email: row[6], Topic: row[7], Note: row[8]}
	if len(row) >= 15 {
		input.Phone = row[14]
	}
	if len(row) >= 16 {
		input.Mode = row[15]
	}
	if len(row) == 17 {
		input.Lang = row[16]
	}
	if err := input.Normalize(); err != nil {
		return b, errSchema
	}
	start, e1 := readTime(row[3])
	end, e2 := readTime(row[4])
	created, e3 := readTime(row[10])
	cancelled, e4 := readTime(row[11])
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || start.IsZero() || created.IsZero() || end.Sub(start) != domain.Duration {
		return b, errSchema
	}
	if (row[9] != "confirmed" || !cancelled.IsZero()) && (row[9] != "cancelled" || cancelled.IsZero()) {
		return b, errSchema
	}
	return domain.Booking{
		ID: row[0], BookingInput: input, StartAt: start, EndAt: end, Status: row[9], CreatedAt: created, CancelledAt: cancelled, PayloadHash: row[12], CalendarToken: row[13],
	}, nil
}
func parseEvent(row []string) (domain.Event, error) {
	var e domain.Event
	if len(row) != 7 || !slices.Contains([]string{"email_confirmation", "email_cancellation", domain.EmailReminder,
		"telegram_booking", "telegram_cancellation", domain.TelegramReminder}, row[2]) {
		return e, errSchema
	}
	if !slices.Contains([]string{"pending", "sent", "failed", "disabled"}, row[3]) {
		return e, errSchema
	}
	bookingID := row[1]
	if canonical, ok := strings.CutSuffix(row[0], ":"+row[2]); !ok || canonical != bookingID {
		// Older cancellation events could retain a reused request buffer in booking_id.
		// event_id owns its copy and still identifies the original booking.
		if row[2] != "telegram_cancellation" || !ok || !validHex(canonical, 64) {
			return e, errSchema
		}
		bookingID = canonical
	}
	attempts, e1 := strconv.Atoi(row[4])
	next, e2 := readTime(row[5])
	updated, e3 := readTime(row[6])
	if e1 != nil || e2 != nil || e3 != nil || updated.IsZero() || attempts < 0 || attempts > 100 {
		return e, errSchema
	}
	return domain.Event{ID: row[0], BookingID: bookingID, Kind: row[2], Status: row[3], Attempts: attempts, NextAt: next, UpdatedAt: updated}, nil
}
