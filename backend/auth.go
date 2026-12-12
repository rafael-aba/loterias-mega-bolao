package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "bolao_sessao"
const sessionTTL = 7 * 24 * time.Hour

type auth struct {
	secret []byte
	admins []Admin
	secure bool
	dummy  []byte
}

func newAuth(secret []byte, admins []Admin, secure bool) *auth {
	d, _ := bcrypt.GenerateFromPassword([]byte(randomHex(8)), bcrypt.DefaultCost)
	return &auth{secret: secret, admins: admins, secure: secure, dummy: d}
}

func (a *auth) check(user, pass string) bool {
	for _, ad := range a.admins {
		if subtle.ConstantTimeCompare([]byte(ad.Username), []byte(user)) != 1 {
			continue
		}
		if ad.PasswordHash != "" {
			return bcrypt.CompareHashAndPassword([]byte(ad.PasswordHash), []byte(pass)) == nil
		}
		return subtle.ConstantTimeCompare([]byte(ad.Password), []byte(pass)) == 1
	}
	// Spend similar time on unknown users.
	bcrypt.CompareHashAndPassword(a.dummy, []byte(pass))
	return false
}

func (a *auth) sign(v string) string {
	m := hmac.New(sha256.New, a.secret)
	m.Write([]byte(v))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

func (a *auth) issue(w http.ResponseWriter, user string) {
	exp := time.Now().Add(sessionTTL).Unix()
	v := base64.RawURLEncoding.EncodeToString([]byte(user)) + "." + strconv.FormatInt(exp, 10)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: v + "." + a.sign(v), Path: "/",
		HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode,
		MaxAge: int(sessionTTL.Seconds()),
	})
}

func (a *auth) clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

// user returns the logged-in admin, or "".
func (a *auth) user(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	parts := strings.Split(c.Value, ".")
	if len(parts) != 3 {
		return ""
	}
	v := parts[0] + "." + parts[1]
	if !hmac.Equal([]byte(a.sign(v)), []byte(parts[2])) {
		return ""
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return ""
	}
	u, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return ""
	}
	// The admin must still exist in the config.
	for _, ad := range a.admins {
		if ad.Username == string(u) {
			return string(u)
		}
	}
	return ""
}

func (a *auth) require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.user(r) == "" {
			writeErr(w, http.StatusUnauthorized, "faça login como administrador")
			return
		}
		next(w, r)
	}
}

func hashPassword(p string) (string, error) {
	h, err := bcrypt.GenerateFromPassword([]byte(p), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("gerando hash: %w", err)
	}
	return string(h), nil
}
