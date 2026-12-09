package dude

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/binary"
	"path/filepath"
	"testing"
)

// m2 costruisce un oggetto M2 per i test. I valori ammessi sono bool,
// uint32 (u32), string (stringa corta), []byte (raw corto) e []uint32.
type field struct {
	key uint32
	val any
}

func m2(fields ...field) []byte {
	var b bytes.Buffer
	b.WriteString("M2")
	for _, f := range fields {
		b.Write([]byte{byte(f.key), byte(f.key >> 8), byte(f.key >> 16)})
		switch v := f.val.(type) {
		case bool:
			if v {
				b.WriteByte(0x01)
			} else {
				b.WriteByte(0x00)
			}
		case uint32:
			b.WriteByte(0x08)
			binary.Write(&b, binary.LittleEndian, v)
		case string:
			b.WriteByte(0x21)
			b.WriteByte(byte(len(v)))
			b.WriteString(v)
		case []byte:
			b.WriteByte(0x31)
			b.WriteByte(byte(len(v)))
			b.Write(v)
		case []uint32:
			b.WriteByte(0x88)
			binary.Write(&b, binary.LittleEndian, uint16(len(v)))
			for _, x := range v {
				binary.Write(&b, binary.LittleEndian, x)
			}
		default:
			panic("tipo non gestito")
		}
	}
	return b.Bytes()
}

func ip(a, b, c, d byte) uint32 { return binary.LittleEndian.Uint32([]byte{a, b, c, d}) }

func typ(t uint32) field { return field{keyType, []uint32{t}} }

func TestParseM2(t *testing.T) {
	raw := m2(typ(15), field{keyName, "Router"}, field{0x101010, true}, field{devAddresses, []uint32{ip(10, 0, 0, 1)}})
	// Campi annidati e tipi lunghi.
	raw = append(raw, 0x01, 0x02, 0x10, 0x11, 0x07) // u64 corto
	raw = append(raw, 0x02, 0x02, 0x10, 0x20, 0x03, 0x00, 'a', 'b', 'c')
	o, err := ParseM2(raw)
	if err != nil {
		t.Fatal(err)
	}
	if objType(o) != 15 || o.Str(keyName) != "Router" || !o.Bool(0x101010) || o.U32s(devAddresses)[0] != ip(10, 0, 0, 1) {
		t.Fatalf("decodifica errata: %v", o)
	}
	if o[0x100201] != uint64(7) || o.Str(0x100202) != "abc" {
		t.Fatalf("campi lunghi errati: %v %v", o[0x100201], o[0x100202])
	}
	if _, err := ParseM2(raw[:len(raw)-1]); err == nil {
		t.Fatal("atteso errore su oggetto troncato")
	}
	if _, err := ParseM2([]byte("XX")); err == nil {
		t.Fatal("atteso errore senza intestazione M2")
	}
}

func TestDecodeText(t *testing.T) {
	if s := decodeText([]byte("Gambol\xf2")); s != "Gambolò" {
		t.Fatalf("Windows-1252: %q", s)
	}
	if s := decodeText([]byte("Gambolò")); s != "Gambolò" {
		t.Fatalf("UTF-8: %q", s)
	}
}

func TestStaticText(t *testing.T) {
	if s := staticText("[Device.Name]\r\nSERVER "); s != "SERVER" {
		t.Fatalf("%q", s)
	}
}

// fixture: due mappe (Backbone con una sottomappa, Sede con due dispositivi,
// una rete e un'etichetta), quattro collegamenti di cui uno rotto.
func fixture() map[uint32][]byte {
	return map[uint32][]byte{
		1: m2(typ(typeMap), field{keyName, "Backbone"}),
		2: m2(typ(typeMap), field{keyName, "Sede \xf2"}),
		10: m2(typ(typeDevice), field{keyName, "GW"}, field{devAddresses, []uint32{ip(10, 1, 1, 1), ip(10, 2, 2, 2)}},
			field{devMAC, []byte{0x48, 0x8f, 0x5a, 1, 2, 3, 0x48, 0x8f, 0x5a, 1, 2, 4}}),
		11: m2(typ(typeDevice), field{keyName, "AP"}, field{devAddresses, []uint32{ip(10, 1, 1, 2)}},
			field{devMAC, []byte{0x24, 0x5a, 0x4c, 1, 2, 3}}),
		12: m2(typ(typeDevice), field{keyName, "Senza mappa"}),
		20: m2(typ(typeNetwork), field{keyName, "EOLO"}),
		30: m2(typ(typeLinkType), field{keyName, "gigabit ethernet"}),
		40: m2(typ(typeLink), field{linkType, uint32(30)}),
		// Elementi della mappa Sede.
		100: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(0)}, field{elTarget, uint32(10)}, field{elX, uint32(50)}, field{elY, uint32(60)}),
		101: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(0)}, field{elTarget, uint32(11)}, field{elX, uint32(200)}, field{elY, uint32(60)}),
		102: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(0)}, field{elTarget, uint32(20)}, field{elX, uint32(120)}, field{elY, uint32(0)}),
		103: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(0)}, field{elTarget, uint32(0xffffffff)}, field{elStyle, uint32(3)},
			field{keyName, "[Device.Name] Armadio"}, field{elX, uint32(0)}, field{elY, uint32(0)}),
		110: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(1)}, field{elLinkA, uint32(100)}, field{elLinkB, uint32(101)}, field{elLinkObj, uint32(40)}),
		111: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(1)}, field{elLinkA, uint32(100)}, field{elLinkB, uint32(102)}),
		112: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(1)}, field{elLinkA, uint32(100)}, field{elLinkB, uint32(999)}),
		113: m2(typ(typeElement), field{elMap, uint32(2)}, field{elIsLink, uint32(1)}, field{elLinkA, uint32(100)}, field{elLinkB, uint32(200)}),
		// Mappa Backbone: rimando alla mappa Sede.
		200: m2(typ(typeElement), field{elMap, uint32(1)}, field{elIsLink, uint32(0)}, field{elTarget, uint32(2)}, field{elX, uint32(10)}, field{elY, uint32(10)}),
	}
}

func TestOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dude.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE objs (id integer primary key, obj blob)`); err != nil {
		t.Fatal(err)
	}
	for id, b := range fixture() {
		if _, err := db.Exec(`INSERT INTO objs VALUES(?,?)`, id, b); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`INSERT INTO objs VALUES(5000, X'4d32ffff')`) // oggetto illeggibile
	db.Close()

	d, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Maps) != 2 || d.Maps[1].Name != "Sede ò" {
		t.Fatalf("mappe: %+v", d.Maps)
	}
	if len(d.Devices) != 3 {
		t.Fatalf("dispositivi: %+v", d.Devices)
	}
	gw := d.Devices[0]
	if gw.Name != "GW" || len(gw.Addresses) != 2 || gw.Addresses[0] != "10.1.1.1" || !gw.MikroTik || gw.MAC != "48:8f:5a:01:02:03" {
		t.Fatalf("GW: %+v", gw)
	}
	if d.Devices[1].MikroTik {
		t.Fatal("AP Ubiquiti riconosciuto come MikroTik")
	}
	kinds := map[ElementKind]int{}
	for _, e := range d.Elements {
		kinds[e.Kind]++
		if e.Kind == ElemLabel && e.Text != "Armadio" {
			t.Fatalf("etichetta: %q", e.Text)
		}
		if e.Kind == ElemCloud && e.Text != "EOLO" {
			t.Fatalf("rete: %q", e.Text)
		}
		if e.Kind == ElemSubmap && e.Target != 2 {
			t.Fatalf("sottomappa: %+v", e)
		}
	}
	if kinds[ElemDevice] != 2 || kinds[ElemSubmap] != 1 || kinds[ElemCloud] != 1 || kinds[ElemLabel] != 1 {
		t.Fatalf("elementi: %v", kinds)
	}
	if len(d.Links) != 2 || d.Links[0].Type != "gigabit ethernet" || d.Links[1].Type != "" {
		t.Fatalf("collegamenti: %+v", d.Links)
	}
	if d.Skipped["collegamenti con un'estremità mancante"] != 1 || d.Skipped["collegamenti verso elementi di un'altra mappa"] != 1 ||
		d.Skipped["oggetti illeggibili"] != 1 {
		t.Fatalf("scartati: %v", d.Skipped)
	}
}

func TestOpenNotDude(t *testing.T) {
	path := filepath.Join(t.TempDir(), "altro.db")
	db, _ := sql.Open("sqlite", path)
	db.Exec(`CREATE TABLE x (a)`)
	db.Close()
	if _, err := Open(context.Background(), path); err == nil {
		t.Fatal("atteso errore su un database che non è del Dude")
	}
}
