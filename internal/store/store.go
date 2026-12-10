// Package store gestisce l'accesso a PostgreSQL/TimescaleDB.
package store

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Rikiriki1982/newdude/internal/secret"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

type Store struct {
	Pool    *pgxpool.Pool
	Secrets *secret.Box // nil = credenziali in chiaro
}

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("dsn non valido: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("database non raggiungibile: %w", err)
	}
	return &Store{Pool: pool}, nil
}

func (s *Store) Close() { s.Pool.Close() }

// Migrate applica in ordine le migrazioni non ancora eseguite.
// Server e poller partono insieme: un lock del database fa sì che solo
// uno dei due applichi le migrazioni, mentre l'altro aspetta.
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	const lockID = 7428310 // arbitrario, uguale per tutti i processi di NewDude
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, lockID); err != nil {
		return err
	}
	defer conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, lockID)
	return s.migrate(ctx)
}

func (s *Store) migrate(ctx context.Context) error {
	if _, err := s.Pool.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	names, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	for _, n := range names {
		var done bool
		if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE name=$1)`, n).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		sql, err := migrationsFS.ReadFile(n)
		if err != nil {
			return err
		}
		if err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("migrazione %s: %w", n, err)
			}
			_, err := tx.Exec(ctx, `INSERT INTO schema_migrations(name) VALUES($1)`, n)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// ProbeSpec è tutto ciò che serve al poller per eseguire una sonda.
type ProbeSpec struct {
	ID            int64
	DeviceID      int64
	DeviceName    string
	Address       string
	Kind          string
	Port          int
	Interval      time.Duration
	Timeout       time.Duration
	APIUser       string
	APIPass       string
	APIScheme     string
	APIPort       int
	SNMPCommunity string
	CredErr       string // credenziali non decifrabili

	// Dispositivi importati da UISP.
	ExternalID   string
	UISPURL      string
	UISPToken    string
	UISPInsecure bool
}

func (s *Store) LoadProbes(ctx context.Context) ([]ProbeSpec, error) {
	rows, _ := s.Pool.Query(ctx, `
		SELECT p.id, d.id, d.name, d.address, p.kind, COALESCE(p.port,0), p.interval_s, p.timeout_ms,
		       COALESCE(d.api_user,''), COALESCE(d.api_pass,''), d.api_scheme, COALESCE(d.api_port,0),
		       COALESCE(d.snmp_community,''),
		       COALESCE(d.external_id,''), COALESCE(i.config->>'url',''), COALESCE(i.config->>'token',''),
		       COALESCE(i.config->>'insecure_tls','') = 'true'
		FROM probes p JOIN devices d ON d.id = p.device_id
		LEFT JOIN integrations i ON i.id = d.integration_id
		WHERE p.enabled AND d.archived_at IS NULL AND (i.id IS NULL OR i.enabled)`)
	var out []ProbeSpec
	var r ProbeSpec
	var iv, to int
	_, err := pgx.ForEachRow(rows, []any{&r.ID, &r.DeviceID, &r.DeviceName, &r.Address, &r.Kind, &r.Port, &iv, &to,
		&r.APIUser, &r.APIPass, &r.APIScheme, &r.APIPort, &r.SNMPCommunity,
		&r.ExternalID, &r.UISPURL, &r.UISPToken, &r.UISPInsecure}, func() (err error) {
		p := r
		// Una credenziale illeggibile non blocca le altre sonde:
		// la sonda risulterà "unknown" con il motivo.
		if p.APIPass, err = s.Secrets.Open(p.APIPass); err != nil {
			p.CredErr = err.Error()
		}
		if p.SNMPCommunity, err = s.Secrets.Open(p.SNMPCommunity); err != nil {
			p.CredErr = err.Error()
		}
		if p.UISPToken, err = s.Secrets.Open(p.UISPToken); err != nil {
			p.CredErr = err.Error()
		}
		p.Interval = time.Duration(iv) * time.Second
		p.Timeout = time.Duration(to) * time.Millisecond
		out = append(out, p)
		return nil
	})
	return out, err
}

// LoadStates restituisce lo stato salvato di ogni sonda.
func (s *Store) LoadStates(ctx context.Context) (map[int64]string, error) {
	rows, _ := s.Pool.Query(ctx, `SELECT probe_id, status FROM probe_state`)
	out := map[int64]string{}
	var id int64
	var st string
	_, err := pgx.ForEachRow(rows, []any{&id, &st}, func() error { out[id] = st; return nil })
	return out, err
}

// Metric è un singolo valore misurato.
type Metric struct {
	Time    time.Time
	ProbeID int64
	Name    string
	Value   float64
}

// WriteMetrics inserisce un lotto di metriche con COPY.
func (s *Store) WriteMetrics(ctx context.Context, ms []Metric) error {
	if len(ms) == 0 {
		return nil
	}
	_, err := s.Pool.CopyFrom(ctx, pgx.Identifier{"metrics"}, []string{"time", "probe_id", "name", "value"},
		pgx.CopyFromSlice(len(ms), func(i int) ([]any, error) {
			m := ms[i]
			return []any{m.Time, m.ProbeID, m.Name, m.Value}, nil
		}))
	return err
}

// StateUpdate è l'esito di un controllo, da salvare in probe_state.
type StateUpdate struct {
	ProbeID   int64
	Status    string
	OldStatus string
	Message   string
	At        time.Time
	Changed   bool
}

// WriteStates aggiorna lo stato delle sonde e registra gli eventi di cambio stato.
func (s *Store) WriteStates(ctx context.Context, ups []StateUpdate) error {
	if len(ups) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for _, u := range ups {
		// WHERE EXISTS: una sonda cancellata mentre il poller la controllava
		// (es. dalla sincronizzazione UISP) viene saltata invece di far
		// fallire per chiave esterna l'intero gruppo di stati.
		b.Queue(`INSERT INTO probe_state(probe_id,status,message,checked_at,changed_at)
		         SELECT $1,$2,$3,$4,$4 WHERE EXISTS (SELECT 1 FROM probes WHERE id=$1)
		         ON CONFLICT (probe_id) DO UPDATE SET status=EXCLUDED.status, message=EXCLUDED.message,
		           checked_at=EXCLUDED.checked_at,
		           changed_at=CASE WHEN probe_state.status<>EXCLUDED.status THEN EXCLUDED.checked_at ELSE probe_state.changed_at END`,
			u.ProbeID, u.Status, u.Message, u.At)
		if u.Changed {
			b.Queue(`INSERT INTO events(probe_id,old_status,new_status,message,at)
			         SELECT $1,$2,$3,$4,$5 WHERE EXISTS (SELECT 1 FROM probes WHERE id=$1)`,
				u.ProbeID, u.OldStatus, u.Status, u.Message, u.At)
		}
	}
	return s.Pool.SendBatch(ctx, b).Close()
}

// Discovered è un dispositivo trovato dalla scoperta automatica.
type Discovered struct {
	MAC, Address, Identity, Platform, Version, Board, Interface, Source string
}

func (s *Store) UpsertDiscovered(ctx context.Context, d Discovered) error {
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO discovered(mac,address,identity,platform,version,board,interface,source,last_seen)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,now())
		ON CONFLICT (mac) DO UPDATE SET address=EXCLUDED.address, identity=EXCLUDED.identity,
		  platform=EXCLUDED.platform, version=EXCLUDED.version, board=EXCLUDED.board,
		  interface=EXCLUDED.interface, source=EXCLUDED.source, last_seen=now()`,
		d.MAC, d.Address, d.Identity, d.Platform, d.Version, d.Board, d.Interface, d.Source)
	return err
}

// Neighbor è un vicino visto da un dispositivo (MNDP, LLDP o CDP).
type Neighbor struct {
	Iface, MAC, Address, Identity, Platform, Board string
}

// WriteNeighbors sostituisce i vicini di un dispositivo con quelli appena letti.
func (s *Store) WriteNeighbors(ctx context.Context, deviceID int64, ns []Neighbor) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM neighbors WHERE device_id=$1`, deviceID); err != nil {
			return err
		}
		for _, n := range ns {
			if _, err := tx.Exec(ctx, `INSERT INTO neighbors(device_id,iface,mac,address,identity,platform,board)
				VALUES($1,$2,$3,NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''))
				ON CONFLICT (device_id,iface,mac) DO UPDATE SET address=EXCLUDED.address, identity=EXCLUDED.identity,
				platform=EXCLUDED.platform, board=EXCLUDED.board, seen_at=now()`,
				deviceID, n.Iface, strings.ToUpper(n.MAC), n.Address, n.Identity, n.Platform, n.Board); err != nil {
				return err
			}
		}
		return nil
	})
}
