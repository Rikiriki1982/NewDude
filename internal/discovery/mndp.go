// Package discovery trova i dispositivi MikroTik in rete.
package discovery

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"strings"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// Tipi TLV del protocollo MNDP (MikroTik Neighbor Discovery Protocol).
const (
	tlvMAC       = 1
	tlvIdentity  = 5
	tlvVersion   = 7
	tlvPlatform  = 8
	tlvBoard     = 12
	tlvInterface = 16
	tlvIPv4      = 17
)

// ParseMNDP decodifica un pacchetto MNDP: 4 byte di intestazione, poi TLV
// con tipo e lunghezza a 16 bit big endian.
func ParseMNDP(b []byte) (store.Discovered, error) {
	var d store.Discovered
	if len(b) < 4 {
		return d, fmt.Errorf("pacchetto troppo corto")
	}
	b = b[4:]
	for len(b) >= 4 {
		t := binary.BigEndian.Uint16(b[0:2])
		l := int(binary.BigEndian.Uint16(b[2:4]))
		if 4+l > len(b) {
			return d, fmt.Errorf("TLV %d troncato", t)
		}
		v := b[4 : 4+l]
		switch t {
		case tlvMAC:
			if l == 6 {
				d.MAC = strings.ToUpper(net.HardwareAddr(v).String())
			}
		case tlvIdentity:
			d.Identity = string(v)
		case tlvVersion:
			d.Version = string(v)
		case tlvPlatform:
			d.Platform = string(v)
		case tlvBoard:
			d.Board = string(v)
		case tlvInterface:
			d.Interface = string(v)
		case tlvIPv4:
			if l == 4 {
				d.Address = net.IP(v).String()
			}
		}
		b = b[4+l:]
	}
	if d.MAC == "" {
		return d, fmt.Errorf("MAC mancante")
	}
	d.Source = "mndp"
	return d, nil
}

// ListenMNDP ascolta gli annunci MNDP sulla porta UDP 5678 e li salva.
func ListenMNDP(ctx context.Context, addr string, st *store.Store, log *slog.Logger) error {
	pc, err := net.ListenPacket("udp4", addr)
	if err != nil {
		return err
	}
	go func() { <-ctx.Done(); pc.Close() }()
	buf := make([]byte, 1500)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		d, err := ParseMNDP(buf[:n])
		if err != nil {
			continue
		}
		if d.Address == "" {
			if ua, ok := from.(*net.UDPAddr); ok {
				d.Address = ua.IP.String()
			}
		}
		if err := st.UpsertDiscovered(ctx, d); err != nil {
			log.Error("salvataggio dispositivo scoperto fallito", "err", err)
		}
	}
}
