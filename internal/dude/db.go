package dude

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	_ "modernc.org/sqlite" // driver SQLite in Go puro (il binario è compilato senza CGO)
)

// Tipi di oggetto (campo 0xff0001) e chiavi dei campi usati, ricavati dal
// database di The Dude 6/7. Le altre chiavi (sonde, notifiche, grafici,
// impostazioni) non servono all'importazione.
const (
	keyType = 0xff0001
	keyID   = 0xfe0001
	keyName = 0xfe0010

	typeNetwork  = 16
	typeMap      = 10
	typeDevice   = 15
	typeElement  = 74
	typeLink     = 31
	typeLinkType = 34

	devAddresses = 0x101f40
	devMAC       = 0x101f44

	elMap     = 0x105dc0
	elIsLink  = 0x105dc2 // 0 = nodo, 1 = collegamento
	elStyle   = 0x105dc3 // 3 = elemento statico (testo o forma)
	elTarget  = 0x105dc4 // dispositivo, mappa o rete rappresentata
	elX       = 0x105dc5
	elY       = 0x105dc6
	elLinkA   = 0x105ddb
	elLinkB   = 0x105ddc
	elLinkObj = 0x105ddd

	linkType = 0x1055f6
)

// Device è un dispositivo del Dude.
type Device struct {
	ID        uint32
	Name      string
	Addresses []string // IPv4, il primo è quello principale
	MAC       string
	MikroTik  bool // riconosciuto dal produttore del MAC
}

// Map è una mappa di rete ("Network Map").
type Map struct {
	ID   uint32
	Name string
}

// ElementKind dice che cosa rappresenta un nodo sulla mappa.
type ElementKind string

const (
	ElemDevice ElementKind = "device"
	ElemSubmap ElementKind = "submap"
	ElemCloud  ElementKind = "cloud"
	ElemLabel  ElementKind = "label"
)

// Element è un nodo disegnato su una mappa.
type Element struct {
	ID     uint32
	MapID  uint32
	Kind   ElementKind
	Target uint32 // ID del dispositivo o della mappa (per device e submap)
	Text   string // nome della rete per cloud, testo per label
	X, Y   float64
}

// Link è un collegamento tra due elementi della stessa mappa.
type Link struct {
	ID    uint32 // ID dell'elemento grafico del collegamento
	MapID uint32
	A, B  uint32 // ID degli elementi collegati
	Type  string // es. "gigabit ethernet", "point to point"
}

// Database è il contenuto utile di un dude.db.
type Database struct {
	Devices  []Device
	Maps     []Map
	Elements []Element
	Links    []Link
	Skipped  map[string]int // elementi non importabili, per motivo
	Objects  int
}

// Open legge un dude.db in sola lettura. Il file non viene modificato.
func Open(ctx context.Context, path string) (*Database, error) {
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type='table' AND name='objs'`).Scan(&n); err != nil {
		return nil, fmt.Errorf("il file non è un database SQLite leggibile: %v", err)
	}
	if n == 0 {
		return nil, fmt.Errorf("il file non sembra un database di The Dude (manca la tabella objs)")
	}
	rows, err := db.QueryContext(ctx, `SELECT id, obj FROM objs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	objs := map[uint32]Obj{}
	bad := 0
	for rows.Next() {
		var id int64
		var blob []byte
		if err := rows.Scan(&id, &blob); err != nil {
			return nil, err
		}
		o, err := ParseM2(blob)
		if err != nil {
			bad++
			continue
		}
		objs[uint32(id)] = o
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	d := Build(objs)
	if bad > 0 {
		d.Skipped["oggetti illeggibili"] += bad
	}
	return d, nil
}

func objType(o Obj) uint32 {
	if a := o.U32s(keyType); len(a) > 0 {
		return a[0]
	}
	return 0
}

// Build estrae il modello dagli oggetti decodificati.
func Build(objs map[uint32]Obj) *Database {
	d := &Database{Skipped: map[string]int{}, Objects: len(objs)}
	typeOf := func(id uint32) uint32 {
		if o, ok := objs[id]; ok {
			return objType(o)
		}
		return 0
	}
	ids := make([]uint32, 0, len(objs))
	for id := range objs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })

	elements := map[uint32]Element{}
	for _, id := range ids {
		o := objs[id]
		switch objType(o) {
		case typeDevice:
			dev := Device{ID: id, Name: strings.TrimSpace(o.Str(keyName))}
			for _, a := range o.U32s(devAddresses) {
				var b [4]byte
				binary.LittleEndian.PutUint32(b[:], a)
				dev.Addresses = append(dev.Addresses, net.IP(b[:]).String())
			}
			// Il campo contiene uno o più MAC di 6 byte uno dopo l'altro.
			if mac := o.Bytes(devMAC); len(mac) >= 6 {
				dev.MAC = net.HardwareAddr(mac[:6]).String()
				dev.MikroTik = mikrotikOUI[dev.MAC[:8]]
			}
			d.Devices = append(d.Devices, dev)
		case typeMap:
			d.Maps = append(d.Maps, Map{ID: id, Name: strings.TrimSpace(o.Str(keyName))})
		case typeElement:
			if o.U32(elIsLink) != 0 {
				continue
			}
			e := Element{ID: id, MapID: o.U32(elMap), X: float64(int32(o.U32(elX))), Y: float64(int32(o.U32(elY)))}
			t := o.U32(elTarget)
			switch typeOf(t) {
			case typeDevice:
				e.Kind, e.Target = ElemDevice, t
			case typeMap:
				e.Kind, e.Target = ElemSubmap, t
			case typeNetwork:
				e.Kind, e.Text = ElemCloud, strings.TrimSpace(objs[t].Str(keyName))
			default:
				if o.U32(elStyle) != 3 {
					d.Skipped["elementi di tipo sconosciuto"]++
					continue
				}
				e.Kind, e.Text = ElemLabel, staticText(o.Str(keyName))
			}
			if typeOf(e.MapID) != typeMap {
				d.Skipped["elementi senza mappa"]++
				continue
			}
			elements[id] = e
			d.Elements = append(d.Elements, e)
		}
	}
	for _, id := range ids {
		o := objs[id]
		if objType(o) != typeElement || o.U32(elIsLink) == 0 {
			continue
		}
		l := Link{ID: id, MapID: o.U32(elMap), A: o.U32(elLinkA), B: o.U32(elLinkB)}
		ea, okA := elements[l.A]
		eb, okB := elements[l.B]
		switch {
		case !okA || !okB || l.A == l.B:
			d.Skipped["collegamenti con un'estremità mancante"]++
			continue
		case ea.MapID != l.MapID || eb.MapID != l.MapID:
			// Residui del Dude: collegamenti verso elementi di un'altra mappa,
			// che il Dude stesso non disegna.
			d.Skipped["collegamenti verso elementi di un'altra mappa"]++
			continue
		}
		if lo, ok := objs[o.U32(elLinkObj)]; ok {
			if lt, ok := objs[lo.U32(linkType)]; ok && objType(lt) == typeLinkType {
				l.Type = lt.Str(keyName)
			}
		}
		d.Links = append(d.Links, l)
	}
	return d
}

// staticText ripulisce il testo di un elemento statico: i segnaposto del
// Dude come [Device.Name] non hanno senso senza un dispositivo.
func staticText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if strings.Contains(s, "[") && strings.Contains(s, "]") {
		var b strings.Builder
		depth := 0
		for _, r := range s {
			switch {
			case r == '[':
				depth++
			case r == ']' && depth > 0:
				depth--
			case depth == 0:
				b.WriteRune(r)
			}
		}
		s = b.String()
	}
	return strings.TrimSpace(s)
}

// Prefissi MAC (OUI) assegnati a MikroTik (Routerboard.com).
var mikrotikOUI = map[string]bool{}

func init() {
	for _, p := range []string{
		"00:0c:42", "04:f4:1c", "08:55:31", "18:fd:74", "2c:c8:1b", "48:8f:5a", "48:a9:8a",
		"4c:5e:0c", "64:d1:54", "6c:3b:6b", "74:4d:28", "78:9a:18", "b8:69:f4", "c4:ad:34",
		"cc:2d:e0", "d4:01:c3", "d4:ca:6d", "dc:2c:6e", "e4:8d:8c", "f4:1e:57",
	} {
		mikrotikOUI[p] = true
	}
}
