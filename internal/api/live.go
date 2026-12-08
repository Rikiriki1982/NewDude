package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// hub invia ai browser collegati lo stato dei dispositivi e i nuovi eventi.
type hub struct {
	st  *store.Store
	log *slog.Logger

	mu      sync.Mutex
	clients map[chan []byte]struct{}
	last    map[int64]string
	lastEv  int64
}

func newHub(st *store.Store, log *slog.Logger) *hub {
	return &hub{st: st, log: log, clients: map[chan []byte]struct{}{}}
}

func (h *hub) snapshot(ctx context.Context) (map[int64]string, error) {
	rows, err := h.st.Pool.Query(ctx, deviceStatusSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var st string
		if err := rows.Scan(&id, &st); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

func (h *hub) run(ctx context.Context) {
	h.st.Pool.QueryRow(ctx, `SELECT COALESCE(max(id),0) FROM events`).Scan(&h.lastEv)
	t := time.NewTicker(3 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		snap, err := h.snapshot(ctx)
		if err != nil {
			h.log.Error("stato live", "err", err)
			continue
		}
		rows, err := h.st.Pool.Query(ctx, eventSQL+` WHERE e.id > $1 AND e.old_status <> 'unknown' ORDER BY e.id LIMIT 500`, h.lastEv)
		if err != nil {
			h.log.Error("eventi live", "err", err)
			continue
		}
		evs, err := scanEvents(rows)
		if err != nil {
			continue
		}
		if len(evs) > 0 {
			h.lastEv = evs[len(evs)-1].ID
		}
		if maps.Equal(snap, h.last) && len(evs) == 0 {
			continue
		}
		h.last = snap
		msg, _ := json.Marshal(map[string]any{"type": "update", "status": snap, "events": evs})
		h.mu.Lock()
		for c := range h.clients {
			select {
			case c <- msg:
			default: // client lento: salta questo aggiornamento
			}
		}
		h.mu.Unlock()
	}
}

func (h *hub) serveWS(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil) // verifica Origin = stesso host
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ch := make(chan []byte, 8)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}()
	ctx := conn.CloseRead(r.Context())
	if snap, err := h.snapshot(ctx); err == nil {
		msg, _ := json.Marshal(map[string]any{"type": "update", "status": snap, "events": []eventOut{}})
		conn.Write(ctx, websocket.MessageText, msg)
	}
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case msg := <-ch:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			if err := conn.Ping(ctx); err != nil {
				return
			}
		}
	}
}
