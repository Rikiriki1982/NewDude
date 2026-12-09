package dude

import (
	"context"
	"os"
	"testing"
)

// TestRealDatabase legge un dude.db vero, se indicato con DUDE_DB.
// Serve per verificare il lettore su un'installazione reale senza
// mettere il database nel repository.
func TestRealDatabase(t *testing.T) {
	path := os.Getenv("DUDE_DB")
	if path == "" {
		t.Skip("imposta DUDE_DB con il percorso di un dude.db")
	}
	d, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[ElementKind]int{}
	for _, e := range d.Elements {
		kinds[e.Kind]++
	}
	mt := 0
	for _, dev := range d.Devices {
		if dev.MikroTik {
			mt++
		}
	}
	t.Logf("oggetti %d, dispositivi %d (MikroTik %d), mappe %d, elementi %v, collegamenti %d, scartati %v",
		d.Objects, len(d.Devices), mt, len(d.Maps), kinds, len(d.Links), d.Skipped)
}
