package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"

	"github.com/jackc/pgx/v5"
)

// LoadChannels legge i canali e decifra i campi segreti.
func LoadChannels(ctx context.Context, st *store.Store, onlyEnabled bool) ([]Channel, error) {
	rows, _ := st.Pool.Query(ctx, `SELECT id,kind,name,enabled,config FROM notify_channels WHERE enabled OR NOT $1 ORDER BY id`, onlyEnabled)
	var out []Channel
	var c Channel
	var raw []byte
	_, err := pgx.ForEachRow(rows, []any{&c.ID, &c.Kind, &c.Name, &c.Enabled, &raw}, func() (err error) {
		c.Config = map[string]string{}
		json.Unmarshal(raw, &c.Config)
		for k := range SecretFields {
			if v, ok := c.Config[k]; ok {
				if c.Config[k], err = st.Secrets.Open(v); err != nil {
					return fmt.Errorf("canale %d: %w", c.ID, err)
				}
			}
		}
		out = append(out, c)
		return nil
	})
	return out, err
}

// Settings sono le impostazioni globali delle notifiche.
type Settings struct {
	DelayS   int  `json:"delay_s"`  // avvisa solo se il guasto dura almeno questo tempo
	Recovery bool `json:"recovery"` // avvisa anche quando torna su
}

func LoadSettings(ctx context.Context, st *store.Store) (Settings, error) {
	s := Settings{DelayS: 60, Recovery: true}
	rows, _ := st.Pool.Query(ctx, `SELECT key, value FROM settings WHERE key LIKE 'notify.%'`)
	var k string
	var v []byte
	_, err := pgx.ForEachRow(rows, []any{&k, &v}, func() error {
		switch k {
		case "notify.delay_s":
			json.Unmarshal(v, &s.DelayS)
		case "notify.recovery":
			json.Unmarshal(v, &s.Recovery)
		}
		return nil
	})
	return s, err
}

type pending struct {
	EventID  int64
	Device   string
	Address  string
	Probe    string
	Message  string
	At       time.Time
	Recovery bool
	Below    int // dispositivi a valle che non rispondono
}

var probeNames = map[string]string{"ping": "Ping", "tcp": "Porta TCP", "routeros": "API RouterOS", "snmp": "SNMP"}

// Notifier controlla periodicamente gli eventi e invia gli allarmi.
type Notifier struct {
	st  *store.Store
	log *slog.Logger
}

func NewNotifier(st *store.Store, log *slog.Logger) *Notifier { return &Notifier{st: st, log: log} }

func (n *Notifier) Run(ctx context.Context) {
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		if err := n.tick(ctx); err != nil && ctx.Err() == nil {
			n.log.Error("notifiche", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Guasti ancora in corso da almeno delay, non ancora notificati, di dispositivi non silenziati.
const downSQL = `
	SELECT e.id, d.name, d.address, p.kind, COALESCE(e.message,''), e.at, false, device_down_below(d.id)
	FROM events e
	JOIN probes p ON p.id = e.probe_id
	JOIN devices d ON d.id = p.device_id
	JOIN probe_state s ON s.probe_id = e.probe_id
	WHERE e.new_status = 'down'
	  AND e.at <= now() - make_interval(secs => $1)
	  AND e.at > now() - interval '1 day'
	  AND s.status = 'down' AND s.changed_at = e.at
	  AND (d.muted_until IS NULL OR d.muted_until < now())
	  -- Se non risponde un dispositivo da cui dipende, l'allarme è suo, non di questo.
	  AND NOT device_ancestor_down(d.id)
	  AND NOT EXISTS (SELECT 1 FROM notifications n WHERE n.event_id = e.id)
	ORDER BY e.id`

// Ritorni alla normalità dopo un guasto che era stato notificato.
const upSQL = `
	SELECT e.id, d.name, d.address, p.kind, COALESCE(e.message,''), e.at, true, 0
	FROM events e
	JOIN probes p ON p.id = e.probe_id
	JOIN devices d ON d.id = p.device_id
	WHERE e.new_status = 'up'
	  AND e.at > now() - interval '1 day'
	  AND NOT EXISTS (SELECT 1 FROM notifications n WHERE n.event_id = e.id)
	  AND EXISTS (
	    SELECT 1 FROM notifications n JOIN events pe ON pe.id = n.event_id
	    WHERE pe.id = (SELECT max(x.id) FROM events x WHERE x.probe_id = e.probe_id AND x.id < e.id)
	      AND pe.new_status = 'down' AND n.error IS DISTINCT FROM 'nessun canale attivo')
	ORDER BY e.id`

func (n *Notifier) collect(ctx context.Context, sql string, args ...any) ([]pending, error) {
	rows, _ := n.st.Pool.Query(ctx, sql, args...)
	return pgx.CollectRows(rows, pgx.RowToStructByPos[pending])
}

func (n *Notifier) tick(ctx context.Context) error {
	set, err := LoadSettings(ctx, n.st)
	if err != nil {
		return err
	}
	items, err := n.collect(ctx, downSQL, set.DelayS)
	if err != nil {
		return err
	}
	if set.Recovery {
		ups, err := n.collect(ctx, upSQL)
		if err != nil {
			return err
		}
		items = append(items, ups...)
	}
	if len(items) == 0 {
		return nil
	}
	channels, err := LoadChannels(ctx, n.st, true)
	if err != nil {
		return err
	}
	errText := ""
	if len(channels) == 0 {
		errText = "nessun canale attivo"
	} else {
		var errs []string
		for _, m := range Compose(items) {
			for _, ch := range channels {
				sctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				if err := Send(sctx, ch, m.Subject, m.Body); err != nil {
					errs = append(errs, ch.Name+": "+err.Error())
					n.log.Warn("invio notifica fallito", "canale", ch.Name, "err", err)
				}
				cancel()
			}
		}
		errText = strings.Join(errs, "; ")
	}
	for _, it := range items {
		var e any
		if errText != "" {
			e = errText
		}
		if _, err := n.st.Pool.Exec(ctx, `INSERT INTO notifications(event_id, error) VALUES($1,$2) ON CONFLICT DO NOTHING`, it.EventID, e); err != nil {
			return err
		}
	}
	return nil
}

// Message è un messaggio pronto da inviare.
type Message struct{ Subject, Body string }

// Compose crea i messaggi: uno per evento se sono pochi, un riepilogo se
// sono tanti (per esempio quando cade un intero tratto di rete).
func Compose(items []pending) []Message {
	line := func(p pending) string {
		s := fmt.Sprintf("%s (%s) · %s", p.Device, p.Address, probeNames[p.Probe])
		if p.Probe == "" {
			s = fmt.Sprintf("%s (%s)", p.Device, p.Address)
		}
		if !p.Recovery && p.Message != "" {
			s += ": " + p.Message
		}
		if !p.Recovery && p.Below > 0 {
			s += fmt.Sprintf(" — %d dispositivi a valle irraggiungibili", p.Below)
		}
		return s
	}
	if len(items) <= 5 {
		var out []Message
		for _, p := range items {
			subj := "GIÙ: " + p.Device
			if p.Recovery {
				subj = "DI NUOVO SU: " + p.Device
			}
			out = append(out, Message{Subject: subj, Body: line(p) + "\n" + p.At.Local().Format("02/01/2006 15:04:05")})
		}
		return out
	}
	var down, up []string
	for _, p := range items {
		if p.Recovery {
			up = append(up, "  "+line(p))
		} else {
			down = append(down, "  "+line(p))
		}
	}
	var b strings.Builder
	trim := func(l []string) []string {
		if len(l) > 30 {
			return append(l[:30], fmt.Sprintf("  … e altri %d", len(l)-30))
		}
		return l
	}
	if len(down) > 0 {
		fmt.Fprintf(&b, "Giù (%d):\n%s\n", len(down), strings.Join(trim(down), "\n"))
	}
	if len(up) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "Di nuovo su (%d):\n%s\n", len(up), strings.Join(trim(up), "\n"))
	}
	return []Message{{Subject: fmt.Sprintf("NewDude: %d giù, %d di nuovo su", len(down), len(up)), Body: b.String()}}
}
