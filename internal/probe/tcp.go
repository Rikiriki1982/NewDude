package probe

import (
	"context"
	"net"
	"strconv"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// TCP verifica che una porta accetti connessioni e misura il tempo di connessione.
type TCP struct{}

func (TCP) Probe(ctx context.Context, p store.ProbeSpec) Result {
	if p.Port <= 0 {
		return Result{Status: StatusUnknown, Message: "porta non configurata"}
	}
	d := net.Dialer{Timeout: p.Timeout}
	start := time.Now()
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(p.Address, strconv.Itoa(p.Port)))
	if err != nil {
		return down("porta %d chiusa: %v", p.Port, err)
	}
	c.Close()
	return Result{Status: StatusUp, Samples: []Sample{{"tcp.connect_ms", float64(time.Since(start).Microseconds()) / 1000}}}
}
