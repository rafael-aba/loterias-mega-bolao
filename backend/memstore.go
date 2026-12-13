package main

import (
	"context"
	"slices"
	"sync"
	"time"
)

// memStore is an in-memory Store used by tests and for local runs without Mongo.
type memStore struct {
	mu      sync.Mutex
	boloes  []Bolao
	players []Player
}

func newMemStore() *memStore { return &memStore{} }

func (m *memStore) ListBoloes(context.Context) ([]Bolao, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.boloes), nil
}

func (m *memStore) GetBolao(_ context.Context, id string) (Bolao, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.boloes {
		if b.ID == id {
			return b, nil
		}
	}
	return Bolao{}, ErrNotFound
}

func (m *memStore) SaveBolao(_ context.Context, b Bolao) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.boloes {
		if m.boloes[i].ID == b.ID {
			m.boloes[i] = b
			return nil
		}
	}
	m.boloes = append(m.boloes, b)
	return nil
}

func (m *memStore) CreatePlayer(_ context.Context, p Player) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.players = append(m.players, p)
	return nil
}

func (m *memStore) ListPlayers(_ context.Context, bolaoID string) ([]Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Player
	for _, p := range m.players {
		if p.BolaoID == bolaoID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memStore) PlayerByToken(_ context.Context, token string) (Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.players {
		if p.Token == token {
			return p, nil
		}
	}
	return Player{}, ErrNotFound
}

func (m *memStore) SetStatus(_ context.Context, id string, s Status) (Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.players {
		if m.players[i].ID == id {
			m.players[i].Status = s
			m.players[i].UpdatedAt = time.Now()
			return m.players[i], nil
		}
	}
	return Player{}, ErrNotFound
}

func (m *memStore) UpdateBet(_ context.Context, id, name, phone string, numbers []int) (Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.players {
		if m.players[i].ID == id {
			m.players[i].Name = name
			m.players[i].Phone = phone
			m.players[i].Numbers = slices.Clone(numbers)
			m.players[i].UpdatedAt = time.Now()
			return m.players[i], nil
		}
	}
	return Player{}, ErrNotFound
}

func (m *memStore) DeletePlayer(_ context.Context, id string) (Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.players {
		if p.ID == id {
			m.players = slices.Delete(m.players, i, i+1)
			return p, nil
		}
	}
	return Player{}, ErrNotFound
}

func (m *memStore) Draw(_ context.Context, bolaoID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for i := range m.boloes {
		if m.boloes[i].ID == bolaoID {
			m.boloes[i].Closed = true
			m.boloes[i].DrawnAt = &at
			found = true
		}
	}
	if !found {
		return ErrNotFound
	}
	for i := range m.players {
		p := &m.players[i]
		if p.BolaoID == bolaoID && (p.Status == StatusPendente || p.Status == StatusAguardando) {
			p.Status = StatusNegado
			p.UpdatedAt = at
		}
	}
	return nil
}

func (m *memStore) Reopen(_ context.Context, bolaoID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.boloes {
		if m.boloes[i].ID == bolaoID {
			m.boloes[i].Closed = false
			m.boloes[i].DrawnAt = nil
			return nil
		}
	}
	return ErrNotFound
}

func (m *memStore) Migrate(_ context.Context, def Bolao) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.boloes) > 0 {
		return false, nil
	}
	m.boloes = append(m.boloes, def)
	for i := range m.players {
		if m.players[i].BolaoID == "" {
			m.players[i].BolaoID = def.ID
		}
	}
	return true, nil
}
