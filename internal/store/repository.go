package store

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"ivankhm.com/kuruma-tutor/internal/domain"
)

type Repository interface {
	Read() (*domain.State, error)
	Update(context.Context, func(*domain.State) (bool, error)) (*domain.State, error)
	Ready() bool
	Refresh(context.Context)
}

type version struct {
	state *domain.State
	guard int
	token string
}
type transaction struct{ before, after version }

type Memory struct {
	mu       sync.Mutex
	snapshot atomic.Pointer[domain.State]
}

func NewMemory() *Memory {
	m := &Memory{}
	m.snapshot.Store(domain.NewState())
	return m
}
func (m *Memory) Read() (*domain.State, error) { return m.snapshot.Load(), nil }
func (m *Memory) Ready() bool                  { return true }
func (m *Memory) Refresh(context.Context)      {}
func (m *Memory) Update(ctx context.Context, edit func(*domain.State) (bool, error)) (*domain.State, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ctx.Err() != nil {
		return nil, domain.ErrUnavailable
	}
	old := m.snapshot.Load()
	next := old.Clone()
	changed, err := edit(next)
	if err != nil {
		return nil, err
	}
	if !changed {
		return old, nil
	}
	m.snapshot.Store(next)
	return next, nil
}

// Sheets serializes local writes and publishes immutable snapshots after an acknowledged
// batch. A guarded batch replaces a one-use sheet ID, fencing any late retry.
type Sheets struct {
	api      *sheetsAPI
	layout   layout
	gate     chan struct{}
	current  version
	pending  *transaction
	snapshot atomic.Pointer[domain.State]
	checked  atomic.Int64
}

func OpenSheets(ctx context.Context, client *sheetsAPI) (*Sheets, error) {
	layout, err := client.layout(ctx)
	if err != nil {
		return nil, err
	}
	if err := client.upgradeBookingSchema(ctx, layout); err != nil {
		return nil, err
	}
	s := &Sheets{api: client, layout: layout, gate: make(chan struct{}, 1)}
	for range 3 {
		base, err := client.load(ctx, layout)
		if err != nil {
			return nil, err
		}
		s.current = base
		s.pending = prepare(base, base.state)
		if err = s.sync(ctx); err == nil {
			return s, nil
		}
		if !errors.Is(err, errFenced) {
			return nil, err
		}
	}
	return nil, errFenced
}
func NewSheets(ctx context.Context, spreadsheetID string) (*Sheets, error) {
	api, err := googleClient(spreadsheetID)
	if err != nil {
		return nil, err
	}
	return OpenSheets(ctx, api)
}
func Bootstrap(ctx context.Context, spreadsheetID string) error {
	api, err := googleClient(spreadsheetID)
	if err != nil {
		return err
	}
	return api.bootstrap(ctx)
}
func (s *Sheets) Read() (*domain.State, error) {
	v := s.snapshot.Load()
	if v == nil {
		return nil, domain.ErrUnavailable
	}
	return v, nil
}
func (s *Sheets) Ready() bool {
	return s.snapshot.Load() != nil && time.Since(time.Unix(0, s.checked.Load())) < 90*time.Second
}
func prepare(before version, next *domain.State) *transaction {
	return &transaction{before, version{next, before.guard + 1, domain.RandomToken(16)}}
}

func (s *Sheets) Update(ctx context.Context, edit func(*domain.State) (bool, error)) (*domain.State, error) {
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	case <-ctx.Done():
		return nil, domain.ErrUnavailable
	}
	if !s.Ready() {
		return nil, domain.ErrUnavailable
	}
	next := s.current.state.Clone()
	changed, err := edit(next)
	if err != nil {
		return nil, err
	}
	if !changed {
		return s.current.state, nil
	}
	if s.current.guard >= maxGuard {
		return nil, domain.ErrUnavailable
	}
	s.pending = prepare(s.current, next)
	if err := s.sync(ctx); err != nil {
		s.snapshot.Store(nil)
		return nil, domain.ErrUnavailable
	}
	return s.current.state, nil
}

func (s *Sheets) sync(ctx context.Context) error {
	tx := s.pending
	if err := s.api.write(ctx, s.layout, tx); err == nil {
		s.accept(tx)
		return nil
	}
	guard, token, err := s.api.marker(ctx)
	if err != nil {
		return err
	}
	if guard == tx.after.guard && token == tx.after.token {
		s.accept(tx)
		return nil
	}
	if guard != tx.before.guard || token != tx.before.token {
		return errFenced
	}
	return domain.ErrUnavailable
}
func (s *Sheets) accept(tx *transaction) {
	s.current = tx.after
	s.pending = nil
	s.checked.Store(time.Now().UnixNano())
	s.snapshot.Store(s.current.state)
}
func (s *Sheets) Refresh(ctx context.Context) {
	select {
	case s.gate <- struct{}{}:
		defer func() { <-s.gate }()
	default:
		return
	}
	if s.pending != nil {
		_ = s.sync(ctx)
		return
	}
	guard, token, err := s.api.marker(ctx)
	if err != nil {
		return
	}
	if guard != s.current.guard || token != s.current.token {
		s.snapshot.Store(nil)
		return
	}
	s.checked.Store(time.Now().UnixNano())
	s.snapshot.Store(s.current.state)
}
