package site

import (
	"context"
	"crypto/subtle"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v3"
	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/notify"
)

var calendarName = regexp.MustCompile(`^[0-9a-f]{48}\.ics$`)

func equalSecret(a, b string) bool {
	return b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
func strconvItoa(n int) string { return strconv.Itoa(n) }

func (s *server) availability(c fiber.Ctx) error {
	from, err := domain.ParseDate(c.Query("from"))
	if err != nil {
		return err
	}
	to, err := domain.ParseDate(c.Query("to"))
	if err != nil {
		return err
	}
	if to.Before(from) || to.After(from.AddDate(0, 0, 181)) {
		return domain.Invalid("Укажите диапазон до 182 дней включительно.")
	}
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"days": domain.Available(state, s.cfg.Now(), from, to)})
}

func (s *server) book(c fiber.Ctx) error {
	key := c.Get("Idempotency-Key")
	if len(key) == 0 || len(key) > 128 || strings.ContainsFunc(key, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) {
		return domain.Invalid("Для записи требуется действительный ключ запроса.")
	}
	var input domain.BookingInput
	if err := readJSON(c, &input); err != nil {
		return err
	}
	if err := input.Normalize(); err != nil {
		return err
	}
	id := domain.BookingID(s.cfg.BookingSecret, key)
	hash := domain.PayloadHash(input)
	var booking domain.Booking
	created := false
	ctx, cancel := context.WithTimeout(c.Context(), 14*time.Second)
	defer cancel()
	state, err := s.repo.Update(ctx, func(state *domain.State) (bool, error) {
		for _, b := range state.Bookings {
			if b.ID != id {
				continue
			}
			if b.PayloadHash != hash || b.Status != "confirmed" {
				return false, domain.ErrIdempotency
			}
			booking = b
			return false, nil
		}
		now := s.cfg.Now().UTC()
		date, _ := domain.ParseDate(input.Date)
		day := domain.Available(state, now, date, date)[0]
		i := slices.IndexFunc(day.Slots, func(slot domain.Slot) bool { return slot.Time == input.Time && slot.Available })
		if i < 0 {
			return false, domain.ErrConflict
		}
		slot := day.Slots[i]
		booking = domain.Booking{BookingInput: input, ID: id, StartAt: slot.StartAt, EndAt: slot.EndAt, Status: "confirmed", CreatedAt: now, PayloadHash: hash, CalendarToken: domain.RandomToken(24)}
		state.Bookings = append(state.Bookings, booking)
		state.Events = append(state.Events,
			notify.NewEvent(id, "email_confirmation", input.Email != "" && s.cfg.Delivery.Enabled("email_confirmation"), now),
			notify.NewEvent(id, "telegram_booking", s.cfg.Delivery.Enabled("telegram_booking"), now),
		)
		created = true
		return true, nil
	})
	if err != nil {
		return err
	}
	if created {
		c.Status(fiber.StatusCreated)
		s.notify()
	}
	return c.JSON(state.Confirmation(booking))
}
func (s *server) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *server) calendar(c fiber.Ctx) error {
	name := c.Params("file")
	if !calendarName.MatchString(name) {
		return fiber.ErrNotFound
	}
	token := strings.TrimSuffix(name, ".ics")
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	for _, b := range state.Bookings {
		if b.CalendarToken != token || b.Status != "confirmed" {
			continue
		}
		c.Set(fiber.HeaderContentType, "text/calendar; charset=utf-8")
		c.Set(fiber.HeaderContentDisposition, `attachment; filename="kuruma-tutor.ics"`)
		return c.SendString(ics(b))
	}
	return fiber.ErrNotFound
}
func foldCalendarLine(line string) string {
	var out strings.Builder
	length := 0
	for _, r := range line {
		size := len(string(r))
		if length+size > 75 {
			out.WriteString("\r\n ")
			length = 1
		}
		out.WriteRune(r)
		length += size
	}
	return out.String()
}
func calendarText(value string) string {
	return strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r\n", "\\n", "\n", "\\n", "\r", "\\n").Replace(value)
}
func ics(b domain.Booking) string {
	const utc = "20060102T150405Z"
	summary := "Индивидуальное занятие"
	switch b.Lang {
	case "uk":
		summary = "Індивідуальне заняття"
	case "en":
		summary = "Private lesson"
	case "nb":
		summary = "Privattime"
	}
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//Kuruma Tutor//Booking//RU", "CALSCALE:GREGORIAN", "BEGIN:VEVENT",
		"UID:" + b.ID + "@ivankhm.com", "DTSTAMP:" + b.CreatedAt.UTC().Format(utc), "DTSTART:" + b.StartAt.UTC().Format(utc), "DTEND:" + b.EndAt.UTC().Format(utc),
		"SUMMARY:" + calendarText(summary+" · KURUMA Tutor"), "STATUS:CONFIRMED", "END:VEVENT", "END:VCALENDAR",
	}
	for i, line := range lines {
		lines[i] = foldCalendarLine(line)
	}
	return fmt.Sprint(strings.Join(lines, "\r\n"), "\r\n")
}
