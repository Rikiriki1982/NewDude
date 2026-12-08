// Package notify invia gli allarmi via email e Telegram.
package notify

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"
)

// Channel è un canale di notifica con la configurazione già decifrata.
type Channel struct {
	ID      int64
	Kind    string // email | telegram
	Name    string
	Enabled bool
	Config  map[string]string
}

// SecretFields sono i campi di configurazione salvati cifrati.
var SecretFields = map[string]bool{"password": true, "bot_token": true}

// Fields elenca i campi accettati per ogni tipo di canale.
var Fields = map[string][]string{
	"email":    {"host", "port", "security", "username", "password", "from", "to"},
	"telegram": {"bot_token", "chat_id"},
}

// Send invia un messaggio sul canale.
func Send(ctx context.Context, ch Channel, subject, body string) error {
	switch ch.Kind {
	case "telegram":
		return sendTelegram(ctx, ch.Config, subject, body)
	case "email":
		return sendEmail(ch.Config, subject, body)
	}
	return fmt.Errorf("tipo di canale sconosciuto: %s", ch.Kind)
}

// telegramAPI si può cambiare con TELEGRAM_API_URL (utile nei test).
func telegramAPI() string {
	if v := os.Getenv("TELEGRAM_API_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.telegram.org"
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

func sendTelegram(ctx context.Context, c map[string]string, subject, body string) error {
	if c["bot_token"] == "" || c["chat_id"] == "" {
		return fmt.Errorf("token del bot e chat ID sono obbligatori")
	}
	payload, _ := json.Marshal(map[string]any{
		"chat_id":                  c["chat_id"],
		"text":                     subject + "\n\n" + body,
		"disable_web_page_preview": true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, telegramAPI()+"/bot"+c["bot_token"]+"/sendMessage", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := httpClient.Do(req)
	if err != nil {
		// L'errore contiene l'URL con il token: non va mostrato.
		return fmt.Errorf("Telegram non raggiungibile")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var r struct{ Description string }
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		json.Unmarshal(b, &r)
		return fmt.Errorf("Telegram: %s", strings.TrimSpace(r.Description+" (HTTP "+fmt.Sprint(resp.StatusCode)+")"))
	}
	return nil
}

func sendEmail(c map[string]string, subject, body string) error {
	host, port := c["host"], c["port"]
	if host == "" || c["from"] == "" || c["to"] == "" {
		return fmt.Errorf("server, mittente e destinatari sono obbligatori")
	}
	security := c["security"]
	if security == "" {
		security = "starttls"
	}
	if port == "" {
		port = map[string]string{"tls": "465", "starttls": "587", "none": "25"}[security]
	}
	var to []string
	for _, t := range strings.Split(c["to"], ",") {
		if t = strings.TrimSpace(t); t != "" {
			to = append(to, t)
		}
	}
	msg := "From: " + c["from"] + "\r\n" +
		"To: " + strings.Join(to, ", ") + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n" +
		strings.ReplaceAll(body, "\n", "\r\n") + "\r\n"

	addr := net.JoinHostPort(host, port)
	var conn net.Conn
	var err error
	d := &net.Dialer{Timeout: 15 * time.Second}
	if security == "tls" {
		conn, err = tls.DialWithDialer(d, "tcp", addr, &tls.Config{ServerName: host})
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("connessione a %s: %w", addr, err)
	}
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer cl.Close()
	if security == "starttls" {
		if err := cl.StartTLS(&tls.Config{ServerName: host}); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if c["username"] != "" {
		if err := cl.Auth(smtp.PlainAuth("", c["username"], c["password"], host)); err != nil {
			return fmt.Errorf("autenticazione: %w", err)
		}
	}
	if err := cl.Mail(c["from"]); err != nil {
		return err
	}
	for _, t := range to {
		if err := cl.Rcpt(t); err != nil {
			return fmt.Errorf("destinatario %s: %w", t, err)
		}
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
