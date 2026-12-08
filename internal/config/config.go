// Package config legge la configurazione dalle variabili d'ambiente.
package config

import (
	"os"
	"strconv"
)

type Config struct {
	DatabaseURL    string
	Workers        int
	PrivilegedPing bool
	StatusAddr     string // indirizzo dell'endpoint di stato, vuoto = disattivato
	MNDPAddr       string // vuoto = scoperta MNDP disattivata
}

func FromEnv() Config {
	return Config{
		DatabaseURL:    env("DATABASE_URL", "postgres://dude:dude@localhost:5432/dude?sslmode=disable"),
		Workers:        envInt("POLLER_WORKERS", 64),
		PrivilegedPing: env("PING_PRIVILEGED", "true") == "true",
		StatusAddr:     env("POLLER_STATUS_ADDR", ":9101"),
		MNDPAddr:       env("MNDP_ADDR", ":5678"),
	}
}

func env(k, def string) string {
	if v, ok := os.LookupEnv(k); ok {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil && v > 0 {
		return v
	}
	return def
}
