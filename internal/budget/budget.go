package budget

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrBudgetExceeded = errors.New("budget exceeded")
	ErrInvalidAmount  = errors.New("invalid amount")
	ErrUnknownScope   = errors.New("unknown budget scope")
)

type Config struct {
	LimitMinorUnits int64
}

type ScopeState struct {
	LimitMinorUnits    int64 `json:"limit_minor_units"`
	SpentMinorUnits    int64 `json:"spent_minor_units"`
	ReservedMinorUnits int64 `json:"reserved_minor_units"`
}

type Tracker struct {
	mu     sync.Mutex
	scopes map[string]*scope
}

type scope struct {
	limit    int64
	spent    int64
	reserved int64
}

type Reservation struct {
	tracker *Tracker
	scope   string
	amount  int64
	settled bool
}

func New() *Tracker {
	return &Tracker{scopes: map[string]*scope{}}
}

func (t *Tracker) SetLimit(scopeName string, limitMinorUnits int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.getOrCreate(scopeName)
	s.limit = limitMinorUnits
}

func (t *Tracker) getOrCreate(name string) *scope {
	s, ok := t.scopes[name]
	if !ok {
		s = &scope{}
		t.scopes[name] = s
	}
	return s
}

func (t *Tracker) Reserve(scopeName string, amount int64) (*Reservation, error) {
	if amount < 0 {
		return nil, ErrInvalidAmount
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.scopes[scopeName]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownScope, scopeName)
	}
	if s.limit > 0 && s.spent+s.reserved+amount > s.limit {
		return nil, fmt.Errorf("%w: scope=%s limit=%d spent=%d reserved=%d requested=%d", ErrBudgetExceeded, scopeName, s.limit, s.spent, s.reserved, amount)
	}
	s.reserved += amount
	return &Reservation{tracker: t, scope: scopeName, amount: amount}, nil
}

func (t *Tracker) Settle(r *Reservation, actual int64) error {
	if r == nil {
		return nil
	}
	if actual < 0 {
		return ErrInvalidAmount
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.settled {
		return nil
	}
	s, ok := t.scopes[r.scope]
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownScope, r.scope)
	}
	// Release reservation then apply actual spend.
	if s.reserved < r.amount {
		// should not happen; clamp defensively
		s.reserved = 0
	} else {
		s.reserved -= r.amount
	}
	s.spent += actual
	r.settled = true
	return nil
}

func (t *Tracker) Release(r *Reservation) error {
	if r == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if r.settled {
		return nil
	}
	s, ok := t.scopes[r.scope]
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownScope, r.scope)
	}
	if s.reserved < r.amount {
		s.reserved = 0
	} else {
		s.reserved -= r.amount
	}
	r.settled = true
	return nil
}

func (t *Tracker) State(scopeName string) (ScopeState, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.scopes[scopeName]
	if !ok {
		return ScopeState{}, false
	}
	return ScopeState{LimitMinorUnits: s.limit, SpentMinorUnits: s.spent, ReservedMinorUnits: s.reserved}, true
}
