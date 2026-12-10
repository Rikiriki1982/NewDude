package probe

import (
	"context"
	"time"

	"github.com/Rikiriki1982/newdude/internal/store"
	"github.com/Rikiriki1982/newdude/internal/uisp"
)

// UISP legge stato e metriche di un dispositivo Ubiquiti dal controller UISP.
type UISP struct {
	cache *uisp.Cache
}

func NewUISP() *UISP { return &UISP{cache: uisp.NewCache(30 * time.Second)} }

func (u *UISP) Probe(ctx context.Context, p store.ProbeSpec) Result {
	if p.ExternalID == "" || p.UISPURL == "" {
		return Result{Status: StatusUnknown, Message: "dispositivo non collegato a UISP"}
	}
	ctx, cancel := context.WithTimeout(ctx, p.Timeout+25*time.Second)
	defer cancel()
	d, ok, err := u.cache.Get(ctx, uisp.Config{URL: p.UISPURL, Token: p.UISPToken, InsecureTLS: p.UISPInsecure}, p.ExternalID)
	if err != nil {
		// Il controller non risponde: non sappiamo lo stato del dispositivo.
		return Result{Status: StatusUnknown, Message: err.Error()}
	}
	if !ok {
		return Result{Status: StatusUnknown, Message: "dispositivo non più presente in UISP"}
	}
	var samples []Sample
	add := func(name string, v *float64) {
		if v != nil {
			samples = append(samples, Sample{name, *v})
		}
	}
	add("cpu.load_pct", d.Overview.CPU)
	add("mem.used_pct", d.Overview.RAM)
	add("uptime_s", d.Overview.Uptime)
	add("wireless.signal_dbm", d.Overview.Signal)
	add("temperature_c", d.Overview.Temperature)
	add("wireless.capacity_down_bps", d.Overview.CapDown)
	add("wireless.capacity_up_bps", d.Overview.CapUp)
	rx, tx := d.Traffic()
	add("traffic.rx_bps", rx)
	add("traffic.tx_bps", tx)
	if d.IsAP() {
		add("wireless.clients", d.Overview.Stations)
	}
	if d.Pending() {
		// Come in UISP: in attesa di adozione = non attivo.
		return Result{Status: StatusDown, Message: "UISP: in attesa di adozione", Samples: samples}
	}
	if d.Overview.Status != "active" {
		return Result{Status: StatusDown, Message: "stato UISP: " + d.Overview.Status, Samples: samples}
	}
	return Result{Status: StatusUp, Message: d.Model() + " " + d.Identification.FirmwareVersion, Samples: samples}
}
