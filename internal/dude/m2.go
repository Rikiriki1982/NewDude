// Package dude legge il database di MikroTik The Dude (dude.db) per
// importarne dispositivi, mappe e collegamenti in NewDude.
//
// dude.db è un database SQLite. La tabella objs contiene un oggetto per riga,
// serializzato nel formato binario "M2" di RouterOS: una sequenza di campi,
// ognuno con una chiave di 3 byte, un byte di tipo e il valore.
package dude

import (
	"encoding/binary"
	"fmt"
	"unicode/utf8"
)

// Obj è un oggetto M2 decodificato: chiave del campo -> valore.
// I valori possono essere bool, uint32, uint64, string, []byte, []uint32,
// []uint64, []string, Obj o []any.
type Obj map[uint32]any

// ParseM2 decodifica un oggetto M2, compreso il prefisso "M2".
func ParseM2(b []byte) (Obj, error) {
	if len(b) < 2 || b[0] != 'M' || b[1] != '2' {
		return nil, fmt.Errorf("oggetto senza intestazione M2")
	}
	return parseFields(b[2:])
}

type reader struct {
	b   []byte
	pos int
	err error
}

func (r *reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || r.pos+n > len(r.b) {
		r.err = fmt.Errorf("oggetto M2 troncato alla posizione %d", r.pos)
		return nil
	}
	v := r.b[r.pos : r.pos+n]
	r.pos += n
	return v
}

func (r *reader) u8() int {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return int(b[0])
}

func (r *reader) u16() int {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return int(binary.LittleEndian.Uint16(b))
}

func parseFields(b []byte) (Obj, error) {
	r := &reader{b: b}
	out := Obj{}
	for r.pos < len(b) && r.err == nil {
		h := r.take(4)
		if h == nil {
			break
		}
		key := uint32(h[0]) | uint32(h[1])<<8 | uint32(h[2])<<16
		var v any
		switch t := h[3]; t {
		case 0x00:
			v = false
		case 0x01:
			v = true
		case 0x08:
			if x := r.take(4); x != nil {
				v = binary.LittleEndian.Uint32(x)
			}
		case 0x09:
			v = uint32(r.u8())
		case 0x10:
			if x := r.take(8); x != nil {
				v = binary.LittleEndian.Uint64(x)
			}
		case 0x11:
			v = uint64(r.u8())
		case 0x18:
			v = clone(r.take(16))
		case 0x20, 0x30:
			raw := clone(r.take(r.u16()))
			if t == 0x20 {
				v = decodeText(raw)
			} else {
				v = raw
			}
		case 0x21, 0x31:
			raw := clone(r.take(r.u8()))
			if t == 0x21 {
				v = decodeText(raw)
			} else {
				v = raw
			}
		case 0x28, 0x29:
			n := 0
			if t == 0x28 {
				n = r.u16()
			} else {
				n = r.u8()
			}
			v = nested(r.take(n))
		case 0x88:
			n := r.u16()
			raw := r.take(4 * n)
			a := make([]uint32, 0, n)
			for i := 0; raw != nil && i < n; i++ {
				a = append(a, binary.LittleEndian.Uint32(raw[4*i:]))
			}
			v = a
		case 0x90:
			n := r.u16()
			raw := r.take(8 * n)
			a := make([]uint64, 0, n)
			for i := 0; raw != nil && i < n; i++ {
				a = append(a, binary.LittleEndian.Uint64(raw[8*i:]))
			}
			v = a
		case 0x98:
			n := r.u16()
			raw := r.take(16 * n)
			a := make([]any, 0, n)
			for i := 0; raw != nil && i < n; i++ {
				a = append(a, clone(raw[16*i:16*i+16]))
			}
			v = a
		case 0xA0:
			n := r.u16()
			a := make([]string, 0, n)
			for i := 0; i < n && r.err == nil; i++ {
				a = append(a, decodeText(r.take(r.u16())))
			}
			v = a
		case 0xA8, 0xB0:
			n := r.u16()
			a := make([]any, 0, n)
			for i := 0; i < n && r.err == nil; i++ {
				raw := r.take(r.u16())
				if t == 0xA8 {
					a = append(a, nested(raw))
				} else {
					a = append(a, clone(raw))
				}
			}
			v = a
		default:
			return nil, fmt.Errorf("tipo di campo M2 sconosciuto 0x%02x (chiave 0x%06x)", t, key)
		}
		if r.err != nil {
			return nil, r.err
		}
		out[key] = v
	}
	if r.err != nil {
		return nil, r.err
	}
	return out, nil
}

// nested decodifica un oggetto annidato; se non è M2 resta come byte.
func nested(b []byte) any {
	if o, err := ParseM2(b); err == nil {
		return o
	}
	return clone(b)
}

func clone(b []byte) []byte {
	if b == nil {
		return nil
	}
	return append([]byte(nil), b...)
}

// cp1252 traduce i byte 0x80-0x9F di Windows-1252; gli altri coincidono con Latin-1.
var cp1252 = [32]rune{
	'€', 0x81, '‚', 'ƒ', '„', '…', '†', '‡', 'ˆ', '‰', 'Š', '‹', 'Œ', 0x8D, 'Ž', 0x8F,
	0x90, '‘', '’', '“', '”', '•', '–', '—', '˜', '™', 'š', '›', 'œ', 0x9D, 'ž', 'Ÿ',
}

// decodeText legge i testi del Dude: UTF-8 se valido, altrimenti Windows-1252
// (il client Windows del Dude salva così le lettere accentate, es. "Gambolò").
func decodeText(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	rs := make([]rune, 0, len(b))
	for _, c := range b {
		switch {
		case c < 0x80:
			rs = append(rs, rune(c))
		case c < 0xA0:
			rs = append(rs, cp1252[c-0x80])
		default:
			rs = append(rs, rune(c))
		}
	}
	return string(rs)
}

// Accessori tipizzati: restituiscono lo zero del tipo se il campo manca.

func (o Obj) U32(k uint32) uint32 {
	switch v := o[k].(type) {
	case uint32:
		return v
	case uint64:
		return uint32(v)
	}
	return 0
}

func (o Obj) Has(k uint32) bool { _, ok := o[k]; return ok }

func (o Obj) Str(k uint32) string {
	s, _ := o[k].(string)
	return s
}

func (o Obj) Bytes(k uint32) []byte {
	b, _ := o[k].([]byte)
	return b
}

func (o Obj) Bool(k uint32) bool {
	b, _ := o[k].(bool)
	return b
}

func (o Obj) U32s(k uint32) []uint32 {
	a, _ := o[k].([]uint32)
	return a
}
