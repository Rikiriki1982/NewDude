import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, formatBps, since, statusLabel, type Dependency, type DevicePreview, type Health, type MapRef, type Metrics, type Status } from './api'

// Anteprima di un dispositivo e menu del tasto destro, usati da mappe e percorso.

export function fmtUptime(s?: number) {
  if (s == null) return null
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  return d > 0 ? `${d}g ${h}h` : h > 0 ? `${h}h ${m}m` : `${m}m`
}

// Numero da mostrare sul nodo: client wireless, altrimenti sessioni PPP.
export function clientCount(m?: Metrics): { n: number; what: string } | null {
  if (!m) return null
  if (m['wireless.clients'] != null) return { n: m['wireless.clients'], what: 'client wireless' }
  if (m['ppp.active'] != null) return { n: m['ppp.active'], what: 'sessioni PPP' }
  return null
}

function Bar({ label, v }: { label: string; v?: number }) {
  if (v == null) return null
  const cls = v >= 90 ? 'down' : v >= 70 ? 'warn' : 'up'
  return (
    <div className="pv-bar">
      <span>{label}</span>
      <div className="pv-track"><div className={`pv-fill ${cls}`} style={{ width: `${Math.min(100, v)}%` }} /></div>
      <b>{Math.round(v)}%</b>
    </div>
  )
}

export interface PreviewData {
  name: string; address?: string; status: Status; info?: string; metrics?: Metrics; maps?: MapRef[]
  down_since?: string | null; dependency?: Dependency; series?: DevicePreview['series']; health?: Health
}

// Mini-grafico delle ultime 2 ore.
function Spark({ label, pts, unit, max }: { label: string; pts?: [number, number][]; unit: string; max?: number }) {
  if (!pts || pts.length < 2) return null
  const t0 = pts[0][0], t1 = pts[pts.length - 1][0]
  const hi = max ?? Math.max(1, ...pts.map(p => p[1]))
  const d = pts.map((p, i) => `${i ? 'L' : 'M'}${((p[0] - t0) / (t1 - t0 || 1)) * 100},${20 - (p[1] / hi) * 18}`).join(' ')
  const last = pts[pts.length - 1][1]
  return (
    <div className="pv-spark">
      <span>{label}</span>
      <svg viewBox="0 0 100 22" preserveAspectRatio="none"><path d={d} fill="none" stroke="var(--accent)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" /></svg>
      <b>{Math.round(last)}{unit}</b>
    </div>
  )
}

// Riepilogo di una sede: dispositivi su/giù, AP, client, carico peggiore.
export function HealthLine({ h }: { h?: Health }) {
  if (!h) return null
  return (
    <div className="health">
      <span><b>{h.up}</b>/{h.total} su</span>
      {h.down > 0 && <span className="bad"><b>{h.down}</b> giù</span>}
      {h.unreachable > 0 && <span><b>{h.unreachable}</b> irraggiungibili</span>}
      {h.aps > 0 && <span><b>{h.aps}</b> AP · <b>{h.clients}</b> client</span>}
      {h.max_cpu != null && <span title={h.max_cpu_name}>CPU max <b className={h.max_cpu >= 80 ? 'bad' : ''}>{Math.round(h.max_cpu)}%</b></span>}
    </div>
  )
}

// Qualità di un ponte radio, per le etichette dei collegamenti.
// Tipi di collegamento disegnati tratteggiati (radio).
export const wirelessKinds = new Set(['point to point', 'wireless'])

// Stato di un collegamento dalle sue estremità: giù se una è giù.
export function linkStatus(ends: (Status | undefined)[]): Status {
  return ends.includes('down') ? 'down' : ends.includes('unreachable') ? 'unreachable'
    : ends.length > 0 && ends.every(s => s === 'up') ? 'up' : 'unknown'
}

export function linkQuality(m?: Metrics): string | null {
  if (!m) return null
  const parts: string[] = []
  if (m['wireless.signal_dbm'] != null) parts.push(`${Math.round(m['wireless.signal_dbm'])} dBm`)
  if (m['wireless.ccq_pct'] != null) parts.push(`CCQ ${Math.round(m['wireless.ccq_pct'])}%`)
  if (m['wireless.capacity_down_bps'] != null) parts.push(`cap. ${formatBps(m['wireless.capacity_down_bps'])}/${formatBps(m['wireless.capacity_up_bps'] ?? null)}`)
  else if (m['wireless.tx_rate_bps'] != null) parts.push(`rate ${formatBps(m['wireless.tx_rate_bps'])}`)
  return parts.length ? parts.join(' · ') : null
}

export function PreviewCard({ d, x, y, extra }: { d: PreviewData; x: number; y: number; extra?: React.ReactNode }) {
  const m = d.metrics ?? {}
  const has = Object.keys(m).length > 0
  // Resta dentro la finestra.
  const left = Math.min(x + 16, window.innerWidth - 300)
  const top = Math.min(y + 16, window.innerHeight - 260)
  return (
    <div className="preview card" style={{ left, top }}>
      <div className="row" style={{ gap: 8 }}>
        <span className={`dot ${d.status}`} />
        <b>{d.name}</b>
        <span className="muted small">{statusLabel[d.status]}{d.down_since && (d.status === 'down' || d.status === 'unreachable') ? ` da ${since(d.down_since)}` : ''}</span>
      </div>
      {d.address && <div className="mono muted small">{d.address}{d.info ? ` · ${d.info}` : ''}</div>}
      {has ? <>
        <Bar label="CPU" v={m['cpu.load_pct']} />
        <Bar label="RAM" v={m['mem.used_pct']} />
        <Spark label="CPU 2h" pts={d.series?.['cpu.load_pct']} unit="%" max={100} />
        <Spark label="RAM 2h" pts={d.series?.['mem.used_pct']} unit="%" max={100} />
        <Spark label="client 2h" pts={d.series?.['wireless.clients']} unit="" />
        {linkQuality(m) && <div className="small">Ponte: <b>{linkQuality(m)}</b></div>}
        <div className="pv-facts">
          {m['wireless.clients'] != null && <span><b>{m['wireless.clients']}</b> client wireless</span>}
          {m['ppp.active'] != null && <span><b>{m['ppp.active']}</b> PPP attivi</span>}
          {m['dhcp.leases'] != null && <span><b>{m['dhcp.leases']}</b> lease DHCP</span>}
          {m['uptime_s'] != null && <span>acceso da <b>{fmtUptime(m['uptime_s'])}</b></span>}
          {m['wireless.signal_dbm'] != null && <span>segnale <b>{m['wireless.signal_dbm']} dBm</b></span>}
          {m['temperature_c'] != null && <span><b>{Math.round(m['temperature_c'])} °C</b></span>}
        </div>
      </> : d.address && <p className="muted small">CPU, RAM e client non disponibili: serve la sonda API RouterOS o UISP, con il dispositivo raggiungibile.</p>}
      {d.dependency && (d.dependency.parent_name || d.dependency.below > 0) && (
        <div className="pv-dep">
          {d.dependency.parent_name && <span>Dipende da <b>{d.dependency.parent_name}</b>{d.dependency.parent_manual ? ' (scelto a mano)' : ''}</span>}
          {d.dependency.below > 0 && <span><b>{d.dependency.below}</b> dispositivi a valle{d.dependency.below_down > 0 ? `, ${d.dependency.below_down} non rispondono` : ''}</span>}
          {d.dependency.path && d.dependency.path.length > 2 && <span>{d.dependency.path.join(' → ')}</span>}
        </div>
      )}
      <HealthLine h={d.health} />
      {d.maps && d.maps.length > 1 && <div className="muted small">Compare in {d.maps.length} mappe: {d.maps.map(x => x.name).join(', ')}</div>}
      {extra}
    </div>
  )
}

// Anteprima caricata dal server (per il percorso, dove i nodi non hanno le metriche).
export function RemotePreview({ deviceId, x, y, initial, extra }: { deviceId: number; x: number; y: number; initial?: PreviewData; extra?: React.ReactNode }) {
  const [d, setD] = useState<DevicePreview | null>(null)
  useEffect(() => {
    let alive = true
    api.devicePreview(deviceId).then(p => alive && setD(p)).catch(() => {})
    return () => { alive = false }
  }, [deviceId])
  if (!d) return initial ? <PreviewCard d={initial} x={x} y={y} extra={extra} /> : null
  return <PreviewCard d={d} x={x} y={y} extra={extra} />
}

export type MenuItem = { label: string; to?: string; href?: string; onClick?: () => void; danger?: boolean; hint?: string } | 'sep' | { title: string }

export function ContextMenu({ x, y, items, onClose }: { x: number; y: number; items: MenuItem[]; onClose: () => void }) {
  useEffect(() => {
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent && e.key !== 'Escape') return
      onClose()
    }
    window.addEventListener('keydown', close)
    window.addEventListener('click', close)
    window.addEventListener('wheel', close)
    return () => {
      window.removeEventListener('keydown', close)
      window.removeEventListener('click', close)
      window.removeEventListener('wheel', close)
    }
  }, [onClose])
  const left = Math.min(x, window.innerWidth - 240)
  const top = Math.min(y, window.innerHeight - items.length * 32 - 16)
  return (
    <div className="ctx-menu" style={{ left, top }} role="menu" onContextMenu={e => e.preventDefault()}>
      {items.map((it, i) => {
        if (it === 'sep') return <hr key={i} />
        if ('title' in it) return <div key={i} className="ctx-title">{it.title}</div>
        if (it.to) return <Link key={i} role="menuitem" to={it.to} onClick={onClose}>{it.label}</Link>
        // winbox:// apre il programma Winbox sul PC (vedi docs/WINBOX.md): niente nuova scheda.
        if (it.href?.startsWith('winbox:')) return <a key={i} role="menuitem" href={it.href} title={it.hint} onClick={onClose}>{it.label}</a>
        if (it.href) return <a key={i} role="menuitem" href={it.href} target="_blank" rel="noreferrer" title={it.hint} onClick={onClose}>{it.label} ↗</a>
        return <button key={i} role="menuitem" className={it.danger ? 'danger-item' : ''} onClick={() => { it.onClick?.(); onClose() }}>{it.label}</button>
      })}
    </div>
  )
}

// Modi per entrare in un dispositivo, in base al tipo: Winbox e WebFig per i
// MikroTik, interfaccia web HTTPS/HTTP per gli altri. Prima la scelta più comune.
export function accessLinks(kind: string | undefined, address: string): MenuItem[] {
  const host = address.includes(':') && !address.startsWith('[') ? `[${address}]` : address // IPv6
  if (kind === 'mikrotik') return [
    { label: 'Entra con Winbox', href: `winbox://${address}`, hint: 'Apre Winbox su questo PC (serve attivarlo una volta, vedi la guida)' },
    { label: 'WebFig in HTTPS', href: `https://${host}` },
    { label: 'WebFig in HTTP', href: `http://${host}` },
  ]
  return [
    { label: 'Interfaccia web HTTPS', href: `https://${host}` },
    { label: 'Interfaccia web HTTP', href: `http://${host}` },
  ]
}

// Voci per un dispositivo: scheda, accesso (Winbox/HTTPS/HTTP), IP, percorso, altre mappe.
export function deviceMenu(o: {
  deviceId: number; name: string; address?: string; kind?: string; maps?: MapRef[]; currentMap?: number
  clients?: number; isAdmin?: boolean; onSetRoot?: () => void; onChanged?: () => void
}): MenuItem[] {
  const items: MenuItem[] = [{ title: o.name }]
  if (o.address) {
    items.push(...accessLinks(o.kind, o.address))
    items.push({ label: `Copia l'IP (${o.address})`, onClick: () => { navigator.clipboard?.writeText(o.address!) } })
    items.push('sep')
  }
  items.push({ label: 'Apri la scheda del dispositivo', to: `/dispositivi/${o.deviceId}` })
  if (o.clients != null && o.clients > 1) items.push({ label: `Client collegati (${o.clients})`, to: `/percorso?da=d${o.deviceId}&liv=1` })
  items.push({ label: 'Percorso da qui', to: `/percorso?da=d${o.deviceId}` })
  if (o.isAdmin) items.push({
    label: 'Imposta come gateway principale', onClick: () => {
      if (!window.confirm(`Usare ${o.name} come gateway principale? Le dipendenze di tutti i dispositivi verranno ricalcolate a partire da qui.`)) return
      api.setRoot(o.deviceId).then(r => { window.alert(`Gateway principale: ${r.name}. ${r.with_parent} dispositivi hanno ora un padre.`); o.onSetRoot?.() })
        .catch(e => window.alert(e.message))
    },
  })
  if (o.isAdmin) items.push({
    label: 'Archivia (non più usato)', onClick: () => {
      if (!window.confirm(`Archiviare ${o.name}? Non verrà più controllato e sparirà dalle mappe. Lo ritrovi in Dispositivi › Archivio, da dove puoi ripristinarlo o eliminarlo.`)) return
      api.bulkDevices([o.deviceId], 'archive').then(() => o.onChanged?.()).catch(e => window.alert(e.message))
    },
  })
  const others = (o.maps ?? []).filter(m => m.id !== o.currentMap)
  if (others.length > 0) {
    items.push('sep', { title: 'Si trova anche in' })
    others.slice(0, 8).forEach(m => items.push({ label: m.name, to: `/mappa/${m.id}` }))
  }
  return items
}
