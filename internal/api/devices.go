package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type device struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	Address    string          `json:"address"`
	Kind       string          `json:"kind"`
	MAC        *string         `json:"mac"`
	Model      *string         `json:"model"`
	OSVersion  *string         `json:"os_version"`
	APIUser    *string         `json:"api_user"`
	APIScheme  string          `json:"api_scheme"`
	APIPort    *int            `json:"api_port"`
	HasAPIPass bool            `json:"has_api_pass"`
	HasSNMP    bool            `json:"has_snmp"`
	Status     string          `json:"status"`
	MutedUntil *time.Time      `json:"muted_until"`
	DownSince  *time.Time      `json:"down_since"`  // giù (o irraggiungibile) da quando
	ArchivedAt *time.Time      `json:"archived_at"` // nell'archivio da quando
	Maps       []mapRef        `json:"maps"`        // mappe in cui compare
	UISP       json.RawMessage `json:"uisp"`        // riepilogo letto da UISP (stato, tipo, sito, AP, ...)
}

type probeOut struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Port      *int       `json:"port"`
	Interval  int        `json:"interval_s"`
	Timeout   int        `json:"timeout_ms"`
	Enabled   bool       `json:"enabled"`
	Status    string     `json:"status"`
	Message   *string    `json:"message"`
	CheckedAt *time.Time `json:"checked_at"`
	ChangedAt *time.Time `json:"changed_at"`
}

// deviceStatusSQL calcola lo stato del dispositivo dalle sue sonde:
// giù se almeno una è giù, su se tutte sono su, altrimenti sconosciuto.
// Un dispositivo giù che dipende (padre, nonno, ...) da uno che non risponde
// è "unreachable": il guasto è più a monte, non suo.
const deviceStatusSQL = `
	WITH RECURSIVE base AS (
	  SELECT d.id, d.parent_id,
	    CASE WHEN bool_or(s.status='down') THEN 'down'
	         WHEN count(p.id) > 0 AND bool_and(COALESCE(s.status,'unknown')='up') THEN 'up'
	         ELSE 'unknown' END AS status,
	    COALESCE(bool_or(p.kind IN ('ping','uisp') AND s.status='down'), false) AS unreach
	  FROM devices d
	  LEFT JOIN probes p ON p.device_id=d.id AND p.enabled
	  LEFT JOIN probe_state s ON s.probe_id=p.id
	  WHERE d.archived_at IS NULL
	  GROUP BY d.id),
	chain(id, anc_down, depth) AS (
	  SELECT id, false, 0 FROM base WHERE parent_id IS NULL
	  UNION ALL
	  SELECT b.id, c.anc_down OR pb.unreach, c.depth+1
	  FROM chain c JOIN base b ON b.parent_id=c.id JOIN base pb ON pb.id=c.id
	  WHERE c.depth < 64)
	SELECT b.id, CASE WHEN b.status='down' AND COALESCE(ch.anc_down, false) THEN 'unreachable' ELSE b.status END
	FROM base b LEFT JOIN chain ch ON ch.id=b.id`

const deviceCols = `d.id,d.name,d.address,d.kind,d.mac,d.model,d.os_version,d.api_user,d.api_scheme,d.api_port,
	COALESCE(d.api_pass,'')<>'', COALESCE(d.snmp_community,'')<>'', COALESCE(st.status,'unknown'),
	CASE WHEN d.muted_until > now() THEN d.muted_until END,
	CASE WHEN st.status IN ('down','unreachable') THEN (` + downSinceSQL + `) END, d.archived_at, d.uisp`

// downSinceSQL: da quando il dispositivo d non risponde, cioè il primo
// cambio di stato tra le sue sonde attualmente giù.
const downSinceSQL = `SELECT min(ps.changed_at) FROM probes pp JOIN probe_state ps ON ps.probe_id=pp.id
	WHERE pp.device_id=d.id AND pp.enabled AND ps.status='down'`

func scanDevice(row pgx.Row) (device, error) {
	var d device
	err := row.Scan(&d.ID, &d.Name, &d.Address, &d.Kind, &d.MAC, &d.Model, &d.OSVersion, &d.APIUser, &d.APIScheme, &d.APIPort,
		&d.HasAPIPass, &d.HasSNMP, &d.Status, &d.MutedUntil, &d.DownSince, &d.ArchivedAt, &d.UISP)
	return d, err
}

// listDevices restituisce i dispositivi in uso, oppure con ?archived=1 quelli
// nell'archivio.
func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	archived := r.URL.Query().Get("archived") == "1"
	rows, err := s.st.Pool.Query(r.Context(), `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT `+deviceCols+` FROM devices d LEFT JOIN st ON st.id=d.id
		WHERE (d.archived_at IS NOT NULL) = $1 ORDER BY d.name`, archived)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, d)
	}
	rows.Close()
	ids := make([]int64, len(out))
	for i, d := range out {
		ids[i] = d.ID
	}
	dm, err := s.deviceMaps(r.Context(), ids)
	if err != nil {
		s.internal(w, err)
		return
	}
	for i := range out {
		out[i].Maps = dm[out[i].ID]
	}
	reply(w, out)
}

func (s *Server) getDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	d, err := scanDevice(s.st.Pool.QueryRow(r.Context(), `WITH st(id,status) AS (`+deviceStatusSQL+`)
		SELECT `+deviceCols+` FROM devices d LEFT JOIN st ON st.id=d.id WHERE d.id=$1`, id))
	if err != nil {
		s.internal(w, err)
		return
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT p.id,p.kind,p.port,p.interval_s,p.timeout_ms,p.enabled,
		COALESCE(s.status,'unknown'),s.message,s.checked_at,s.changed_at
		FROM probes p LEFT JOIN probe_state s ON s.probe_id=p.id WHERE p.device_id=$1 ORDER BY p.id`, id)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	probes := []probeOut{}
	for rows.Next() {
		var p probeOut
		if err := rows.Scan(&p.ID, &p.Kind, &p.Port, &p.Interval, &p.Timeout, &p.Enabled, &p.Status, &p.Message, &p.CheckedAt, &p.ChangedAt); err != nil {
			s.internal(w, err)
			return
		}
		probes = append(probes, p)
	}
	reply(w, map[string]any{"device": d, "probes": probes})
}

type deviceIn struct {
	Name          string  `json:"name"`
	Address       string  `json:"address"`
	Kind          string  `json:"kind"`
	APIUser       *string `json:"api_user"`
	APIPass       *string `json:"api_pass"` // nil o vuoto = invariata
	APIScheme     string  `json:"api_scheme"`
	APIPort       *int    `json:"api_port"`
	SNMPCommunity *string `json:"snmp_community"` // nil o vuoto = invariata
	DefaultProbes bool    `json:"default_probes"`
}

func (in *deviceIn) validate() string {
	in.Name, in.Address = strings.TrimSpace(in.Name), strings.TrimSpace(in.Address)
	if in.Name == "" || in.Address == "" {
		return "nome e indirizzo sono obbligatori"
	}
	if in.Kind == "" {
		in.Kind = "mikrotik"
	}
	if in.Kind != "mikrotik" && in.Kind != "generic" && in.Kind != "uisp" {
		return "tipo non valido"
	}
	if in.APIScheme == "" {
		in.APIScheme = "https"
	}
	if in.APIScheme != "https" && in.APIScheme != "http" {
		return "protocollo API non valido"
	}
	return ""
}

func (s *Server) seal(p *string) (*string, error) {
	if p == nil || *p == "" {
		return nil, nil
	}
	v, err := s.st.Secrets.Seal(*p)
	return &v, err
}

func (s *Server) createDevice(w http.ResponseWriter, r *http.Request) {
	var in deviceIn
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	tx, err := s.st.Pool.Begin(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	id, err := s.insertDevice(r.Context(), tx, in)
	if err != nil {
		s.internal(w, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": id})
}

// insertDevice inserisce un dispositivo già validato e, se richiesto, le sue
// sonde predefinite: ping, API RouterOS (se c'è l'utente) e SNMP (se c'è la community).
func (s *Server) insertDevice(ctx context.Context, tx pgx.Tx, in deviceIn) (int64, error) {
	pass, err := s.seal(in.APIPass)
	if err != nil {
		return 0, err
	}
	comm, err := s.seal(in.SNMPCommunity)
	if err != nil {
		return 0, err
	}
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO devices(name,address,kind,api_user,api_pass,api_scheme,api_port,snmp_community)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`,
		in.Name, in.Address, in.Kind, in.APIUser, pass, in.APIScheme, in.APIPort, comm).Scan(&id)
	if err != nil {
		return 0, err
	}
	if in.DefaultProbes {
		kinds := []string{"ping"}
		if in.Kind == "mikrotik" && in.APIUser != nil && *in.APIUser != "" {
			kinds = append(kinds, "routeros")
		}
		if comm != nil {
			kinds = append(kinds, "snmp")
		}
		for _, k := range kinds {
			iv := 60
			if k == "ping" {
				iv = 30
			}
			if _, err := tx.Exec(ctx, `INSERT INTO probes(device_id,kind,interval_s) VALUES($1,$2,$3)`, id, k, iv); err != nil {
				return 0, err
			}
		}
	}
	return id, nil
}

func (s *Server) updateDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in deviceIn
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	pass, err := s.seal(in.APIPass)
	if err != nil {
		s.internal(w, err)
		return
	}
	comm, err := s.seal(in.SNMPCommunity)
	if err != nil {
		s.internal(w, err)
		return
	}
	tag, err := s.st.Pool.Exec(r.Context(), `UPDATE devices SET name=$2,address=$3,kind=$4,api_user=$5,api_scheme=$6,api_port=$7,
		api_pass=COALESCE($8,api_pass), snmp_community=COALESCE($9,snmp_community) WHERE id=$1`,
		id, in.Name, in.Address, in.Kind, in.APIUser, in.APIScheme, in.APIPort, pass, comm)
	if err != nil {
		s.internal(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		fail(w, http.StatusNotFound, "non trovato")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	// Un dispositivo UISP eliminato non deve tornare alla prossima sincronizzazione.
	if _, err := tx.Exec(ctx, `INSERT INTO dismissed(integration_id,kind,key,name)
		SELECT integration_id,'device',external_id,name FROM devices
		WHERE id=$1 AND integration_id IS NOT NULL AND external_id IS NOT NULL ON CONFLICT DO NOTHING`, id); err != nil {
		s.internal(w, err)
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM devices WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) createProbe(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Kind     string `json:"kind"`
		Port     *int   `json:"port"`
		Interval int    `json:"interval_s"`
		Timeout  int    `json:"timeout_ms"`
	}
	if !decode(w, r, &in) {
		return
	}
	switch in.Kind {
	case "ping", "routeros", "snmp", "uisp":
	case "tcp":
		if in.Port == nil || *in.Port < 1 || *in.Port > 65535 {
			fail(w, http.StatusBadRequest, "porta non valida")
			return
		}
	default:
		fail(w, http.StatusBadRequest, "tipo di sonda non valido")
		return
	}
	if in.Interval < 10 {
		in.Interval = 60
	}
	if in.Timeout < 500 {
		in.Timeout = 5000
	}
	var pid int64
	if err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO probes(device_id,kind,port,interval_s,timeout_ms) VALUES($1,$2,$3,$4,$5) RETURNING id`,
		id, in.Kind, in.Port, in.Interval, in.Timeout).Scan(&pid); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": pid})
}

func (s *Server) deleteProbe(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM probes WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	m, err := s.hub.snapshot(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, m)
}

type eventOut struct {
	ID         int64     `json:"id"`
	DeviceID   int64     `json:"device_id"`
	DeviceName string    `json:"device_name"`
	ProbeKind  string    `json:"probe_kind"`
	OldStatus  string    `json:"old_status"`
	NewStatus  string    `json:"new_status"`
	Message    *string   `json:"message"`
	At         time.Time `json:"at"`
}

const eventSQL = `SELECT e.id,d.id,d.name,p.kind,e.old_status,e.new_status,e.message,e.at
	FROM events e JOIN probes p ON p.id=e.probe_id JOIN devices d ON d.id=p.device_id`

func scanEvents(rows pgx.Rows) ([]eventOut, error) {
	defer rows.Close()
	out := []eventOut{}
	for rows.Next() {
		var e eventOut
		if err := rows.Scan(&e.ID, &e.DeviceID, &e.DeviceName, &e.ProbeKind, &e.OldStatus, &e.NewStatus, &e.Message, &e.At); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Server) listEvents(w http.ResponseWriter, r *http.Request) {
	q := eventSQL + ` WHERE ($1 = 0 OR d.id = $1) AND e.old_status <> 'unknown' ORDER BY e.id DESC LIMIT 200`
	dev := int64(0)
	if v := r.URL.Query().Get("device"); v != "" {
		dev, _ = parseInt(v)
	}
	rows, err := s.st.Pool.Query(r.Context(), q, dev)
	if err != nil {
		s.internal(w, err)
		return
	}
	ev, err := scanEvents(rows)
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, ev)
}

type discoveredOut struct {
	MAC       string    `json:"mac"`
	Address   *string   `json:"address"`
	Identity  *string   `json:"identity"`
	Platform  *string   `json:"platform"`
	Version   *string   `json:"version"`
	Board     *string   `json:"board"`
	Interface *string   `json:"interface"`
	Source    string    `json:"source"`
	LastSeen  time.Time `json:"last_seen"`
	Known     bool      `json:"known"`
}

func (s *Server) listDiscovered(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT x.mac,x.address,x.identity,x.platform,x.version,x.board,x.interface,x.source,x.last_seen,
		EXISTS(SELECT 1 FROM devices d WHERE d.mac=x.mac OR d.address=x.address)
		FROM discovered x ORDER BY x.last_seen DESC`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []discoveredOut{}
	for rows.Next() {
		var d discoveredOut
		if err := rows.Scan(&d.MAC, &d.Address, &d.Identity, &d.Platform, &d.Version, &d.Board, &d.Interface, &d.Source, &d.LastSeen, &d.Known); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, d)
	}
	reply(w, out)
}

// adoptDiscovered trasforma un dispositivo scoperto in un dispositivo monitorato con sonda ping.
func (s *Server) adoptDiscovered(w http.ResponseWriter, r *http.Request) {
	var id int64
	err := s.st.Pool.QueryRow(r.Context(), `
		WITH x AS (SELECT * FROM discovered WHERE mac=$1 AND address IS NOT NULL),
		d AS (INSERT INTO devices(name,address,kind,mac,model,os_version)
		      SELECT COALESCE(NULLIF(identity,''),address), address, 'mikrotik', mac, board, version FROM x RETURNING id)
		INSERT INTO probes(device_id,kind,interval_s) SELECT id,'ping',30 FROM d RETURNING device_id`,
		strings.ToUpper(r.PathValue("mac"))).Scan(&id)
	if err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": id})
}

// bulkDevices archivia, ripristina o elimina più dispositivi insieme.
// Tocca solo i dati di NewDude: i dispositivi veri non ricevono nulla.
// Un dispositivo di un'integrazione (UISP) eliminato viene ricordato, così la
// sincronizzazione successiva non lo ricrea.
func (s *Server) bulkDevices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs    []int64 `json:"ids"`
		Action string  `json:"action"` // archive | restore | delete
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.IDs) == 0 {
		fail(w, http.StatusBadRequest, "nessun dispositivo scelto")
		return
	}
	ctx := r.Context()
	tx, err := s.st.Pool.Begin(ctx)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var n int64
	switch in.Action {
	case "archive":
		tag, err := tx.Exec(ctx, `UPDATE devices SET archived_at=now() WHERE id = ANY($1) AND archived_at IS NULL`, in.IDs)
		if err != nil {
			s.internal(w, err)
			return
		}
		n = tag.RowsAffected()
	case "restore":
		tag, err := tx.Exec(ctx, `UPDATE devices SET archived_at=NULL WHERE id = ANY($1) AND archived_at IS NOT NULL`, in.IDs)
		if err != nil {
			s.internal(w, err)
			return
		}
		n = tag.RowsAffected()
	case "delete":
		if _, err := tx.Exec(ctx, `INSERT INTO dismissed(integration_id,kind,key,name)
			SELECT integration_id,'device',external_id,name FROM devices
			WHERE id = ANY($1) AND integration_id IS NOT NULL AND external_id IS NOT NULL
			ON CONFLICT DO NOTHING`, in.IDs); err != nil {
			s.internal(w, err)
			return
		}
		tag, err := tx.Exec(ctx, `DELETE FROM devices WHERE id = ANY($1)`, in.IDs)
		if err != nil {
			s.internal(w, err)
			return
		}
		n = tag.RowsAffected()
	default:
		fail(w, http.StatusBadRequest, "azione non valida")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.internal(w, err)
		return
	}
	reply(w, map[string]int64{"changed": n})
}
