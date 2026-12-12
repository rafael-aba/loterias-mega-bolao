package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

type Status string

const (
	StatusPendente   Status = "pendente"
	StatusAguardando Status = "aguardando_pagamento"
	StatusNegado     Status = "negado"
	StatusCompleto   Status = "completo"
)

func (s Status) Valid() bool {
	switch s {
	case StatusPendente, StatusAguardando, StatusNegado, StatusCompleto:
		return true
	}
	return false
}

type Player struct {
	ID      string `bson:"_id" json:"id"`
	Name    string `bson:"name" json:"nome"`
	Numbers []int  `bson:"numbers" json:"numeros"`
	// LegacyNumber holds the single pick of registrations made before
	// people picked more than one number.
	LegacyNumber int       `bson:"number,omitempty" json:"-"`
	Status       Status    `bson:"status" json:"status"`
	Token        string    `bson:"token" json:"-"`
	TxID         string    `bson:"txid" json:"-"`
	CreatedAt    time.Time `bson:"created_at" json:"criadoEm"`
	UpdatedAt    time.Time `bson:"updated_at" json:"atualizadoEm"`
}

// Picks returns the numbers this person suggested.
func (p Player) Picks() []int {
	if len(p.Numbers) > 0 {
		return p.Numbers
	}
	if p.LegacyNumber > 0 {
		return []int{p.LegacyNumber}
	}
	return []int{}
}

// Round holds the state of the bolão.
type Round struct {
	Closed  bool       `bson:"closed" json:"encerrado"`
	DrawnAt *time.Time `bson:"drawn_at,omitempty" json:"sorteadoEm,omitempty"`
}

var ErrNotFound = errors.New("não encontrado")

type Store interface {
	CreatePlayer(ctx context.Context, p Player) error
	ListPlayers(ctx context.Context) ([]Player, error)
	PlayerByToken(ctx context.Context, token string) (Player, error)
	SetStatus(ctx context.Context, id string, s Status) (Player, error)
	DeletePlayer(ctx context.Context, id string) (Player, error)
	Round(ctx context.Context) (Round, error)
	// Draw closes the round and denies everyone still pendente or aguardando.
	Draw(ctx context.Context, at time.Time) error
	Reopen(ctx context.Context) error
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

const txAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// newTxID returns a short reference used in the PIX code so admins can match payments.
func newTxID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	out := []byte("MV")
	for _, c := range b {
		out = append(out, txAlphabet[int(c)%len(txAlphabet)])
	}
	return string(out)
}
