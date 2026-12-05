package notify

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/textproto"
	"strings"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

//go:embed confirmation.html
var confirmationHTML string

var confirmationTemplate = template.Must(template.New("confirmation").Parse(confirmationHTML))

type emailMessage struct {
	Subject string
	Text    string
	HTML    string
}

type emailCopy struct {
	confirmed, cancelled, confirmation, cancellation string
	reminder, upcoming                               string
	category, hello, reserved, removed, dateTime     string
	at, duration, online, inPerson, calendar         string
	schedule, rebook, daySuffix                      string
	months                                           [12]string
}

var bookingEmailCopy = map[string]emailCopy{
	"ru": {
		confirmed: "Запись подтверждена", cancelled: "Запись отменена",
		confirmation: "Подтверждение записи", cancellation: "Отмена записи",
		reminder: "Напоминание о занятии", upcoming: "Ваше занятие скоро начнётся.",
		category: "Индивидуальные занятия", hello: "Здравствуйте",
		reserved: "Ваше занятие забронировано.", removed: "Ваше занятие отменено. Вы можете выбрать другое время.",
		dateTime: "Дата и время", at: "в", duration: "Продолжительность — 60 минут",
		online: "Онлайн", inPerson: "Очно", calendar: "Добавить в календарь (.ics)",
		schedule: "Открыть расписание", rebook: "Выбрать другое время",
		months: [12]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	},
	"uk": {
		confirmed: "Запис підтверджено", cancelled: "Запис скасовано",
		confirmation: "Підтвердження запису", cancellation: "Скасування запису",
		reminder: "Нагадування про заняття", upcoming: "Ваше заняття незабаром почнеться.",
		category: "Індивідуальні заняття", hello: "Вітаємо",
		reserved: "Ваше заняття заброньовано.", removed: "Ваше заняття скасовано. Ви можете обрати інший час.",
		dateTime: "Дата й час", at: "о", duration: "Тривалість — 60 хвилин",
		online: "Онлайн", inPerson: "Очно", calendar: "Додати до календаря (.ics)",
		schedule: "Відкрити розклад", rebook: "Обрати інший час",
		months: [12]string{"січня", "лютого", "березня", "квітня", "травня", "червня", "липня", "серпня", "вересня", "жовтня", "листопада", "грудня"},
	},
	"en": {
		confirmed: "Booking confirmed", cancelled: "Booking cancelled",
		confirmation: "Booking confirmation", cancellation: "Booking cancellation",
		reminder: "Lesson reminder", upcoming: "Your lesson will start soon.",
		category: "Private lessons", hello: "Hello",
		reserved: "Your lesson is booked.", removed: "Your lesson has been cancelled. You can book another time.",
		dateTime: "Date and time", at: "at", duration: "Duration — 60 minutes",
		online: "Online", inPerson: "In person", calendar: "Add to calendar (.ics)",
		schedule: "View the schedule", rebook: "Choose another time",
		months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	},
	"nb": {
		confirmed: "Bestillingen er bekreftet", cancelled: "Timen er avbestilt",
		confirmation: "Bestillingsbekreftelse", cancellation: "Avbestilling",
		reminder: "Påminnelse om timen din", upcoming: "Timen din begynner snart.",
		category: "Privattimer", hello: "Hei",
		reserved: "Timen er reservert for deg.", removed: "Timen din er avbestilt. Du kan bestille en ny tid.",
		dateTime: "Dato og klokkeslett", at: "kl.", daySuffix: ".", duration: "Varighet — 60 minutter",
		online: "På nett", inPerson: "Ved oppmøte", calendar: "Legg til i kalenderen (.ics)",
		schedule: "Se timeplanen", rebook: "Velg et nytt tidspunkt",
		months: [12]string{"januar", "februar", "mars", "april", "mai", "juni", "juli", "august", "september", "oktober", "november", "desember"},
	},
}

func bookingEmail(b domain.Booking, baseURL, kind string) (emailMessage, error) {
	date, err := domain.ParseDate(b.Date)
	if err != nil {
		return emailMessage{}, err
	}
	lang := b.Lang
	copy, ok := bookingEmailCopy[lang]
	if !ok {
		lang, copy = "ru", bookingEmailCopy["ru"]
	}
	content := struct {
		Lang, Subject, Category, Title, Footer, Preheader, Greeting, DateLabel, DateTime string
		Details, ActionURL, ActionLabel, ScheduleURL, ScheduleLabel                      string
		Cancelled, ShowScheduleLink                                                      bool
	}{
		Lang: lang, Title: copy.confirmed, Category: copy.category, Footer: copy.confirmation,
		Greeting:  fmt.Sprintf("%s, %s! %s", copy.hello, b.Name, copy.reserved),
		DateLabel: copy.dateTime, DateTime: fmt.Sprintf("%d%s %s %d %s %s", date.Day(), copy.daySuffix, copy.months[date.Month()-1], date.Year(), copy.at, b.Time),
		Details:   "Europe/Oslo · " + copy.duration,
		ActionURL: baseURL + b.CalendarURL(), ActionLabel: copy.calendar,
		ScheduleURL: baseURL + "/?lang=" + lang, ScheduleLabel: copy.schedule,
		ShowScheduleLink: true,
	}
	switch kind {
	case "email_cancellation":
		content.Title, content.Footer = copy.cancelled, copy.cancellation
		content.Greeting = fmt.Sprintf("%s, %s! %s", copy.hello, b.Name, copy.removed)
		content.ActionURL, content.ActionLabel = content.ScheduleURL, copy.rebook
		content.Cancelled, content.ShowScheduleLink = true, false
	case domain.EmailReminder:
		content.Title, content.Footer = copy.reminder, copy.reminder
		content.Greeting = fmt.Sprintf("%s, %s! %s", copy.hello, b.Name, copy.upcoming)
		content.ActionURL, content.ActionLabel = content.ScheduleURL, copy.schedule
		content.ShowScheduleLink = false
	}
	content.Subject = content.Title + " · KURUMA Tutor"
	content.Preheader = content.Title + " · " + content.DateTime
	switch b.Mode {
	case "online":
		content.Details += " · " + copy.online
	case "inperson":
		content.Details += " · " + copy.inPerson
	}
	var html bytes.Buffer
	if err := confirmationTemplate.Execute(&html, content); err != nil {
		return emailMessage{}, err
	}
	lines := []string{
		content.Subject,
		"",
		content.Greeting,
		"",
		content.DateTime,
		content.Details,
		"",
		content.ActionLabel + ": " + content.ActionURL,
	}
	if content.ShowScheduleLink {
		lines = append(lines, content.ScheduleLabel+": "+content.ScheduleURL)
	}
	return emailMessage{
		Subject: content.Subject,
		Text:    strings.Join(lines, "\n"),
		HTML:    html.String(),
	}, nil
}

func (email emailMessage) mimeMessage(from, to string, now time.Time) ([]byte, error) {
	var body bytes.Buffer
	parts := multipart.NewWriter(&body)
	for _, alt := range []struct{ mimeType, contents string }{
		{"text/plain", email.Text},
		{"text/html", email.HTML},
	} {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Type", alt.mimeType+"; charset=UTF-8")
		header.Set("Content-Transfer-Encoding", "quoted-printable")
		part, err := parts.CreatePart(header)
		if err != nil {
			return nil, err
		}
		encoder := quotedprintable.NewWriter(part)
		if _, err := io.WriteString(encoder, alt.contents); err != nil {
			return nil, err
		}
		if err := encoder.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	var msg bytes.Buffer
	fmt.Fprintf(&msg, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/alternative; boundary=%q\r\n\r\n",
		from, to, now.UTC().Format(time.RFC1123Z), mime.QEncoding.Encode("UTF-8", email.Subject), parts.Boundary())
	msg.Write(body.Bytes())
	return msg.Bytes(), nil
}
