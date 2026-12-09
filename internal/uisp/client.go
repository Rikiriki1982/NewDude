// Package uisp legge dispositivi e stato da un controller Ubiquiti UISP
// tramite la sua API (/nms/api/v2.1, autenticazione con header x-auth-token).
package uisp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Device è il sottoinsieme dei campi di /devices che ci serve.
type Device struct {
	Enabled        bool   `json:"enabled"`
	IPAddress      string `json:"ipAddress"`
	Identification struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		DisplayName     string `json:"displayName"`
		Hostname        string `json:"hostname"`
		MAC             string `json:"mac"`
		Model           string `json:"model"`
		ModelName       string `json:"modelName"`
		FirmwareVersion string `json:"firmwareVersion"`
		Type            string `json:"type"`
		Role            string `json:"role"`
		Site            *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"site"`
	} `json:"identification"`
	Overview struct {
		Status       string   `json:"status"`
		CPU          *float64 `json:"cpu"`
		RAM          *float64 `json:"ram"`
		Uptime       *float64 `json:"uptime"`
		Signal       *float64 `json:"signal"`
		Temperature  *float64 `json:"temperature"`
		WirelessMode string   `json:"wirelessMode"`
		Stations     *float64 `json:"stationsCount"` // client agganciati (solo AP)
		CapDown      *float64 `json:"downlinkCapacity"` // capacità del link radio, bit/s
		CapUp        *float64 `json:"uplinkCapacity"`
	} `json:"overview"`
	Attributes struct {
		SSID     string `json:"ssid"`
		APDevice *struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"apDevice"`
	} `json:"attributes"`
}

// IsAP dice se il dispositivo è un access point (anche lato AP di un ponte).
func (d Device) IsAP() bool { return strings.HasPrefix(d.Overview.WirelessMode, "ap") }

// APID è l'id UISP dell'AP a cui il dispositivo è agganciato, se è un client.
func (d Device) APID() string {
	if d.Attributes.APDevice == nil || d.Attributes.APDevice.ID == d.Identification.ID {
		return ""
	}
	return d.Attributes.APDevice.ID
}

// SiteKey e SiteName identificano il sito UISP del dispositivo.
func (d Device) SiteKey() string {
	if d.Identification.Site == nil {
		return ""
	}
	return d.Identification.Site.ID
}

func (d Device) SiteName() string {
	if d.Identification.Site == nil || d.Identification.Site.Name == "" {
		return "Senza sito"
	}
	return d.Identification.Site.Name
}

// Name restituisce il nome migliore disponibile.
func (d Device) Name() string {
	for _, n := range []string{d.Identification.Name, d.Identification.DisplayName, d.Identification.Hostname} {
		if n != "" {
			return n
		}
	}
	return d.Identification.ID
}

// Address restituisce l'IP senza la maschera ("10.0.0.1/24" -> "10.0.0.1").
func (d Device) Address() string {
	ip, _, _ := strings.Cut(d.IPAddress, "/")
	return ip
}

// Model restituisce il nome del modello.
func (d Device) Model() string {
	if d.Identification.ModelName != "" {
		return d.Identification.ModelName
	}
	return d.Identification.Model
}

type Config struct {
	URL         string // es. https://uisp.esempio.it
	Token       string
	InsecureTLS bool // certificato autofirmato
}

var (
	secure   = &http.Client{Timeout: 30 * time.Second}
	insecure = &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}}
)

// Devices scarica l'elenco completo dei dispositivi.
func Devices(ctx context.Context, c Config) ([]Device, error) {
	if c.URL == "" || c.Token == "" {
		return nil, fmt.Errorf("indirizzo e token UISP sono obbligatori")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.URL, "/")+"/nms/api/v2.1/devices", nil)
	if err != nil {
		return nil, fmt.Errorf("indirizzo UISP non valido: %w", err)
	}
	req.Header.Set("x-auth-token", c.Token)
	req.Header.Set("Accept", "application/json")
	cl := secure
	if c.InsecureTLS {
		cl = insecure
	}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, fmt.Errorf("UISP non raggiungibile: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, fmt.Errorf("UISP ha rifiutato il token (HTTP %d)", resp.StatusCode)
	default:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
		return nil, fmt.Errorf("UISP: HTTP %d %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out []Device
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("risposta UISP non valida: %w", err)
	}
	return out, nil
}

// Cache condivide un solo download dell'elenco fra tutte le sonde dello
// stesso controller: con 500 dispositivi UISP riceve una richiesta ogni
// TTL, non 500.
type Cache struct {
	TTL time.Duration

	mu      sync.Mutex
	entries map[string]*cacheEntry
}

type cacheEntry struct {
	mu   sync.Mutex
	at   time.Time
	byID map[string]Device
	err  error
}

func NewCache(ttl time.Duration) *Cache { return &Cache{TTL: ttl, entries: map[string]*cacheEntry{}} }

// Get restituisce il dispositivo con quell'id, scaricando l'elenco se scaduto.
func (c *Cache) Get(ctx context.Context, cfg Config, id string) (Device, bool, error) {
	key := cfg.URL + "\x00" + cfg.Token
	c.mu.Lock()
	e, ok := c.entries[key]
	if !ok {
		e = &cacheEntry{}
		c.entries[key] = e
	}
	c.mu.Unlock()

	e.mu.Lock() // una sola richiesta per controller alla volta
	defer e.mu.Unlock()
	if time.Since(e.at) > c.TTL {
		devs, err := Devices(ctx, cfg)
		e.at, e.err = time.Now(), err
		if err == nil {
			e.byID = make(map[string]Device, len(devs))
			for _, d := range devs {
				e.byID[d.Identification.ID] = d
			}
		}
	}
	if e.err != nil {
		return Device{}, false, e.err
	}
	d, ok := e.byID[id]
	return d, ok, nil
}
