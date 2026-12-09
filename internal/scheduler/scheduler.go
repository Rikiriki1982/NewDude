// Package scheduler esegue le sonde a intervalli regolari con un pool di worker
// e salva risultati e cambi di stato nel database a lotti.
package scheduler

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Rikiriki1982/newdude/internal/probe"
	"github.com/Rikiriki1982/newdude/internal/store"
)

type Config struct {
	Workers        int           // sonde eseguite in parallelo
	ReloadInterval time.Duration // ogni quanto rileggere l'elenco sonde dal DB
	FlushInterval  time.Duration // ogni quanto scrivere le metriche
	FlushSize      int           // scrive prima se il lotto supera questa dimensione
}

func DefaultConfig() Config {
	return Config{Workers: 64, ReloadInterval: 30 * time.Second, FlushInterval: 2 * time.Second, FlushSize: 5000}
}

type entry struct {
	spec    store.ProbeSpec
	next    time.Time
	running bool
}

type result struct {
	spec store.ProbeSpec
	at   time.Time
	dur  time.Duration
	res  probe.Result
}

// Stats sono contatori letti dall'endpoint di stato.
type Stats struct {
	Probes      int64   `json:"probes"`
	Checks      int64   `json:"checks"`
	Down        int64   `json:"down_now"`
	Skipped     int64   `json:"skipped_busy"`
	Metrics     int64   `json:"metrics_written"`
	WriteErrors int64   `json:"write_errors"`
	AvgCheckMs  float64 `json:"avg_check_ms"`
	LagMs       float64 `json:"max_lag_ms_last_tick"`
}

type Scheduler struct {
	cfg   Config
	store *store.Store
	reg   probe.Registry
	log   *slog.Logger

	mu      sync.Mutex
	entries map[int64]*entry

	jobs    chan *entry
	results chan result

	probes, checks, down, skipped, metrics, writeErrs atomic.Int64
	checkMicros                                       atomic.Int64
	lagMicros                                         atomic.Int64
}

func New(cfg Config, st *store.Store, reg probe.Registry, log *slog.Logger) *Scheduler {
	return &Scheduler{
		cfg: cfg, store: st, reg: reg, log: log,
		entries: map[int64]*entry{},
		jobs:    make(chan *entry, cfg.Workers*2),
		results: make(chan result, cfg.Workers*4),
	}
}

func (s *Scheduler) Stats() Stats {
	c := s.checks.Load()
	avg := 0.0
	if c > 0 {
		avg = float64(s.checkMicros.Load()) / float64(c) / 1000
	}
	return Stats{
		Probes: s.probes.Load(), Checks: c, Down: s.down.Load(), Skipped: s.skipped.Load(),
		Metrics: s.metrics.Load(), WriteErrors: s.writeErrs.Load(), AvgCheckMs: avg,
		LagMs: float64(s.lagMicros.Load()) / 1000,
	}
}

// Run blocca finché ctx non viene annullato.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.reload(ctx); err != nil {
		return err
	}
	states, err := s.store.LoadStates(ctx)
	if err != nil {
		return err
	}
	for _, st := range states {
		if st == probe.StatusDown {
			s.down.Add(1)
		}
	}

	var wg sync.WaitGroup
	for i := 0; i < s.cfg.Workers; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.worker(ctx) }()
	}
	writerDone := make(chan struct{})
	go func() { s.writer(states); close(writerDone) }()

	tick := time.NewTicker(200 * time.Millisecond)
	reload := time.NewTicker(s.cfg.ReloadInterval)
	defer tick.Stop()
	defer reload.Stop()

loop:
	for {
		select {
		case <-ctx.Done():
			break loop
		case now := <-tick.C:
			s.dispatch(now)
		case <-reload.C:
			if err := s.reload(ctx); err != nil {
				s.log.Error("ricarica sonde fallita", "err", err)
			}
		}
	}
	close(s.jobs)
	wg.Wait()
	close(s.results)
	<-writerDone
	return nil
}

func (s *Scheduler) reload(ctx context.Context) error {
	specs, err := s.store.LoadProbes(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[int64]bool, len(specs))
	for _, sp := range specs {
		seen[sp.ID] = true
		if e, ok := s.entries[sp.ID]; ok {
			e.spec = sp
			continue
		}
		// Prima esecuzione sparsa sull'intervallo, per non partire tutte insieme.
		jitter := time.Duration(rand.Int64N(int64(sp.Interval) + 1))
		s.entries[sp.ID] = &entry{spec: sp, next: now.Add(jitter)}
	}
	for id := range s.entries {
		if !seen[id] {
			delete(s.entries, id)
		}
	}
	s.probes.Store(int64(len(s.entries)))
	return nil
}

func (s *Scheduler) dispatch(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var maxLag time.Duration
	for _, e := range s.entries {
		if e.running || now.Before(e.next) {
			continue
		}
		if lag := now.Sub(e.next); lag > maxLag {
			maxLag = lag
		}
		select {
		case s.jobs <- e:
			e.running = true
			e.next = e.next.Add(e.spec.Interval)
			if e.next.Before(now) { // in ritardo di più di un intervallo: riparte da adesso
				e.next = now.Add(e.spec.Interval)
			}
		default:
			s.skipped.Add(1) // worker tutti occupati: riprova al prossimo tick
		}
	}
	s.lagMicros.Store(maxLag.Microseconds())
}

func (s *Scheduler) worker(ctx context.Context) {
	for e := range s.jobs {
		s.mu.Lock()
		sp := e.spec
		s.mu.Unlock()
		start := time.Now()
		pctx, cancel := context.WithTimeout(ctx, sp.Timeout+2*time.Second)
		res := s.reg.Run(pctx, sp)
		cancel()
		dur := time.Since(start)
		s.mu.Lock()
		e.running = false
		s.mu.Unlock()
		if ctx.Err() != nil {
			continue // in chiusura: risultato non affidabile
		}
		s.results <- result{spec: sp, at: start, dur: dur, res: res}
	}
}

// writer possiede la mappa degli stati: nessun lock necessario.
func (s *Scheduler) writer(states map[int64]string) {
	var ms []store.Metric
	var ups []store.StateUpdate
	flush := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := s.store.WriteMetrics(ctx, ms); err != nil {
			s.writeErrs.Add(1)
			s.log.Error("scrittura metriche fallita", "err", err, "n", len(ms))
		} else {
			s.metrics.Add(int64(len(ms)))
		}
		if err := s.store.WriteStates(ctx, ups); err != nil {
			s.writeErrs.Add(1)
			s.log.Error("scrittura stati fallita", "err", err, "n", len(ups))
		}
		ms, ups = ms[:0], ups[:0]
	}
	t := time.NewTicker(s.cfg.FlushInterval)
	defer t.Stop()
	for {
		select {
		case r, ok := <-s.results:
			if !ok {
				flush()
				return
			}
			s.checks.Add(1)
			s.checkMicros.Add(r.dur.Microseconds())
			for _, smp := range r.res.Samples {
				ms = append(ms, store.Metric{Time: r.at, ProbeID: r.spec.ID, Name: smp.Name, Value: smp.Value})
			}
			if r.res.Neighbors != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				if err := s.store.WriteNeighbors(ctx, r.spec.DeviceID, r.res.Neighbors); err != nil {
					s.log.Error("scrittura vicini fallita", "device", r.spec.DeviceName, "err", err)
				}
				cancel()
			}
			old, known := states[r.spec.ID]
			if !known {
				old = probe.StatusUnknown
			}
			changed := old != r.res.Status
			if changed {
				if r.res.Status == probe.StatusDown {
					s.down.Add(1)
					s.log.Warn("sonda giù", "device", r.spec.DeviceName, "kind", r.spec.Kind, "msg", r.res.Message)
				} else if old == probe.StatusDown {
					s.down.Add(-1)
					s.log.Info("sonda di nuovo su", "device", r.spec.DeviceName, "kind", r.spec.Kind)
				}
			}
			states[r.spec.ID] = r.res.Status
			ups = append(ups, store.StateUpdate{
				ProbeID: r.spec.ID, Status: r.res.Status, OldStatus: old,
				Message: r.res.Message, At: r.at, Changed: changed,
			})
			if len(ms) >= s.cfg.FlushSize {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}
