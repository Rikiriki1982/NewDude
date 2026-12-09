// Package probe contiene le sonde che interrogano i dispositivi.
package probe

import (
	"context"
	"fmt"

	"github.com/Rikiriki1982/newdude/internal/store"
)

const (
	StatusUp      = "up"
	StatusDown    = "down"
	StatusUnknown = "unknown"
)

// Sample è un valore misurato da una sonda.
type Sample struct {
	Name  string
	Value float64
}

// Result è l'esito di un controllo.
type Result struct {
	Status  string
	Message string
	Samples []Sample
	// Vicini visti dal dispositivo (solo RouterOS); nil = non letti.
	Neighbors []store.Neighbor
}

// Prober esegue un tipo di sonda.
type Prober interface {
	Probe(ctx context.Context, p store.ProbeSpec) Result
}

// Registry associa il tipo di sonda all'implementazione.
type Registry map[string]Prober

func NewRegistry(privilegedPing bool) Registry {
	return Registry{
		"ping":     &Ping{Privileged: privilegedPing},
		"tcp":      &TCP{},
		"routeros": NewRouterOS(),
		"snmp":     &SNMP{},
		"uisp":     NewUISP(),
	}
}

func (r Registry) Run(ctx context.Context, p store.ProbeSpec) Result {
	pr, ok := r[p.Kind]
	if !ok {
		return Result{Status: StatusUnknown, Message: fmt.Sprintf("tipo di sonda sconosciuto: %s", p.Kind)}
	}
	if p.CredErr != "" && (p.Kind == "routeros" || p.Kind == "snmp" || p.Kind == "uisp") {
		return Result{Status: StatusUnknown, Message: p.CredErr}
	}
	return pr.Probe(ctx, p)
}

func down(format string, a ...any) Result {
	return Result{Status: StatusDown, Message: fmt.Sprintf(format, a...)}
}
