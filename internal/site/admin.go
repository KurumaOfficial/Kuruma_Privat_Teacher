package site

import (
	"bytes"
	"context"
	"encoding/csv"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/gofiber/fiber/v3"
	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/notify"
)

func (s *server) adminBookings(c fiber.Ctx) error {
	filter := c.Query("filter", "all")
	if filter != "future" && filter != "all" {
		return domain.Invalid("Выберите корректный фильтр.")
	}
	query, err := domain.Text(c.Query("q"), 0, 180, false)
	if err != nil {
		return err
	}
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"bookings": state.ActiveBookings(s.cfg.Now(), filter, strings.ToLower(query))})
}
func (s *server) cancelBooking(c fiber.Ctx) error {
	id := c.Params("id")
	if len(id) != 64 {
		return domain.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(c.Context(), 14*time.Second)
	defer cancel()
	changed := false
	_, err := s.repo.Update(ctx, func(state *domain.State) (bool, error) {
		i := slices.IndexFunc(state.Bookings, func(b domain.Booking) bool { return b.ID == id })
		if i < 0 {
			return false, domain.ErrNotFound
		}
		b := &state.Bookings[i]
		if b.Status == "cancelled" {
			return false, nil
		}
		now := s.cfg.Now().UTC()
		b.Status = "cancelled"
		b.CancelledAt = now
		state.Events = append(state.Events, notify.NewEvent(b.ID, "telegram_cancellation", s.cfg.Delivery.Enabled("telegram_cancellation"), now))
		if b.Email != "" {
			state.Events = append(state.Events, notify.NewEvent(b.ID, "email_cancellation", s.cfg.Delivery.Enabled("email_cancellation"), now))
		}
		changed = true
		return true, nil
	})
	if err != nil {
		return err
	}
	if changed {
		s.notify()
	}
	return c.SendStatus(fiber.StatusNoContent)
}
func (s *server) summary(c fiber.Ctx) error {
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	now := s.cfg.Now()
	today := domain.Today(now)
	week := domain.Monday(today)
	weekEnd := week.AddDate(0, 0, 7).Format(domain.DateLayout)
	weekStart := week.Format(domain.DateLayout)
	active := state.ActiveBookings(now, "all", "")
	upcoming, open, blocked := 0, 0, 0
	for _, b := range active {
		if !b.StartAt.Before(now) && b.Date >= weekStart && b.Date < weekEnd {
			upcoming++
		}
	}
	for _, day := range domain.Available(state, now, today, today.AddDate(0, 0, 13)) {
		for _, slot := range day.Slots {
			if slot.Available {
				open++
			}
		}
	}
	for _, block := range state.Blocks {
		if block.Active {
			blocked++
		}
	}
	return c.JSON(fiber.Map{"total": len(active), "weekUpcoming": upcoming, "openSlots14Days": open, "blockedDates": blocked})
}
func (s *server) getWeekly(c fiber.Ctx) error {
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	return c.JSON(fiber.Map{"weekly": state.Weekly.View()})
}
func (s *server) setWeekly(c fiber.Ctx) error {
	var input struct {
		Weekly map[string][]string `json:"weekly"`
	}
	if err := readJSON(c, &input); err != nil {
		return err
	}
	weekly, err := domain.NormalizeWeekly(input.Weekly)
	if err != nil {
		return err
	}
	return s.edit(c, func(state *domain.State) (bool, error) {
		same := true
		for i, slots := range weekly {
			if !slices.Equal(slots, state.Weekly[i]) {
				same = false
				break
			}
		}
		if same {
			return false, nil
		}
		state.Weekly = weekly
		return true, nil
	})
}
func (s *server) getBlocks(c fiber.Ctx) error {
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	blocks := make([]domain.Block, 0)
	for _, block := range state.Blocks {
		if block.Active {
			blocks = append(blocks, block)
		}
	}
	slices.SortFunc(blocks, func(a, b domain.Block) int { return strings.Compare(a.Date, b.Date) })
	return c.JSON(fiber.Map{"blocks": blocks})
}
func (s *server) setBlock(c fiber.Ctx) error {
	d, err := domain.ParseDate(c.Params("date"))
	if err != nil {
		return err
	}
	date := d.Format(domain.DateLayout)
	var input struct {
		Reason string `json:"reason"`
	}
	if err := readJSON(c, &input); err != nil {
		return err
	}
	reason, err := domain.Text(input.Reason, 0, 90, false)
	if err != nil {
		return err
	}
	if reason == "" {
		reason = "Выходной"
	}
	return s.edit(c, func(state *domain.State) (bool, error) {
		now := s.cfg.Now().UTC()
		if d.Before(domain.Today(now)) {
			return false, domain.Invalid("Прошедшую дату закрыть нельзя.")
		}
		i := slices.IndexFunc(state.Blocks, func(b domain.Block) bool { return b.Date == date })
		block := domain.Block{Date: date, Reason: reason, Active: true, UpdatedAt: now}
		if i < 0 {
			state.Blocks = append(state.Blocks, block)
			return true, nil
		}
		if state.Blocks[i].Active && state.Blocks[i].Reason == reason {
			return false, nil
		}
		state.Blocks[i] = block
		return true, nil
	})
}
func (s *server) removeBlock(c fiber.Ctx) error {
	date := c.Params("date")
	if _, err := domain.ParseDate(date); err != nil {
		return err
	}
	return s.edit(c, func(state *domain.State) (bool, error) {
		i := slices.IndexFunc(state.Blocks, func(b domain.Block) bool { return b.Date == date && b.Active })
		if i < 0 {
			return false, nil
		}
		state.Blocks[i].Active = false
		state.Blocks[i].UpdatedAt = s.cfg.Now().UTC()
		return true, nil
	})
}
func (s *server) edit(c fiber.Ctx, fn func(*domain.State) (bool, error)) error {
	ctx, cancel := context.WithTimeout(c.Context(), 14*time.Second)
	defer cancel()
	if _, err := s.repo.Update(ctx, fn); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}
func (s *server) resetDemo(c fiber.Ctx) error {
	return s.edit(c, func(st *domain.State) (bool, error) { *st = *domain.NewState(); return true, nil })
}

func escapeCell(raw string) string {
	trimmed := strings.TrimLeftFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || r == '\uFEFF' || r == '\u200B' })
	if strings.HasPrefix(raw, "\t") || strings.HasPrefix(raw, "\r") || strings.HasPrefix(raw, "\n") ||
		(trimmed != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(trimmed)[0])) {
		return "'" + raw
	}
	return raw
}
func (s *server) csv(c fiber.Ctx) error {
	state, err := s.repo.Read()
	if err != nil {
		return err
	}
	var output bytes.Buffer
	output.WriteString("\xEF\xBB\xBF")
	csv := csv.NewWriter(&output)
	csv.UseCRLF = true
	contacts := c.Query("include") == "contact"
	header := []string{"Дата", "Время", "Имя", "Email", "Тема", "Комментарий", "Демо"}
	if contacts {
		header = append(header, "Телефон", "Формат")
	}
	_ = csv.Write(header)
	for _, b := range state.ActiveBookings(s.cfg.Now(), "all", "") {
		demo := "Нет"
		if s.cfg.Demo {
			demo = "Да"
		}
		row := []string{b.Date, b.Time, escapeCell(b.Name), escapeCell(b.Email), escapeCell(b.Topic), escapeCell(b.Note), demo}
		if contacts {
			row = append(row, escapeCell(b.Phone), b.Mode)
		}
		_ = csv.Write(row)
	}
	csv.Flush()
	if err := csv.Error(); err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "text/csv; charset=utf-8")
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="kuruma-bookings.csv"`)
	return c.Send(output.Bytes())
}
