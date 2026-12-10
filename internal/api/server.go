// Package api espone l'API REST e WebSocket usata dall'interfaccia web.
package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"github.com/Rikiriki1982/newdude/internal/store"
)

const (
	cookieName = "nd_session"
	sessionTTL = 7 * 24 * time.Hour
)

type Server struct {
	st     *store.Store
	log    *slog.Logger
	secure bool
	hub    *hub
	mux    *http.ServeMux

	parentsKick chan struct{} // ricalcolo delle dipendenze
}

type user struct {
	ID    int64  `json:"id"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

type ctxKey struct{}

var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), bcrypt.DefaultCost)

// New crea il server. static contiene l'interfaccia compilata (può essere nil).
func New(st *store.Store, log *slog.Logger, secureCookies bool, static fs.FS) *Server {
	s := &Server{st: st, log: log, secure: secureCookies, mux: http.NewServeMux(), parentsKick: make(chan struct{}, 1)}
	s.hub = newHub(st, log)

	s.mux.HandleFunc("POST /api/login", s.login)
	s.mux.HandleFunc("POST /api/logout", s.logout)
	s.mux.Handle("GET /api/me", s.auth(false, s.me))

	s.mux.Handle("GET /api/devices", s.auth(false, s.listDevices))
	s.mux.Handle("POST /api/devices", s.auth(true, s.createDevice))
	s.mux.Handle("POST /api/devices/import", s.auth(true, s.importDevices))
	s.mux.Handle("POST /api/import/dude", s.auth(true, s.uploadDude))
	s.mux.Handle("POST /api/import/dude/{token}", s.auth(true, s.kicking(s.applyDude)))
	s.mux.Handle("DELETE /api/import/dude/{token}", s.auth(true, s.cancelDude))
	s.mux.Handle("GET /api/devices/{id}", s.auth(false, s.getDevice))
	s.mux.Handle("PUT /api/devices/{id}", s.auth(true, s.updateDevice))
	s.mux.Handle("DELETE /api/devices/{id}", s.auth(true, s.kicking(s.deleteDevice)))
	s.mux.Handle("POST /api/devices/bulk", s.auth(true, s.kicking(s.bulkDevices)))
	s.mux.Handle("POST /api/devices/{id}/probes", s.auth(true, s.createProbe))
	s.mux.Handle("DELETE /api/probes/{id}", s.auth(true, s.deleteProbe))

	s.mux.Handle("GET /api/status", s.auth(false, s.status))
	s.mux.Handle("GET /api/events", s.auth(false, s.listEvents))
	s.mux.Handle("GET /api/metrics", s.auth(false, s.metrics))
	s.mux.Handle("GET /api/probes/{id}/metric-names", s.auth(false, s.metricNames))

	s.mux.Handle("GET /api/discovered", s.auth(false, s.listDiscovered))
	s.mux.Handle("POST /api/discovered/{mac}/adopt", s.auth(true, s.adoptDiscovered))

	s.mux.Handle("GET /api/devices/{id}/preview", s.auth(false, s.previewDevice))
	s.mux.Handle("GET /api/topology", s.auth(false, s.topology))
	s.mux.Handle("GET /api/topology/root", s.auth(false, s.getRoot))
	s.mux.Handle("GET /api/topology/diff", s.auth(false, s.topologyDiff))
	s.mux.Handle("GET /api/topology/spof", s.auth(false, s.topologySpof))
	s.mux.Handle("PUT /api/topology/root", s.auth(true, s.setRoot))
	s.mux.Handle("PUT /api/devices/{id}/parent", s.auth(true, s.setParent))
	s.mux.Handle("GET /api/maps", s.auth(false, s.listMaps))
	s.mux.Handle("POST /api/maps", s.auth(true, s.createMap))
	s.mux.Handle("GET /api/maps/{id}", s.auth(false, s.getMap))
	s.mux.Handle("DELETE /api/maps/{id}", s.auth(true, s.kicking(s.deleteMap)))
	s.mux.Handle("POST /api/maps/delete", s.auth(true, s.kicking(s.deleteMaps)))
	s.mux.Handle("GET /api/maps/dismissed", s.auth(true, s.listDismissedMaps))
	s.mux.Handle("POST /api/maps/dismissed/restore", s.auth(true, s.restoreDismissedMap))
	s.mux.Handle("POST /api/maps/{id}/nodes", s.auth(true, s.kicking(s.addNode)))
	s.mux.Handle("PUT /api/maps/{id}/nodes/{node}", s.auth(true, s.moveNode))
	s.mux.Handle("DELETE /api/maps/{id}/nodes/{node}", s.auth(true, s.kicking(s.deleteNode)))
	s.mux.Handle("POST /api/maps/{id}/links", s.auth(true, s.kicking(s.addLink)))
	s.mux.Handle("DELETE /api/maps/{id}/links/{link}", s.auth(true, s.kicking(s.deleteLink)))
	s.mux.Handle("PUT /api/maps/{id}/links/{link}", s.auth(true, s.updateLink))
	s.mux.Handle("GET /api/link-types", s.auth(false, s.listLinkTypes))
	s.mux.Handle("POST /api/link-types", s.auth(true, s.saveLinkType))
	s.mux.Handle("PUT /api/link-types/{id}", s.auth(true, s.saveLinkType))
	s.mux.Handle("DELETE /api/link-types/{id}", s.auth(true, s.deleteLinkType))

	s.mux.Handle("GET /api/live", s.auth(false, s.hub.serveWS))

	s.mux.Handle("PUT /api/devices/{id}/mute", s.auth(true, s.muteDevice))
	s.mux.Handle("GET /api/channels", s.auth(true, s.listChannels))
	s.mux.Handle("POST /api/channels", s.auth(true, s.createChannel))
	s.mux.Handle("PUT /api/channels/{id}", s.auth(true, s.updateChannel))
	s.mux.Handle("DELETE /api/channels/{id}", s.auth(true, s.deleteChannel))
	s.mux.Handle("POST /api/channels/{id}/test", s.auth(true, s.testChannel))
	s.mux.Handle("GET /api/settings/notify", s.auth(false, s.getNotifySettings))
	s.mux.Handle("PUT /api/settings/notify", s.auth(true, s.putNotifySettings))

	s.mux.Handle("GET /api/integrations", s.auth(true, s.listIntegrations))
	s.mux.Handle("POST /api/integrations", s.auth(true, s.saveIntegration))
	s.mux.Handle("PUT /api/integrations/{id}", s.auth(true, s.saveIntegration))
	s.mux.Handle("DELETE /api/integrations/{id}", s.auth(true, s.deleteIntegration))
	s.mux.Handle("POST /api/integrations/{id}/sync", s.auth(true, s.syncIntegration))

	s.mux.Handle("GET /api/users", s.auth(true, s.listUsers))
	s.mux.Handle("POST /api/users", s.auth(true, s.createUser))
	s.mux.Handle("PUT /api/users/{id}", s.auth(true, s.updateUser))
	s.mux.Handle("DELETE /api/users/{id}", s.auth(true, s.deleteUser))
	s.mux.Handle("PUT /api/me/password", s.auth(false, s.changeOwnPassword))

	if static != nil {
		s.mux.Handle("/", spa(static))
	}
	return s
}

// Run avvia il ciclo che invia gli aggiornamenti in tempo reale.
// kicking ricalcola le dipendenze dopo una modifica alle mappe.
func (s *Server) kicking(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
		s.kickParents()
	}
}

func (s *Server) Run(ctx context.Context) {
	go s.runParents(ctx)
	s.hub.run(ctx)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "same-origin")
	s.mux.ServeHTTP(w, r)
}

// spa serve i file statici e rimanda a index.html le rotte del client.
func spa(static fs.FS) http.Handler {
	files := http.FileServerFS(static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(static, p); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFileFS(w, r, static, "index.html")
	})
}

// EnsureAdmin crea il primo amministratore se non esiste nessun utente.
func EnsureAdmin(ctx context.Context, st *store.Store, email, password string) (bool, error) {
	if email == "" || password == "" {
		return false, nil
	}
	var n int
	if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n > 0 {
		return false, err
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return false, err
	}
	_, err = st.Pool.Exec(ctx, `INSERT INTO users(email,password_hash,role) VALUES($1,$2,'admin')`, strings.ToLower(email), string(h))
	return err == nil, err
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !decode(w, r, &in) {
		return
	}
	var u user
	var hash string
	err := s.st.Pool.QueryRow(r.Context(), `SELECT id,email,role,password_hash FROM users WHERE email=$1`,
		strings.ToLower(strings.TrimSpace(in.Email))).Scan(&u.ID, &u.Email, &u.Role, &hash)
	if err == nil {
		err = bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password))
	} else {
		// Stesso tempo di risposta anche per email inesistenti.
		bcrypt.CompareHashAndPassword(dummyHash, []byte(in.Password))
	}
	if err != nil {
		fail(w, http.StatusUnauthorized, "email o password errati")
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	tok := hex.EncodeToString(b)
	exp := time.Now().Add(sessionTTL)
	if _, err := s.st.Pool.Exec(r.Context(), `INSERT INTO sessions(token,user_id,expires_at) VALUES($1,$2,$3)`, tok, u.ID, exp); s.failed(w, err) {
		return
	}
	s.st.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE expires_at < now()`)
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	reply(w, u)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(cookieName); err == nil {
		s.st.Pool.Exec(r.Context(), `DELETE FROM sessions WHERE token=$1`, c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) { reply(w, currentUser(r)) }

// auth richiede una sessione valida; admin=true richiede il ruolo amministratore.
func (s *Server) auth(admin bool, h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(cookieName)
		if err != nil {
			fail(w, http.StatusUnauthorized, "accesso richiesto")
			return
		}
		var u user
		err = s.st.Pool.QueryRow(r.Context(), `SELECT u.id,u.email,u.role FROM sessions s JOIN users u ON u.id=s.user_id
			WHERE s.token=$1 AND s.expires_at > now()`, c.Value).Scan(&u.ID, &u.Email, &u.Role)
		if err != nil {
			fail(w, http.StatusUnauthorized, "sessione scaduta")
			return
		}
		if admin && u.Role != "admin" {
			fail(w, http.StatusForbidden, "serve il ruolo amministratore")
			return
		}
		// Le richieste che modificano dati devono essere JSON (o un file
		// binario, per i caricamenti): un modulo inviato da un altro sito
		// non può impostare questi tipi senza CORS.
		ct := r.Header.Get("Content-Type")
		if r.Method != http.MethodGet && r.ContentLength != 0 &&
			!strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/octet-stream") {
			fail(w, http.StatusUnsupportedMediaType, "serve Content-Type application/json")
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

func currentUser(r *http.Request) user { u, _ := r.Context().Value(ctxKey{}).(user); return u }

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// failed risponde con l'errore adatto e dice se c'era un errore.
func (s *Server) failed(w http.ResponseWriter, err error) bool {
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return false
	case errors.Is(err, pgx.ErrNoRows):
		fail(w, http.StatusNotFound, "non trovato")
	case errors.As(err, &pe) && pe.Code == "23503":
		fail(w, http.StatusBadRequest, "riferimento a un elemento inesistente")
	default:
		s.log.Error("errore API", "err", err)
		fail(w, http.StatusInternalServerError, "errore interno")
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "JSON non valido: "+err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		fail(w, http.StatusBadRequest, "id non valido")
		return 0, false
	}
	return id, true
}

// replyRows risponde con tutte le righe, lette nei campi di T nell'ordine delle colonne.
func replyRows[T any](s *Server, w http.ResponseWriter, rows pgx.Rows) {
	if out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T]); !s.failed(w, err) {
		reply(w, out)
	}
}
