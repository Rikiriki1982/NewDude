package probe

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// RouterOS legge risorse e interfacce tramite l'API REST di RouterOS 7.
type RouterOS struct {
	client *http.Client
}

func NewRouterOS() *RouterOS {
	tr := &http.Transport{
		// I router hanno quasi sempre certificati autofirmati.
		// TODO: permettere di fissare il certificato (pinning) per dispositivo.
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true},
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     90 * time.Second,
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	}
	return &RouterOS{client: &http.Client{Transport: tr}}
}

func (r *RouterOS) baseURL(p store.ProbeSpec) string {
	scheme := p.APIScheme
	if scheme == "" {
		scheme = "https"
	}
	host := p.Address
	if p.APIPort > 0 {
		host = net.JoinHostPort(p.Address, strconv.Itoa(p.APIPort))
	}
	return scheme + "://" + host + "/rest"
}

func (r *RouterOS) get(ctx context.Context, p store.ProbeSpec, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL(p)+path, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(p.APIUser, p.APIPass)
	resp, err := r.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: HTTP %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (r *RouterOS) Probe(ctx context.Context, p store.ProbeSpec) Result {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()

	var res map[string]string
	if err := r.get(ctx, p, "/system/resource", &res); err != nil {
		return down("%v", err)
	}
	var samples []Sample
	if v, ok := num(res["cpu-load"]); ok {
		samples = append(samples, Sample{"cpu.load_pct", v})
	}
	free, ok1 := num(res["free-memory"])
	total, ok2 := num(res["total-memory"])
	if ok1 && ok2 && total > 0 {
		samples = append(samples, Sample{"mem.used_pct", (total - free) / total * 100})
	}
	if up, ok := ParseUptime(res["uptime"]); ok {
		samples = append(samples, Sample{"uptime_s", up.Seconds()})
	}

	samples = append(samples, r.clients(ctx, p)...)

	var ifaces []map[string]string
	if err := r.get(ctx, p, "/interface", &ifaces); err != nil {
		return Result{Status: StatusUp, Message: "interfacce non lette: " + err.Error(), Samples: samples}
	}
	for _, it := range ifaces {
		name := it["name"]
		if name == "" || it["disabled"] == "true" {
			continue
		}
		if v, ok := num(it["rx-byte"]); ok {
			samples = append(samples, Sample{"if." + name + ".rx_bytes", v})
		}
		if v, ok := num(it["tx-byte"]); ok {
			samples = append(samples, Sample{"if." + name + ".tx_bytes", v})
		}
		running := 0.0
		if it["running"] == "true" {
			running = 1
		}
		samples = append(samples, Sample{"if." + name + ".running", running})
	}
	msg := strings.TrimSpace(res["version"])
	if b := res["board-name"]; b != "" {
		msg = b + " " + msg
	}
	return Result{Status: StatusUp, Message: msg, Samples: samples}
}

// clients conta chi è collegato al dispositivo: client wireless (vecchio
// pacchetto wireless e nuovo wifi/wifiwave2), sessioni PPP attive (es.
// PPPoE) e lease DHCP assegnati. Le voci che il router non ha (pacchetto non
// installato, servizio non configurato) vengono saltate.
func (r *RouterOS) clients(ctx context.Context, p store.ProbeSpec) []Sample {
	var out []Sample
	count := func(path string, keep func(map[string]string) bool) (int, bool) {
		var rows []map[string]string
		if err := r.get(ctx, p, path, &rows); err != nil {
			return 0, false
		}
		n := 0
		for _, row := range rows {
			if keep == nil || keep(row) {
				n++
			}
		}
		return n, true
	}
	wl, anyWL := 0, false
	for _, path := range []string{"/interface/wireless/registration-table", "/interface/wifi/registration-table", "/interface/wifiwave2/registration-table"} {
		if n, ok := count(path+"?.proplist=interface", nil); ok {
			wl += n
			anyWL = true
		}
	}
	if anyWL {
		out = append(out, Sample{"wireless.clients", float64(wl)})
	}
	if n, ok := count("/ppp/active?.proplist=name", nil); ok {
		out = append(out, Sample{"ppp.active", float64(n)})
	}
	if n, ok := count("/ip/dhcp-server/lease?.proplist=status", func(m map[string]string) bool { return m["status"] == "bound" }); ok {
		out = append(out, Sample{"dhcp.leases", float64(n)})
	}
	return out
}

func num(s string) (float64, bool) {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v, err == nil
}

// ParseUptime interpreta il formato RouterOS, per esempio "2w1d5h44m12s".
func ParseUptime(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	var total time.Duration
	n := 0
	seen := false
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
			n = n*10 + int(c-'0')
			seen = true
			continue
		case c == 'w':
			total += time.Duration(n) * 7 * 24 * time.Hour
		case c == 'd':
			total += time.Duration(n) * 24 * time.Hour
		case c == 'h':
			total += time.Duration(n) * time.Hour
		case c == 'm':
			total += time.Duration(n) * time.Minute
		case c == 's':
			total += time.Duration(n) * time.Second
		default:
			return 0, false
		}
		n = 0
	}
	if n != 0 { // numero finale senza unità
		return 0, false
	}
	return total, seen
}
