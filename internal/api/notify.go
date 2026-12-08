package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/notify"
)

type channelOut struct {
	ID      int64             `json:"id"`
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Enabled bool              `json:"enabled"`
	Config  map[string]string `json:"config"` // i segreti non vengono mai restituiti
	Secrets []string          `json:"secrets_set"`
}

func (s *Server) listChannels(w http.ResponseWriter, r *http.Request) {
	chs, err := notify.LoadChannels(r.Context(), s.st, false)
	if err != nil {
		s.internal(w, err)
		return
	}
	out := []channelOut{}
	for _, c := range chs {
		o := channelOut{ID: c.ID, Kind: c.Kind, Name: c.Name, Enabled: c.Enabled, Config: map[string]string{}, Secrets: []string{}}
		for k, v := range c.Config {
			if notify.SecretFields[k] {
				if v != "" {
					o.Secrets = append(o.Secrets, k)
				}
				continue
			}
			o.Config[k] = v
		}
		out = append(out, o)
	}
	reply(w, out)
}

type channelIn struct {
	Kind    string            `json:"kind"`
	Name    string            `json:"name"`
	Enabled *bool             `json:"enabled"`
	Config  map[string]string `json:"config"`
}

// buildConfig tiene solo i campi noti, cifra i segreti e conserva quelli
// esistenti quando arrivano vuoti.
func (s *Server) buildConfig(kind string, in, old map[string]string) (map[string]string, string) {
	fields, ok := notify.Fields[kind]
	if !ok {
		return nil, "tipo di canale non valido"
	}
	out := map[string]string{}
	for _, f := range fields {
		v := strings.TrimSpace(in[f])
		if notify.SecretFields[f] {
			if v == "" {
				if o, ok := old[f]; ok {
					out[f] = o // già cifrato
				}
				continue
			}
			enc, err := s.st.Secrets.Seal(v)
			if err != nil {
				return nil, "cifratura non riuscita"
			}
			out[f] = enc
			continue
		}
		if v != "" {
			out[f] = v
		}
	}
	return out, ""
}

func (s *Server) createChannel(w http.ResponseWriter, r *http.Request) {
	var in channelIn
	if !decode(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		fail(w, http.StatusBadRequest, "nome obbligatorio")
		return
	}
	cfg, msg := s.buildConfig(in.Kind, in.Config, nil)
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	raw, _ := json.Marshal(cfg)
	enabled := in.Enabled == nil || *in.Enabled
	var id int64
	if err := s.st.Pool.QueryRow(r.Context(), `INSERT INTO notify_channels(kind,name,config,enabled) VALUES($1,$2,$3,$4) RETURNING id`,
		in.Kind, strings.TrimSpace(in.Name), raw, enabled).Scan(&id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": id})
}

func (s *Server) updateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in channelIn
	if !decode(w, r, &in) {
		return
	}
	var kind string
	var oldRaw []byte
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT kind, config FROM notify_channels WHERE id=$1`, id).Scan(&kind, &oldRaw); err != nil {
		s.internal(w, err)
		return
	}
	old := map[string]string{}
	json.Unmarshal(oldRaw, &old)
	cfg, msg := s.buildConfig(kind, in.Config, old)
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	raw, _ := json.Marshal(cfg)
	enabled := in.Enabled == nil || *in.Enabled
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE notify_channels SET name=COALESCE(NULLIF($2,''),name), config=$3, enabled=$4 WHERE id=$1`,
		id, strings.TrimSpace(in.Name), raw, enabled); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM notify_channels WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// testChannel invia subito un messaggio di prova e restituisce l'esito.
func (s *Server) testChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	chs, err := notify.LoadChannels(r.Context(), s.st, false)
	if err != nil {
		s.internal(w, err)
		return
	}
	for _, c := range chs {
		if c.ID != id {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := notify.Send(ctx, c, "NewDude: messaggio di prova", "Se leggi questo messaggio, il canale \""+c.Name+"\" funziona."); err != nil {
			reply(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		reply(w, map[string]any{"ok": true})
		return
	}
	fail(w, http.StatusNotFound, "non trovato")
}

func (s *Server) getNotifySettings(w http.ResponseWriter, r *http.Request) {
	set, err := notify.LoadSettings(r.Context(), s.st)
	if err != nil {
		s.internal(w, err)
		return
	}
	reply(w, set)
}

func (s *Server) putNotifySettings(w http.ResponseWriter, r *http.Request) {
	var in notify.Settings
	if !decode(w, r, &in) {
		return
	}
	if in.DelayS < 0 || in.DelayS > 86400 {
		fail(w, http.StatusBadRequest, "ritardo non valido")
		return
	}
	d, _ := json.Marshal(in.DelayS)
	rc, _ := json.Marshal(in.Recovery)
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO settings(key,value) VALUES('notify.delay_s',$1),('notify.recovery',$2)
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, d, rc); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// muteDevice silenzia le notifiche di un dispositivo per N minuti (0 = riattiva).
func (s *Server) muteDevice(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Minutes int `json:"minutes"`
	}
	if !decode(w, r, &in) {
		return
	}
	var until any
	if in.Minutes > 0 {
		until = time.Now().Add(time.Duration(in.Minutes) * time.Minute)
	}
	if _, err := s.st.Pool.Exec(r.Context(), `UPDATE devices SET muted_until=$2 WHERE id=$1`, id, until); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
