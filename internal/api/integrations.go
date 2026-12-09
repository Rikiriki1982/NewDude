package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/uisp"
)

type integrationOut struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Name        string     `json:"name"`
	URL         string     `json:"url"`
	InsecureTLS bool       `json:"insecure_tls"`
	HasToken    bool       `json:"has_token"`
	Enabled     bool       `json:"enabled"`
	LastSync    *time.Time `json:"last_sync"`
	LastError   *string    `json:"last_error"`
	Devices     int        `json:"devices"`
}

func (s *Server) listIntegrations(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT i.id,i.kind,i.name,COALESCE(i.config->>'url',''),COALESCE(i.config->>'insecure_tls','')='true',
		COALESCE(i.config->>'token','')<>'', i.enabled, i.last_sync, i.last_error,
		(SELECT count(*) FROM devices d WHERE d.integration_id=i.id)
		FROM integrations i ORDER BY i.id`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []integrationOut{}
	for rows.Next() {
		var o integrationOut
		if err := rows.Scan(&o.ID, &o.Kind, &o.Name, &o.URL, &o.InsecureTLS, &o.HasToken, &o.Enabled, &o.LastSync, &o.LastError, &o.Devices); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, o)
	}
	reply(w, out)
}

type integrationIn struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Token       string `json:"token"` // vuoto = invariato
	InsecureTLS bool   `json:"insecure_tls"`
	Enabled     *bool  `json:"enabled"`
}

func (in *integrationIn) validate() string {
	in.Name, in.URL = strings.TrimSpace(in.Name), strings.TrimRight(strings.TrimSpace(in.URL), "/")
	if in.Name == "" {
		return "nome obbligatorio"
	}
	u, err := url.Parse(in.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "indirizzo UISP non valido: usa per esempio https://uisp.esempio.it"
	}
	return ""
}

func (s *Server) saveIntegration(w http.ResponseWriter, r *http.Request) {
	var id int64
	if r.PathValue("id") != "" {
		var ok bool
		if id, ok = pathID(w, r, "id"); !ok {
			return
		}
	}
	var in integrationIn
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(); msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	cfg := map[string]string{"url": in.URL}
	if in.InsecureTLS {
		cfg["insecure_tls"] = "true"
	}
	if strings.TrimSpace(in.Token) != "" {
		enc, err := s.st.Secrets.Seal(strings.TrimSpace(in.Token))
		if err != nil {
			s.internal(w, err)
			return
		}
		cfg["token"] = enc
	} else if id == 0 {
		fail(w, http.StatusBadRequest, "token obbligatorio")
		return
	}
	raw, _ := json.Marshal(cfg)
	enabled := in.Enabled == nil || *in.Enabled
	var err error
	if id == 0 {
		err = s.st.Pool.QueryRow(r.Context(), `INSERT INTO integrations(kind,name,config,enabled) VALUES('uisp',$1,$2,$3) RETURNING id`,
			in.Name, raw, enabled).Scan(&id)
	} else {
		// Il token resta quello salvato se non ne arriva uno nuovo.
		_, err = s.st.Pool.Exec(r.Context(), `UPDATE integrations SET name=$2, enabled=$4,
			config = $3::jsonb || CASE WHEN $3::jsonb ? 'token' THEN '{}'::jsonb
			                           ELSE jsonb_strip_nulls(jsonb_build_object('token', config->'token')) END
			WHERE id=$1`, id, in.Name, raw, enabled)
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	// Prima sincronizzazione subito, così l'utente vede l'esito.
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, serr := uisp.Sync(ctx, s.st, id)
	out := map[string]any{"id": id, "sync": res}
	if serr != nil {
		out["error"] = serr.Error()
	}
	reply(w, out)
}

func (s *Server) syncIntegration(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	res, err := uisp.Sync(ctx, s.st, id)
	if err != nil {
		reply(w, map[string]any{"sync": res, "error": err.Error()})
		return
	}
	reply(w, map[string]any{"sync": res})
}

// deleteIntegration rimuove l'integrazione e i dispositivi importati.
func (s *Server) deleteIntegration(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM integrations WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
