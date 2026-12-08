package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

func parseInt(s string) (int64, error) { return strconv.ParseInt(s, 10, 64) }

type point struct {
	T int64    `json:"t"` // secondi Unix
	V *float64 `json:"v"`
}

// metrics restituisce una serie aggregata. I contatori (*_bytes) vengono
// convertiti in bit al secondo; gli altri valori sono medie per intervallo.
//
//	GET /api/metrics?probe=12&name=cpu.load_pct&range=86400
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	probeID, err := parseInt(q.Get("probe"))
	name := q.Get("name")
	if err != nil || name == "" {
		fail(w, http.StatusBadRequest, "servono probe e name")
		return
	}
	rng, _ := parseInt(q.Get("range"))
	if rng <= 0 {
		rng = 3600
	}
	if rng > 400*86400 {
		rng = 400 * 86400
	}
	step := rng / 300 // circa 300 punti per grafico
	if step < 30 {
		step = 30
	}
	to := time.Now()
	from := to.Add(-time.Duration(rng) * time.Second)

	var sql string
	if strings.HasSuffix(name, "_bytes") {
		sql = `WITH b AS (
			SELECT floor(extract(epoch FROM time)/$4)::bigint*$4 AS t, max(value) AS v
			FROM metrics WHERE probe_id=$1 AND name=$2 AND time >= $3 GROUP BY 1)
		SELECT t, CASE WHEN v >= lag(v) OVER w AND t > lag(t) OVER w
		               THEN (v - lag(v) OVER w) * 8 / (t - lag(t) OVER w) END
		FROM b WINDOW w AS (ORDER BY t) ORDER BY t`
	} else {
		sql = `SELECT floor(extract(epoch FROM time)/$4)::bigint*$4 AS t, avg(value)
		FROM metrics WHERE probe_id=$1 AND name=$2 AND time >= $3 GROUP BY 1 ORDER BY 1`
	}
	rows, err := s.st.Pool.Query(r.Context(), sql, probeID, name, from, step)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.T, &p.V); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, p)
	}
	unit := ""
	switch {
	case strings.HasSuffix(name, "_bytes"):
		unit = "bps"
	case strings.HasSuffix(name, "_pct"):
		unit = "%"
	case strings.HasSuffix(name, "_ms"):
		unit = "ms"
	case strings.HasSuffix(name, "_s"):
		unit = "s"
	}
	reply(w, map[string]any{"name": name, "unit": unit, "step": step, "points": out})
}

func (s *Server) metricNames(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	rows, err := s.st.Pool.Query(r.Context(), `SELECT DISTINCT name FROM metrics WHERE probe_id=$1 AND time > now() - interval '1 day' ORDER BY name`, id)
	if err != nil {
		s.internal(w, err)
		return
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			s.internal(w, err)
			return
		}
		out = append(out, n)
	}
	reply(w, out)
}
