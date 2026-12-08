package notify

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestComposeSingle(t *testing.T) {
	ms := Compose([]pending{{Device: "Sede", Address: "10.0.0.1", Probe: "ping", Message: "nessuna risposta", At: time.Now()}})
	if len(ms) != 1 || ms[0].Subject != "GIÙ: Sede" || !strings.Contains(ms[0].Body, "Ping: nessuna risposta") {
		t.Fatalf("%+v", ms)
	}
	ms = Compose([]pending{{Device: "Sede", Address: "10.0.0.1", Probe: "ping", Recovery: true, At: time.Now()}})
	if ms[0].Subject != "DI NUOVO SU: Sede" {
		t.Fatalf("%+v", ms)
	}
}

func TestComposeSummary(t *testing.T) {
	var items []pending
	for i := 0; i < 40; i++ {
		items = append(items, pending{Device: "r", Address: "a", Probe: "ping"})
	}
	items = append(items, pending{Device: "x", Address: "b", Probe: "ping", Recovery: true})
	ms := Compose(items)
	if len(ms) != 1 || ms[0].Subject != "NewDude: 40 giù, 1 di nuovo su" || !strings.Contains(ms[0].Body, "e altri 10") {
		t.Fatalf("%+v", ms)
	}
}

func TestTelegram(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		json.NewDecoder(r.Body).Decode(&got)
		if got["chat_id"] == "bad" {
			w.WriteHeader(400)
			w.Write([]byte(`{"ok":false,"description":"Bad Request: chat not found"}`))
			return
		}
		w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	t.Setenv("TELEGRAM_API_URL", srv.URL)
	ch := Channel{Kind: "telegram", Config: map[string]string{"bot_token": "123:ABC", "chat_id": "42"}}
	if err := Send(context.Background(), ch, "Oggetto", "Testo"); err != nil {
		t.Fatal(err)
	}
	if path != "/bot123:ABC/sendMessage" || got["text"] != "Oggetto\n\nTesto" {
		t.Fatalf("richiesta errata: %s %v", path, got)
	}
	ch.Config["chat_id"] = "bad"
	err := Send(context.Background(), ch, "a", "b")
	if err == nil || !strings.Contains(err.Error(), "chat not found") || strings.Contains(err.Error(), "123:ABC") {
		t.Fatalf("errore atteso senza token: %v", err)
	}
}

// fakeSMTP accetta un messaggio senza TLS né autenticazione.
func fakeSMTP(t *testing.T) (port string, data chan string) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	data = make(chan string, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		defer ln.Close()
		rd := bufio.NewReader(c)
		say := func(s string) { c.Write([]byte(s + "\r\n")) }
		say("220 fake")
		var body strings.Builder
		inData := false
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				return
			}
			if inData {
				if line == ".\r\n" {
					inData = false
					data <- body.String()
					say("250 ok")
					continue
				}
				body.WriteString(line)
				continue
			}
			switch cmd := strings.ToUpper(strings.TrimSpace(line)); {
			case strings.HasPrefix(cmd, "EHLO"), strings.HasPrefix(cmd, "HELO"):
				say("250 fake")
			case cmd == "DATA":
				inData = true
				say("354 go")
			case cmd == "QUIT":
				say("221 bye")
				return
			default:
				say("250 ok")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, data
}

func TestEmail(t *testing.T) {
	port, data := fakeSMTP(t)
	ch := Channel{Kind: "email", Config: map[string]string{
		"host": "127.0.0.1", "port": port, "security": "none",
		"from": "dude@esempio.it", "to": "noc@esempio.it, tecnico@esempio.it",
	}}
	if err := Send(context.Background(), ch, "GIÙ: Sede", "Sede (10.0.0.1)"); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-data:
		if !strings.Contains(msg, "To: noc@esempio.it, tecnico@esempio.it") || !strings.Contains(msg, "Subject: =?utf-8?q?GI=C3=99:_Sede?=") || !strings.Contains(msg, "Sede (10.0.0.1)") {
			t.Fatalf("messaggio inatteso:\n%s", msg)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("nessun messaggio ricevuto")
	}
}
