package store

import (
	"context"
	"os"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

func TestLiveSheets(t *testing.T) {
	sheetID := os.Getenv("KT_TEST_SPREADSHEET_ID")
	if os.Getenv("KT_LIVE_SMOKE") != "1" || sheetID == "" {
		t.Skip("requires an isolated private spreadsheet and ADC")
	}
	if sheetID == os.Getenv("GOOGLE_SPREADSHEET_ID") || sheetID == "1Gf7CA-UKz7vD5GX1VLsglGjJeZj2xpSuPSgnvoIgv7w" {
		t.Fatal("smoke test requires another spreadsheet")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := Bootstrap(ctx, sheetID); err != nil {
		t.Fatal(err)
	}
	a, err := NewSheets(ctx, sheetID)
	if err != nil {
		t.Fatal(err)
	}
	base, err := a.Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Bookings)+len(base.Blocks)+len(base.Events) != 0 {
		t.Fatal("use a fresh disposable spreadsheet")
	}
	now := time.Now().UTC()
	date := domain.Today(now).AddDate(0, 0, 7).Format(domain.DateLayout)
	const reason = "Изолированная проверка"
	_, err = a.Update(ctx, func(state *domain.State) (bool, error) {
		state.Blocks = append(state.Blocks, domain.Block{Date: date, Reason: reason, Active: true, UpdatedAt: now})
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewSheets(ctx, sheetID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := b.Read()
	if err != nil || len(state.Blocks) != 1 || !state.Blocks[0].Active || state.Blocks[0].Reason != reason {
		t.Fatal("round trip failed")
	}
}
