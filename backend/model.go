package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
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
	ID        string    `bson:"_id" json:"id"`
	BolaoID   string    `bson:"bolao_id" json:"bolaoId"`
	Name      string    `bson:"name" json:"nome"`
	Numbers   []int     `bson:"numbers" json:"numeros"`
	Phone     string    `bson:"phone,omitempty" json:"-"` // WhatsApp, only digits with country code; shown to admins and the owner
	Status    Status    `bson:"status" json:"status"`
	Token     string    `bson:"token" json:"-"`
	TxID      string    `bson:"txid" json:"-"`
	CreatedAt time.Time `bson:"created_at" json:"criadoEm"`
	UpdatedAt time.Time `bson:"updated_at" json:"atualizadoEm"`
}

type Pix struct {
	Key  string `bson:"key" json:"chave"`
	Name string `bson:"name" json:"nome"`
	City string `bson:"city" json:"cidade"`
}

// Bolao is one pool with its own rules, PIX and dates. Money is in cents.
type Bolao struct {
	ID               string     `bson:"_id" json:"id"`
	Name             string     `bson:"name" json:"nome"`
	NumbersPerPerson int        `bson:"numbers_per_person" json:"numerosPorPessoa"`
	Contribution     int64      `bson:"contribution" json:"contribuicaoCentavos"`
	BetPrice         int64      `bson:"bet_price" json:"apostaSimplesCentavos"`
	MaxNumbers       int        `bson:"max_numbers" json:"maxNumeros"`
	Pix              Pix        `bson:"pix" json:"-"`
	StartAt          time.Time  `bson:"start_at" json:"inicio"`
	EndAt            *time.Time `bson:"end_at,omitempty" json:"fim,omitempty"`
	Closed           bool       `bson:"closed" json:"encerrado"`
	DrawnAt          *time.Time `bson:"drawn_at,omitempty" json:"sorteadoEm,omitempty"`
	CreatedAt        time.Time  `bson:"created_at" json:"criadoEm"`
}

// Phase is "em_breve" before the start, "aberto" while taking bets and
// "encerrado" once closed.
func (b Bolao) Phase(now time.Time) string {
	switch {
	case b.Closed:
		return "encerrado"
	case now.Before(b.StartAt):
		return "em_breve"
	default:
		return "aberto"
	}
}

// Due reports whether the end date passed and the bolão must close now.
func (b Bolao) Due(now time.Time) bool {
	return !b.Closed && b.EndAt != nil && !now.Before(*b.EndAt)
}

var ErrNotFound = errors.New("não encontrado")

type Store interface {
	ListBoloes(ctx context.Context) ([]Bolao, error)
	GetBolao(ctx context.Context, id string) (Bolao, error)
	SaveBolao(ctx context.Context, b Bolao) error

	CreatePlayer(ctx context.Context, p Player) error
	ListPlayers(ctx context.Context, bolaoID string) ([]Player, error)
	PlayerByToken(ctx context.Context, token string) (Player, error)
	SetStatus(ctx context.Context, id string, s Status) (Player, error)
	UpdateBet(ctx context.Context, id, name, phone string, numbers []int) (Player, error)
	DeletePlayer(ctx context.Context, id string) (Player, error)

	// Draw closes the bolão and denies everyone still pendente or aguardando.
	Draw(ctx context.Context, bolaoID string, at time.Time) error
	Reopen(ctx context.Context, bolaoID string) error

	// Migrate turns the single-bolão data of older versions into def,
	// when no bolão exists yet. It reports whether it created def.
	Migrate(ctx context.Context, def Bolao) (bool, error)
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

// slugify turns a name into a URL-friendly id: "Bolão da Virada" -> "bolao-da-virada".
func slugify(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
			dash = false
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	if out == "" {
		out = "bolao"
	}
	return out
}
