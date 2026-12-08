package discovery

import (
	"encoding/binary"
	"testing"
)

func tlv(t uint16, v []byte) []byte {
	b := make([]byte, 4+len(v))
	binary.BigEndian.PutUint16(b[0:2], t)
	binary.BigEndian.PutUint16(b[2:4], uint16(len(v)))
	copy(b[4:], v)
	return b
}

func TestParseMNDP(t *testing.T) {
	pkt := []byte{0, 0, 0, 1}
	pkt = append(pkt, tlv(tlvMAC, []byte{0x4c, 0x5e, 0x0c, 0x11, 0x22, 0x33})...)
	pkt = append(pkt, tlv(tlvIdentity, []byte("Sede-Router"))...)
	pkt = append(pkt, tlv(tlvVersion, []byte("7.16.1 (stable)"))...)
	pkt = append(pkt, tlv(tlvPlatform, []byte("MikroTik"))...)
	pkt = append(pkt, tlv(tlvBoard, []byte("RB5009UG+S+"))...)
	pkt = append(pkt, tlv(tlvInterface, []byte("bridge"))...)
	pkt = append(pkt, tlv(tlvIPv4, []byte{192, 168, 88, 1})...)
	d, err := ParseMNDP(pkt)
	if err != nil {
		t.Fatal(err)
	}
	if d.MAC != "4C:5E:0C:11:22:33" || d.Identity != "Sede-Router" || d.Address != "192.168.88.1" ||
		d.Board != "RB5009UG+S+" || d.Interface != "bridge" || d.Version != "7.16.1 (stable)" {
		t.Fatalf("decodifica errata: %+v", d)
	}
	if _, err := ParseMNDP(pkt[:10]); err == nil {
		t.Fatal("un pacchetto troncato deve dare errore")
	}
}
