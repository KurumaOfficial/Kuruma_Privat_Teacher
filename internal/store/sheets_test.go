package store

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

type mockTab struct {
	Name    string
	Rows    [][]string
	Columns int
}
type mockSheets struct {
	mu      sync.Mutex
	tabs    map[int]mockTab
	failure string
	writes  int
}

func (m *mockSheets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		if r.URL.Path == "/worksheet/values:batchGet" {
			ranges := r.URL.Query()["ranges"]
			results := []fields{}
			for _, value := range ranges {
				title, area, _ := strings.Cut(value, "!")
				var rows [][]string
				for _, tab := range m.tabs {
					if tab.Name == title {
						rows = tab.Rows
						break
					}
				}
				if area == "A2:C2" && len(rows) > 1 {
					rows = rows[1:2]
				}
				if area == "A1:N1" && len(rows) > 0 {
					rows = rows[:1]
				}
				if m.failure == "offline" {
					w.WriteHeader(503)
					return
				}
				results = append(results, fields{"values": rows})
			}
			_ = json.NewEncoder(w).Encode(fields{"valueRanges": results})
			return
		}
		results := []fields{}
		for id, tab := range m.tabs {
			results = append(results, fields{"properties": fields{"sheetId": id, "title": tab.Name, "gridProperties": fields{"columnCount": tab.Columns}}})
		}
		_ = json.NewEncoder(w).Encode(fields{"sheets": results})
		return
	}
	var batch struct{ Requests []map[string]json.RawMessage }
	if r.URL.Path != "/worksheet:batchUpdate" || json.NewDecoder(r.Body).Decode(&batch) != nil {
		w.WriteHeader(400)
		return
	}
	m.writes++
	if m.failure == "offline" || m.failure == "quota" {
		w.WriteHeader(429)
		return
	}
	copyTabs := make(map[int]mockTab, len(m.tabs))
	for id, tab := range m.tabs {
		tab.Rows = slices.Clone(tab.Rows)
		copyTabs[id] = tab
	}
	for _, request := range batch.Requests {
		for kind, raw := range request {
			switch kind {
			case "addSheet":
				var payload struct {
					Properties struct {
						SheetID        int
						Title          string
						GridProperties struct{ ColumnCount int }
					}
				}
				_ = json.Unmarshal(raw, &payload)
				id := payload.Properties.SheetID
				if _, ok := copyTabs[id]; ok {
					w.WriteHeader(400)
					return
				}
				copyTabs[id] = mockTab{Name: payload.Properties.Title, Columns: payload.Properties.GridProperties.ColumnCount}
			case "duplicateSheet":
				var payload struct {
					SourceSheetID, NewSheetID int
					NewSheetName              string
				}
				_ = json.Unmarshal(raw, &payload)
				source, ok := copyTabs[payload.SourceSheetID]
				if _, exists := copyTabs[payload.NewSheetID]; !ok || exists {
					w.WriteHeader(400)
					return
				}
				source.Name = payload.NewSheetName
				copyTabs[payload.NewSheetID] = source
			case "deleteSheet":
				var payload struct{ SheetID int }
				_ = json.Unmarshal(raw, &payload)
				if _, ok := copyTabs[payload.SheetID]; !ok {
					w.WriteHeader(400)
					return
				}
				delete(copyTabs, payload.SheetID)
			case "updateCells":
				var payload struct {
					Start struct{ SheetID, RowIndex int }
					Rows  []struct {
						Values []struct{ UserEnteredValue struct{ StringValue *string } }
					}
				}
				_ = json.Unmarshal(raw, &payload)
				tab, ok := copyTabs[payload.Start.SheetID]
				if !ok || len(payload.Rows) != 1 {
					w.WriteHeader(400)
					return
				}
				values := make([]string, 0, len(payload.Rows[0].Values))
				for _, value := range payload.Rows[0].Values {
					if value.UserEnteredValue.StringValue == nil {
						w.WriteHeader(400)
						return
					}
					values = append(values, *value.UserEnteredValue.StringValue)
				}
				row := payload.Start.RowIndex
				for len(tab.Rows) <= row {
					tab.Rows = append(tab.Rows, nil)
				}
				tab.Rows[row] = values
				copyTabs[payload.Start.SheetID] = tab
			case "updateSheetProperties":
				var payload struct {
					Properties struct {
						SheetID        int
						GridProperties struct{ ColumnCount int }
					}
				}
				_ = json.Unmarshal(raw, &payload)
				if cols := payload.Properties.GridProperties.ColumnCount; cols > 0 {
					tab := copyTabs[payload.Properties.SheetID]
					tab.Columns = cols
					copyTabs[payload.Properties.SheetID] = tab
				}
			case "appendDimension":
			default:
				w.WriteHeader(400)
				return
			}
		}
	}
	m.tabs = copyTabs
	if m.failure == "lost" {
		m.failure = ""
		w.WriteHeader(502)
		return
	}
	_, _ = w.Write([]byte("{}"))
}

func TestSheetsContactMigrationPreservesLegacyRows(t *testing.T) {
	google := &mockSheets{tabs: make(map[int]mockTab)}
	host := httptest.NewServer(google)
	defer host.Close()
	api := &sheetsAPI{client: host.Client(), base: host.URL + "/worksheet"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := api.bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	ids, err := api.layout(ctx)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 3, 26, 16, 30, 0, 0, time.UTC)
	input := domain.BookingInput{Date: "2027-03-26", Time: "17:30", Name: "Legacy", Email: "legacy@example.com"}
	b := domain.Booking{ID: strings.Repeat("a", 64), CalendarToken: strings.Repeat("c", 48), StartAt: start, EndAt: start.Add(time.Hour),
		CreatedAt: start.Add(-10 * time.Hour), Status: "confirmed", BookingInput: input, PayloadHash: domain.PayloadHash(input)}
	google.mu.Lock()
	marker := google.tabs[ids[meta]]
	marker.Rows[1][0] = previousSchema
	tab := google.tabs[ids[bookings]]
	tab.Columns = 14
	tab.Rows = [][]string{slices.Clone(headers[bookings][:14]), bookingRow(b)[:14]}
	google.tabs[ids[bookings]] = tab
	google.failure = "lost"
	google.mu.Unlock()
	if err := api.bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	loaded, err := api.load(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.state.Bookings) != 1 || loaded.state.Bookings[0] != b {
		t.Fatal("legacy booking changed during migration")
	}
	google.mu.Lock()
	defer google.mu.Unlock()
	if google.tabs[ids[bookings]].Columns != 16 {
		t.Fatal("missing migrated columns")
	}
}
func TestSheetsBootstrapAndAmbiguousWrite(t *testing.T) {
	google := &mockSheets{tabs: map[int]mockTab{0: {Name: "Owner data", Rows: [][]string{{"keep"}}}}}
	host := httptest.NewServer(google)
	defer host.Close()
	api := &sheetsAPI{client: host.Client(), base: host.URL + "/worksheet"}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := api.bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if err := api.bootstrap(ctx); err != nil {
		t.Fatal(err)
	}
	if google.writes != 1 || google.tabs[0].Rows[0][0] != "keep" {
		t.Fatal("bootstrap used extra writes or touched another tab")
	}
	repo, err := OpenSheets(ctx, api)
	if err != nil {
		t.Fatal(err)
	}

	google.failure = "lost"
	recorded := time.Date(2027, 3, 26, 16, 30, 0, 0, time.UTC)
	b := domain.Booking{ID: strings.Repeat("a", 64), CalendarToken: strings.Repeat("b", 48), StartAt: recorded, EndAt: recorded.Add(time.Hour),
		CreatedAt: recorded.Add(-10 * time.Hour), Status: "confirmed", BookingInput: domain.BookingInput{Date: "2027-03-26", Time: "17:30", Name: "Тест", Email: "qa@example.com", Topic: "=1+1"}}
	b.PayloadHash = domain.PayloadHash(b.BookingInput)
	writes := google.writes
	state, err := repo.Update(ctx, func(s *domain.State) (bool, error) {
		s.Bookings = append(s.Bookings, b)
		return true, nil
	})
	if err != nil || len(state.Bookings) != 1 || google.writes != writes+1 {
		t.Fatalf("lost response not reconciled: %v", err)
	}

	google.failure = "offline"
	_, err = repo.Update(ctx, func(s *domain.State) (bool, error) {
		s.Blocks = append(s.Blocks, domain.Block{Date: "2027-03-30", Reason: "Contact Google", Active: true, UpdatedAt: recorded})
		return true, nil
	})
	if !errors.Is(err, domain.ErrUnavailable) || repo.Ready() {
		t.Fatal("ambiguous write should make storage unavailable")
	}
	if _, err := repo.Read(); err == nil {
		t.Fatal("ambiguous snapshot was served")
	}
	stale := repo.pending
	google.failure = ""
	repo.Refresh(ctx)
	state, err = repo.Read()
	if err != nil || !repo.Ready() || len(state.Blocks) != 1 {
		t.Fatalf("guarded recovery failed: %v", err)
	}
	if err := api.write(ctx, repo.layout, stale); err == nil {
		t.Fatal("late duplicate commit passed the retired fence")
	}

	restarted, err := OpenSheets(ctx, api)
	if err != nil {
		t.Fatal(err)
	}
	state, err = restarted.Read()
	if err != nil || len(state.Bookings) != 1 || len(state.Blocks) != 1 || state.Bookings[0].Topic != "=1+1" {
		t.Fatal("Sheets persistence or raw values were lost after restart")
	}
}
