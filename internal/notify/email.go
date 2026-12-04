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

func bookingEmail(b domain.Booking, baseURL string) (emailMessage, error) {
	date, err := domain.ParseDate(b.Date)
	if err != nil {
		return emailMessage{}, err
	}
	months := [...]string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	content := struct {
		Date, Time, Mode, Name, CalendarURL, HomeURL string
	}{
		Date:        fmt.Sprintf("%d %s %d", date.Day(), months[date.Month()-1], date.Year()),
		Time:        b.Time,
		Name:        b.Name,
		CalendarURL: baseURL + b.CalendarURL(),
		HomeURL:     baseURL + "/",
	}
	switch b.Mode {
	case "online":
		content.Mode = "Онлайн"
	case "inperson":
		content.Mode = "Очно"
	}
	var html bytes.Buffer
	if err := confirmationTemplate.Execute(&html, content); err != nil {
		return emailMessage{}, err
	}
	lines := []string{
		"Запись подтверждена · KURUMA Tutor",
		"",
		fmt.Sprintf("Здравствуйте, %s! Ваше занятие забронировано.", content.Name),
		"",
		fmt.Sprintf("%s в %s (Europe/Oslo)", content.Date, content.Time),
		"Продолжительность — 60 минут",
	}
	if content.Mode != "" {
		lines = append(lines, "Формат — "+content.Mode)
	}
	lines = append(lines, "", "Добавить в календарь: "+content.CalendarURL, "Открыть расписание: "+content.HomeURL)
	return emailMessage{
		Subject: "Запись подтверждена · KURUMA Tutor",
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
