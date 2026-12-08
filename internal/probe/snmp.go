package probe

import (
	"context"
	"fmt"
	"strings"

	"github.com/gosnmp/gosnmp"

	"github.com/Rikiriki1982/newdude/internal/store"
)

// SNMP legge uptime e contatori delle interfacce (IF-MIB) via SNMP v2c.
type SNMP struct{}

const (
	oidSysUpTime   = "1.3.6.1.2.1.1.3.0"
	oidIfDescr     = "1.3.6.1.2.1.2.2.1.2"
	oidIfOperState = "1.3.6.1.2.1.2.2.1.8"
	oidIfHCIn      = "1.3.6.1.2.1.31.1.1.1.6"
	oidIfHCOut     = "1.3.6.1.2.1.31.1.1.1.10"
)

func (SNMP) Probe(ctx context.Context, p store.ProbeSpec) Result {
	community := p.SNMPCommunity
	if community == "" {
		community = "public"
	}
	port := uint16(161)
	if p.Port > 0 {
		port = uint16(p.Port)
	}
	g := &gosnmp.GoSNMP{
		Target: p.Address, Port: port, Community: community,
		Version: gosnmp.Version2c, Timeout: p.Timeout, Retries: 1, Context: ctx,
		MaxRepetitions: 20,
	}
	if err := g.Connect(); err != nil {
		return down("SNMP: %v", err)
	}
	defer g.Conn.Close()

	pkt, err := g.Get([]string{oidSysUpTime})
	if err != nil {
		return down("SNMP: %v", err)
	}
	var samples []Sample
	for _, v := range pkt.Variables {
		if v.Type == gosnmp.TimeTicks {
			ticks := gosnmp.ToBigInt(v.Value).Int64()
			samples = append(samples, Sample{"uptime_s", float64(ticks) / 100})
		}
	}

	names := map[string]string{} // indice -> nome
	_ = g.BulkWalk(oidIfDescr, func(pdu gosnmp.SnmpPDU) error {
		names[index(pdu.Name)] = fmt.Sprint(toString(pdu.Value))
		return nil
	})
	collect := func(oid, suffix string, conv func(gosnmp.SnmpPDU) float64) {
		_ = g.BulkWalk(oid, func(pdu gosnmp.SnmpPDU) error {
			if n, ok := names[index(pdu.Name)]; ok {
				samples = append(samples, Sample{"if." + n + "." + suffix, conv(pdu)})
			}
			return nil
		})
	}
	counter := func(pdu gosnmp.SnmpPDU) float64 { v, _ := gosnmp.ToBigInt(pdu.Value).Float64(); return v }
	collect(oidIfHCIn, "rx_bytes", counter)
	collect(oidIfHCOut, "tx_bytes", counter)
	collect(oidIfOperState, "running", func(pdu gosnmp.SnmpPDU) float64 {
		if gosnmp.ToBigInt(pdu.Value).Int64() == 1 {
			return 1
		}
		return 0
	})
	return Result{Status: StatusUp, Samples: samples}
}

func index(oid string) string {
	i := strings.LastIndex(oid, ".")
	return oid[i+1:]
}

func toString(v any) string {
	if b, ok := v.([]byte); ok {
		return string(b)
	}
	return fmt.Sprint(v)
}
