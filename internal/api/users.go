package api

import (
	"net/http"
	"net/mail"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const minPassword = 8

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.st.Pool.Query(r.Context(), `SELECT id,email,role,created_at FROM users ORDER BY email`)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	type u struct {
		user
		Created time.Time `json:"created_at"`
	}
	out := []u{}
	for rows.Next() {
		var x u
		if err := rows.Scan(&x.ID, &x.Email, &x.Role, &x.Created); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, x)
	}
	reply(w, out)
}

func validRole(r string) bool { return r == "admin" || r == "viewer" }

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password, Role string }
	if !decode(w, r, &in) {
		return
	}
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	if _, err := mail.ParseAddress(in.Email); err != nil {
		fail(w, http.StatusBadRequest, "email non valida")
		return
	}
	if len(in.Password) < minPassword {
		fail(w, http.StatusBadRequest, "la password deve avere almeno 8 caratteri")
		return
	}
	if !validRole(in.Role) {
		fail(w, http.StatusBadRequest, "ruolo non valido")
		return
	}
	h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		s.internal(w, err)
		return
	}
	var id int64
	err = s.st.Pool.QueryRow(r.Context(), `INSERT INTO users(email,password_hash,role) VALUES($1,$2,$3)
		ON CONFLICT (email) DO NOTHING RETURNING id`, in.Email, string(h), in.Role).Scan(&id)
	if err != nil {
		fail(w, http.StatusConflict, "esiste già un utente con questa email")
		return
	}
	w.WriteHeader(http.StatusCreated)
	reply(w, map[string]int64{"id": id})
}

// updateUser cambia ruolo e, se indicata, la password di un utente.
func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var in struct{ Role, Password string }
	if !decode(w, r, &in) {
		return
	}
	if !validRole(in.Role) {
		fail(w, http.StatusBadRequest, "ruolo non valido")
		return
	}
	if in.Role != "admin" && s.isLastAdmin(r, id) {
		fail(w, http.StatusBadRequest, "deve restare almeno un amministratore")
		return
	}
	if in.Password != "" && len(in.Password) < minPassword {
		fail(w, http.StatusBadRequest, "la password deve avere almeno 8 caratteri")
		return
	}
	tx, err := s.st.Pool.Begin(r.Context())
	if err != nil {
		s.internal(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err := tx.Exec(r.Context(), `UPDATE users SET role=$2 WHERE id=$1`, id, in.Role); err != nil {
		s.internal(w, err)
		return
	}
	if in.Password != "" {
		h, _ := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
		if _, err := tx.Exec(r.Context(), `UPDATE users SET password_hash=$2 WHERE id=$1`, id, string(h)); err != nil {
			s.internal(w, err)
			return
		}
		// Chiude le sessioni aperte con la vecchia password.
		if _, err := tx.Exec(r.Context(), `DELETE FROM sessions WHERE user_id=$1`, id); err != nil {
			s.internal(w, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if id == currentUser(r).ID {
		fail(w, http.StatusBadRequest, "non puoi eliminare il tuo utente")
		return
	}
	if s.isLastAdmin(r, id) {
		fail(w, http.StatusBadRequest, "deve restare almeno un amministratore")
		return
	}
	if _, err := s.st.Pool.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) isLastAdmin(r *http.Request, id int64) bool {
	var last bool
	s.st.Pool.QueryRow(r.Context(), `SELECT role='admin' AND (SELECT count(*) FROM users WHERE role='admin') = 1 FROM users WHERE id=$1`, id).Scan(&last)
	return last
}

// changeOwnPassword permette a ogni utente di cambiare la propria password.
func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	u := currentUser(r)
	var hash string
	if err := s.st.Pool.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1`, u.ID).Scan(&hash); err != nil {
		s.internal(w, err)
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Old)) != nil {
		fail(w, http.StatusBadRequest, "la password attuale non è corretta")
		return
	}
	if len(in.New) < minPassword {
		fail(w, http.StatusBadRequest, "la nuova password deve avere almeno 8 caratteri")
		return
	}
	h, _ := bcrypt.GenerateFromPassword([]byte(in.New), bcrypt.DefaultCost)
	c, _ := r.Cookie(cookieName)
	// Chiude le altre sessioni, mantiene quella corrente.
	if _, err := s.st.Pool.Exec(r.Context(), `WITH u AS (UPDATE users SET password_hash=$2 WHERE id=$1)
		DELETE FROM sessions WHERE user_id=$1 AND token<>$3`, u.ID, string(h), c.Value); err != nil {
		s.internal(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
