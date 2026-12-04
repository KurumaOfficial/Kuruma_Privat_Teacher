package domain

import (
	"testing"
	"time"
)

func date(t *testing.T, value string) time.Time {
	t.Helper()
	got, err := ParseDate(value)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
func instant(t *testing.T, value string) time.Time {
	t.Helper()
	got, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
func TestOsloCutoffDSTAndHorizon(t *testing.T) {
	for _, tc := range []struct {
		label, date, time string
		valid             bool
	}{
		{"spring missing", "2027-03-28", "02:30", false},
		{"spring after jump", "2027-03-28", "03:30", true},
		{"fall ambiguous", "2027-10-31", "02:30", false},
		{"fall after fold", "2027-10-31", "03:30", true},
		{"new year", "2028-01-01", "00:00", true},
	} {
		t.Run(tc.label, func(t *testing.T) {
			_, ok := LocalStart(date(t, tc.date), tc.time)
			if ok != tc.valid {
				t.Fatalf("timezone valid=%t, want %t", ok, tc.valid)
			}
		})
	}
	s := NewState()
	d := date(t, "2027-03-26")
	start, _ := LocalStart(d, "16:00")
	if !Available(s, start.Add(-4*time.Hour), d, d)[0].Slots[0].Available {
		t.Fatal("four hour boundary closed")
	}
	if Available(s, start.Add(-4*time.Hour+time.Second), d, d)[0].Slots[0].Available {
		t.Fatal("four hours minus one second left open")
	}
	now := instant(t, "2027-03-26T23:30:00Z")
	today := Today(now)
	if today.Format(DateLayout) != "2027-03-27" || Monday(today).Format(DateLayout) != "2027-03-22" {
		t.Fatal("unexpected Oslo calendar date")
	}
	for i := range s.Weekly {
		s.Weekly[i] = []string{"12:00"}
	}
	horizon := today.AddDate(0, 0, 364)
	days := Available(s, now, horizon, horizon.AddDate(0, 0, 1))
	if days[0].Status != "free" || days[1].Status != "closed" {
		t.Fatal("incorrect booking horizon")
	}
	d = date(t, "2027-03-28")
	start, _ = LocalStart(d, "01:30")
	if start.Add(Duration).In(Oslo).Format("15:04") != "03:30" {
		t.Fatal("duration must use real elapsed time")
	}
}
func TestCrossDayConflictsAndBlocks(t *testing.T) {
	s := NewState()
	s.Weekly[5] = []string{"23:45"}
	s.Weekly[6] = []string{"00:15", "00:45", "13:00"}
	first, last := date(t, "2027-03-26"), date(t, "2027-03-27")
	now := instant(t, "2027-03-26T12:00:00Z")
	start, _ := LocalStart(first, "23:45")
	s.Bookings = []Booking{{Status: "confirmed", StartAt: start, EndAt: start.Add(Duration)}}
	days := Available(s, now, first, last)
	if days[0].Status != "busy" || days[1].Status != "partial" || days[1].Slots[0].Available || !days[1].Slots[1].Available {
		t.Fatalf("bad overlap result: %+v", days)
	}
	s.Blocks = []Block{{Date: "2027-03-27", Active: true, Reason: "Отпуск"}}
	if got := Available(s, now, last, last)[0]; got.Status != "closed" || len(got.Slots) != 0 {
		t.Fatalf("blocked day %+v", got)
	}
	s.Blocks[0].Active = false
	s.Bookings[0].Status = "cancelled"
	if got := Available(s, now, last, last)[0]; got.Status != "free" {
		t.Fatalf("released day %+v", got)
	}
}
func TestWeeklyNormalization(t *testing.T) {
	w := DefaultWeekly().View()
	w["0"] = []string{"23:59", "00:00", "00:00"}
	result, err := NormalizeWeekly(w)
	if err != nil || len(result[0]) != 2 || result[0][0] != "00:00" {
		t.Fatalf("normalization %v %v", result, err)
	}
	w["0"] = []string{"24:00"}
	if _, err := NormalizeWeekly(w); err == nil {
		t.Fatal("invalid time accepted")
	}
	delete(w, "6")
	if _, err := NormalizeWeekly(w); err == nil {
		t.Fatal("partial weekly accepted")
	}
}

func TestPhoneContactAndLessonFormat(t *testing.T) {
	for _, raw := range []string{"+47 400 12 345", "400-12-345", "0047(400)12345"} {
		input := BookingInput{Date: "2027-03-26", Time: "17:30", Name: "Учень", Phone: raw, Mode: "inperson"}
		if err := input.Normalize(); err != nil || input.Phone != "+4740012345" {
			t.Fatalf("phone: %q %v", input.Phone, err)
		}
	}
	input := BookingInput{Date: "2027-03-26", Time: "17:30", Name: "Учень", Phone: "+470000", Mode: "inperson"}
	if err := input.Normalize(); err == nil {
		t.Fatal("invalid phone accepted")
	}
}
