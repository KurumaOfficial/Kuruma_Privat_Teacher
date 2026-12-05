package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"slices"
	"strings"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
	"ivankhm.com/kuruma-tutor/internal/store"
)

type SMTP struct {
	Address, Mode, Username, Password, From string
}
type Telegram struct {
	Token, ChatID string
	client        *http.Client
}

func NewTelegram(token, chat string) Telegram {
	return Telegram{token, chat, &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type Delivery struct {
	SMTP     SMTP
	Resend   Resend
	Telegram Telegram
	BaseURL  string
}

func (d Delivery) Enabled(kind string) bool {
	switch kind {
	case "email_confirmation", "email_cancellation", domain.EmailReminder:
		return d.Resend.enabled() || d.SMTP.Address != ""
	case "telegram_booking", "telegram_cancellation", domain.TelegramReminder:
		return d.Telegram.Token != "" && d.Telegram.ChatID != ""
	default:
		return false
	}
}
func (d Delivery) Send(ctx context.Context, event domain.Event, b domain.Booking) error {
	switch event.Kind {
	case "email_confirmation", "email_cancellation", domain.EmailReminder:
		email, err := bookingEmail(b, d.BaseURL, event.Kind)
		if err != nil {
			return errors.New("email rendering")
		}
		if d.Resend.enabled() {
			return d.Resend.send(ctx, b.Email, event.ID, email)
		}
		return d.SMTP.send(ctx, b.Email, email)
	case "telegram_booking", "telegram_cancellation", domain.TelegramReminder:
		return d.Telegram.call(ctx, "sendMessage", map[string]any{
			"chat_id":              d.Telegram.ChatID,
			"text":                 telegramBookingText(b, d.BaseURL, event.Kind),
			"parse_mode":           "HTML",
			"link_preview_options": map[string]bool{"is_disabled": true},
		}, nil)
	default:
		return errors.New("unknown event")
	}
}

func telegramBookingText(b domain.Booking, baseURL, kind string) string {
	marker, title := "🟢", "Новая запись"
	switch kind {
	case "telegram_cancellation":
		marker, title = "🟠", "Запись отменена"
	case domain.TelegramReminder:
		marker, title = "🔔", "Скоро занятие"
	}
	mode := "Не указан"
	switch b.Mode {
	case "online":
		mode = "Онлайн"
	case "inperson":
		mode = "Очно"
	}
	lang := "Не указан"
	switch b.Lang {
	case "uk":
		lang = "Украинский (uk)"
	case "ru":
		lang = "Русский (ru)"
	case "en":
		lang = "Английский (en)"
	case "nb":
		lang = "Норвежский, букмол (nb)"
	}
	start, end := b.StartAt.In(domain.Oslo), b.EndAt.In(domain.Oslo)
	return fmt.Sprintf(`%s <b>%s</b>
<i>KURUMA Tutor</i>

<b>%s, %s–%s</b> · Europe/Oslo

<b>Ученик</b>  %s
<b>Формат</b>  %s
<b>Язык заявки</b>  %s
<b>Номер записи</b>  <code>%s</code>

<a href="%s/admin">Открыть кабинет ›</a>`,
		marker, title, start.Format("02.01.2006"), start.Format("15:04"), end.Format("15:04"),
		html.EscapeString(b.Name), mode, lang, html.EscapeString(fmt.Sprintf("%.12s", b.ID)), html.EscapeString(baseURL))
}

func (t Telegram) call(ctx context.Context, method string, input, output any) error {
	body, err := json.Marshal(input)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.telegram.org/bot"+t.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram configuration")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := t.client.Do(req)
	if err != nil {
		return errors.New("telegram connection")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("telegram HTTP %d", res.StatusCode)
	}
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope) != nil || !envelope.OK {
		return errors.New("telegram response")
	}
	if output != nil {
		return json.Unmarshal(envelope.Result, output)
	}
	return nil
}
func (t Telegram) Pair(ctx context.Context, code string) (int64, error) {
	if len(code) < 16 || len(code) > 120 || strings.ContainsAny(code, " \t\r\n") {
		return 0, errors.New("TELEGRAM_PAIR_CODE must contain 16–120 characters without spaces")
	}
	var result []struct {
		Message struct {
			Text string `json:"text"`
			Chat struct {
				ID   int64  `json:"id"`
				Type string `json:"type"`
			} `json:"chat"`
		} `json:"message"`
	}
	if err := t.call(ctx, "getUpdates", map[string]any{"allowed_updates": []string{"message"}, "limit": 100}, &result); err != nil {
		return 0, err
	}
	var id int64
	for _, update := range result {
		if update.Message.Chat.Type == "private" && update.Message.Text == "/start "+code {
			if id != 0 && id != update.Message.Chat.ID {
				return 0, errors.New("pairing code was used by multiple chats")
			}
			id = update.Message.Chat.ID
		}
	}
	if id == 0 {
		return 0, errors.New("no matching private Telegram message")
	}
	return id, nil
}

func (s SMTP) send(ctx context.Context, to string, email emailMessage) error {
	host, _, err := net.SplitHostPort(s.Address)
	if err != nil {
		return errors.New("smtp configuration")
	}
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{Timeout: 6 * time.Second}
	var conn net.Conn
	if s.Mode == "tls" {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsConfig}).DialContext(ctx, "tcp", s.Address)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", s.Address)
	}
	if err != nil {
		return errors.New("smtp connection")
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return errors.New("smtp greeting")
	}
	defer client.Close()
	if s.Mode == "starttls" {
		if err = client.StartTLS(tlsConfig); err != nil {
			return errors.New("smtp TLS required")
		}
	}
	if s.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", s.Username, s.Password, host)); err != nil {
			return errors.New("smtp authentication")
		}
	}
	sender, err := mail.ParseAddress(s.From)
	if err != nil {
		return errors.New("smtp sender")
	}
	if err = client.Mail(sender.Address); err != nil {
		return errors.New("smtp sender rejected")
	}
	if err = client.Rcpt(to); err != nil {
		return errors.New("smtp recipient rejected")
	}
	msg, err := email.mimeMessage(sender.String(), to, time.Now())
	if err != nil {
		return errors.New("smtp message encoding")
	}
	writer, err := client.Data()
	if err != nil {
		return errors.New("smtp DATA rejected")
	}
	if _, err = writer.Write(msg); err != nil {
		return errors.New("smtp delivery")
	}
	if err = writer.Close(); err != nil {
		return errors.New("smtp acceptance unknown")
	}
	return nil
}

func NewEvent(id, kind string, enabled bool, at time.Time) domain.Event {
	e := domain.Event{ID: id + ":" + kind, BookingID: id, Kind: kind, Status: "disabled", UpdatedAt: at.UTC()}
	if enabled {
		e.Status = "pending"
		e.NextAt = at.UTC()
	}
	return e
}

type Sender interface {
	Enabled(string) bool
	Send(context.Context, domain.Event, domain.Booking) error
}

// Run is single threaded. The outbox is retried after restart; a transport can
// acknowledge a message immediately before a crash, so duplicate delivery is possible.
func Run(ctx context.Context, repo store.Repository, sender Sender, wake <-chan struct{}, logger *slog.Logger) {
	for ctx.Err() == nil {
		worked, next := deliverOne(ctx, repo, sender, logger, time.Now)
		if worked {
			continue
		}
		wait := 15 * time.Second
		if !next.IsZero() {
			wait = min(wait, max(0, time.Until(next)))
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-wake:
			timer.Stop()
		}
	}
}

func deliverOne(ctx context.Context, repo store.Repository, sender Sender, logger *slog.Logger, clock func() time.Time) (bool, time.Time) {
	if !repo.Ready() {
		return false, time.Time{}
	}
	state, err := repo.Read()
	if err != nil {
		return false, time.Time{}
	}
	now := clock().UTC()
	emailEnabled, telegramEnabled := sender.Enabled(domain.EmailReminder), sender.Enabled(domain.TelegramReminder)
	due, next := dueReminders(state, now, emailEnabled, telegramEnabled)
	if len(due) > 0 {
		saveCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
		state, err = repo.Update(saveCtx, func(current *domain.State) (bool, error) {
			due, next = dueReminders(current, clock().UTC(), emailEnabled, telegramEnabled)
			current.Events = append(current.Events, due...)
			return len(due) > 0, nil
		})
		cancel()
		if err != nil {
			logger.Warn("reminder_queue_unavailable")
			return false, time.Time{}
		}
	}
	now = clock().UTC()
	for _, e := range state.Events {
		if (e.Status != "pending" && e.Status != "failed") || e.NextAt.IsZero() || !sender.Enabled(e.Kind) {
			continue
		}
		if e.NextAt.After(now) {
			next = earlier(next, e.NextAt)
			continue
		}
		i := slices.IndexFunc(state.Bookings, func(b domain.Booking) bool { return b.ID == e.BookingID })
		if i < 0 {
			continue
		}
		result := e
		result.UpdatedAt = now
		result.NextAt = time.Time{}
		result.Status = "disabled"
		booking := state.Bookings[i]
		statusMatches := (e.Kind != "email_confirmation" || booking.Status == "confirmed") &&
			(e.Kind != "email_cancellation" || booking.Status == "cancelled")
		timeout := 10 * time.Second
		if e.IsReminder() {
			remaining := booking.StartAt.Sub(clock())
			timeout = min(timeout, remaining)
			statusMatches = booking.Status == "confirmed" && remaining > 0 &&
				(e.Kind != domain.EmailReminder || booking.Email != "")
		}
		if statusMatches {
			sendCtx, cancel := context.WithTimeout(ctx, timeout)
			err := sender.Send(sendCtx, e, booking)
			cancel()
			result.UpdatedAt = clock().UTC()
			result.Attempts++
			result.Status = "sent"
			if err != nil {
				result.Status = "failed"
				if result.Attempts < 6 {
					retry := result.UpdatedAt.Add(time.Minute * time.Duration(1<<(result.Attempts-1)))
					if !e.IsReminder() || retry.Before(booking.StartAt) {
						result.NextAt = retry
					}
				}
				logger.Warn("notification_delivery_failed", "kind", e.Kind, "attempt", result.Attempts, "reason", err.Error())
			}
		}
		// Record the result even during a graceful shutdown if delivery already ran.
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
		_, err := repo.Update(saveCtx, func(s *domain.State) (bool, error) {
			at := slices.IndexFunc(s.Events, func(current domain.Event) bool { return current.ID == e.ID })
			if at < 0 || s.Events[at] != e {
				return false, nil
			}
			s.Events[at] = result
			return true, nil
		})
		cancel()
		if err != nil {
			logger.Warn("notification_status_unavailable", "kind", e.Kind)
			return false, time.Time{}
		}
		return true, time.Time{}
	}
	return false, next
}
