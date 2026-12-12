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
	players []Player
	round   Round
}

func newMemStore() *memStore { return &memStore{} }

func (m *memStore) CreatePlayer(_ context.Context, p Player) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.players = append(m.players, p)
	return nil
}

func (m *memStore) ListPlayers(context.Context) ([]Player, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.players), nil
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

func (m *memStore) Round(context.Context) (Round, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.round, nil
}

func (m *memStore) Draw(_ context.Context, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.round = Round{Closed: true, DrawnAt: &at}
	for i := range m.players {
		if s := m.players[i].Status; s == StatusPendente || s == StatusAguardando {
			m.players[i].Status = StatusNegado
			m.players[i].UpdatedAt = at
		}
	}
	return nil
}

func (m *memStore) Reopen(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.round = Round{}
	return nil
}
