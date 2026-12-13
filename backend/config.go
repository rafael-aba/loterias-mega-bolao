package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

// Config is loaded from a YAML file (CONFIG_PATH, default /config/config.yaml).
type Config struct {
	Listen string `yaml:"listen"`
	// ClientIPHeader holds the real client IP when behind a proxy
	// (CF-Connecting-IP for Cloudflare). Empty uses the connection address.
	ClientIPHeader string `yaml:"client_ip_header"`

	Limits struct {
		// RegistrationsPerHour per IP. A family on the same Wi-Fi shares one IP.
		RegistrationsPerHour int `yaml:"registrations_per_hour"`
		// LoginFailures per IP before login is blocked for LoginBlockMinutes.
		LoginFailures     int `yaml:"login_failures"`
		LoginBlockMinutes int `yaml:"login_block_minutes"`
	} `yaml:"limits"`
	SessionSecret string `yaml:"session_secret"`

	Mongo struct {
		URI      string `yaml:"uri"`
		Database string `yaml:"database"`
	} `yaml:"mongo"`

	Admins []Admin `yaml:"admins"`

	// Pix and Bolao describe the single bolão of older versions. They are
	// only used once, to create the first bolão when the database has none.
	// After that, bolões are created and edited by admins on the site.
	Pix struct {
		Key  string `yaml:"key"`
		Name string `yaml:"name"`
		City string `yaml:"city"`
	} `yaml:"pix"`

	Bolao struct {
		Title string `yaml:"title"`
		// Contribution is what each person pays, in reais.
		Contribution float64 `yaml:"contribution"`
		// BetPrice is the price of a simple 6-number Mega-Sena bet, in reais.
		BetPrice float64 `yaml:"bet_price"`
		// MaxNumbers is the biggest bet allowed (Mega-Sena allows 6 to 20).
		MaxNumbers int `yaml:"max_numbers"`
		// NumbersPerPerson is how many different numbers each person suggests.
		NumbersPerPerson int `yaml:"numbers_per_person"`
	} `yaml:"bolao"`
}

// Admin can log in with a plain password or a bcrypt hash
// (generate one with: server -hash-password).
type Admin struct {
	Username     string `yaml:"username"`
	Password     string `yaml:"password"`
	PasswordHash string `yaml:"password_hash"`
}

func defaultConfig() Config {
	var c Config
	c.Listen = ":8085"
	c.ClientIPHeader = "CF-Connecting-IP"
	c.Limits.RegistrationsPerHour = 10
	c.Limits.LoginFailures = 5
	c.Limits.LoginBlockMinutes = 15
	c.Mongo.URI = "mongodb://localhost:27017"
	c.Mongo.Database = "bolao"
	c.Bolao.Title = "Bolão da Mega da Virada"
	c.Bolao.Contribution = 12
	c.Bolao.BetPrice = 6
	c.Bolao.MaxNumbers = 20
	c.Bolao.NumbersPerPerson = 2
	return c
}

func loadConfig(path string) (Config, error) {
	c := defaultConfig()
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("lendo config %s: %w", path, err)
	}
	if err := yaml.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("config inválida: %w", err)
	}
	// Environment overrides, handy for secrets in Docker.
	if v := os.Getenv("MONGO_URI"); v != "" {
		c.Mongo.URI = v
	}
	if v := os.Getenv("SESSION_SECRET"); v != "" {
		c.SessionSecret = v
	}
	return c, c.validate()
}

func (c Config) validate() error {
	var errs []error
	if len(c.Admins) == 0 {
		errs = append(errs, errors.New("nenhum admin configurado"))
	}
	for i, a := range c.Admins {
		if strings.TrimSpace(a.Username) == "" {
			errs = append(errs, fmt.Errorf("admin %d sem username", i))
		}
		if a.Password == "" && a.PasswordHash == "" {
			errs = append(errs, fmt.Errorf("admin %q sem password ou password_hash", a.Username))
		}
	}
	if c.Limits.RegistrationsPerHour < 1 || c.Limits.LoginFailures < 1 || c.Limits.LoginBlockMinutes < 1 {
		errs = append(errs, errors.New("limits.* devem ser positivos"))
	}
	return errors.Join(errs...)
}

func toCents(v float64) int64 { return int64(v*100 + 0.5) }

// legacyBolao builds the first bolão from the old pix/bolao sections.
func (c Config) legacyBolao(now time.Time) (Bolao, bool) {
	if c.Pix.Key == "" {
		return Bolao{}, false
	}
	b := Bolao{
		Name:             c.Bolao.Title,
		NumbersPerPerson: c.Bolao.NumbersPerPerson,
		Contribution:     toCents(c.Bolao.Contribution),
		BetPrice:         toCents(c.Bolao.BetPrice),
		MaxNumbers:       c.Bolao.MaxNumbers,
		Pix:              Pix{Key: c.Pix.Key, Name: c.Pix.Name, City: c.Pix.City},
		StartAt:          now,
		CreatedAt:        now,
	}
	b.ID = slugify(b.Name)
	return b, true
}
