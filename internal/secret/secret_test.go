package secret

import "testing"

func TestRoundTrip(t *testing.T) {
	b, _ := New("chiave-di-prova")
	enc, err := b.Seal("password123")
	if err != nil || enc == "password123" {
		t.Fatalf("cifratura: %q %v", enc, err)
	}
	dec, err := b.Open(enc)
	if err != nil || dec != "password123" {
		t.Fatalf("decifratura: %q %v", dec, err)
	}
	if v, _ := b.Open("in-chiaro"); v != "in-chiaro" {
		t.Fatal("i valori in chiaro devono passare invariati")
	}
	other, _ := New("altra-chiave")
	if _, err := other.Open(enc); err == nil {
		t.Fatal("una chiave diversa non deve decifrare")
	}
	var none *Box
	if _, err := none.Open(enc); err == nil {
		t.Fatal("senza chiave una credenziale cifrata deve dare errore")
	}
}
