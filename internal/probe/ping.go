package probe

import (
	"context"
	"time"

	probing "github.com/prometheus-community/pro-bing"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// Ping invia 3 pacchetti ICMP e misura latenza e perdita.
// Privileged=true usa socket raw (serve CAP_NET_RAW, come nel container Docker);
// altrimenti usa socket ICMP non privilegiati (serve net.ipv4.ping_group_range).
type Ping struct {
	Privileged bool
}

func (pp *Ping) Probe(ctx context.Context, p store.ProbeSpec) Result {
	pinger, err := probing.NewPinger(p.Address)
	if err != nil {
		return down("risoluzione fallita: %v", err)
	}
	pinger.SetPrivileged(pp.Privileged)
	pinger.Count = 3
	pinger.Interval = 200 * time.Millisecond
	pinger.Timeout = p.Timeout
	if err := pinger.RunWithContext(ctx); err != nil {
		return down("ping fallito: %v", err)
	}
	st := pinger.Statistics()
	samples := []Sample{{"ping.loss_pct", st.PacketLoss}}
	if st.PacketsRecv == 0 {
		return Result{Status: StatusDown, Message: "nessuna risposta", Samples: samples}
	}
	samples = append(samples, Sample{"ping.rtt_ms", float64(st.AvgRtt.Microseconds()) / 1000})
	return Result{Status: StatusUp, Samples: samples}
}
