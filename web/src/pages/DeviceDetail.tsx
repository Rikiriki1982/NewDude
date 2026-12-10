import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ago, api, fmtDate, since, statusLabel, type Device, type NetEvent, type Probe, type Series, type UispInfo } from '../api'
import { useLive } from '../live'
import { useIsAdmin } from '../App'
import Chart from '../components/Chart'
import { DeviceForm } from './Devices'
import { accessLinks } from '../preview'

const ranges = [
  { label: '1 ora', s: 3600 }, { label: '24 ore', s: 86400 }, { label: '7 giorni', s: 7 * 86400 }, { label: '30 giorni', s: 30 * 86400 },
]
const probeLabel: Record<string, string> = { ping: 'Ping', tcp: 'Porta TCP', routeros: 'API RouterOS', snmp: 'SNMP', uisp: 'UISP' }

export default function DeviceDetail() {
  const id = Number(useParams().id)
  const navigate = useNavigate()
  const isAdmin = useIsAdmin()
  const live = useLive()
  const [data, setData] = useState<{ device: Device; probes: Probe[] } | null>(null)
  const [events, setEvents] = useState<NetEvent[]>([])
  const [editing, setEditing] = useState(false)
  const [error, setError] = useState('')

  const load = useCallback(() => {
    api.device(id).then(setData).catch(e => setError(e.message))
    api.events(id).then(setEvents).catch(() => {})
  }, [id])
  useEffect(() => { load() }, [load])

  // Ricarica quando arriva un evento di questo dispositivo.
  const lastLive = live.events.find(e => e.device_id === id)?.id
  useEffect(() => { if (lastLive) load() }, [lastLive, load])

  if (error) return <p className="error">{error}</p>
  if (!data) return <p className="muted">Caricamento…</p>
  const { device, probes } = data
  const st = device.archived_at ? 'unknown' : live.status[device.id] ?? device.status
  const access = accessLinks(device.kind, device.address).filter((i): i is { label: string; href: string; hint?: string } => typeof i === 'object' && 'href' in i && !!i.href)

  const archive = async (action: 'archive' | 'restore') => {
    const msg = action === 'archive'
      ? `Archiviare ${device.name}? Non verrà più controllato e sparirà da mappe e allarmi. Lo ritrovi in Dispositivi › Archivio.`
      : `Ripristinare ${device.name}? Tornerà a essere controllato e a comparire nelle sue mappe.`
    if (!window.confirm(msg)) return
    await api.bulkDevices([device.id], action)
    load()
  }

  const remove = async () => {
    if (!window.confirm(`Eliminare ${device.name} e tutto il suo storico?`)) return
    await api.deleteDevice(device.id)
    navigate('/dispositivi')
  }

  return (
    <div className="page">
      <div className="page-head">
        <h1><span className={`dot big ${st}`} /> {device.name}</h1>
        <span className="muted mono">{device.address}</span>
        {device.down_since && (st === 'down' || st === 'unreachable') &&
          <span className="down-since" title={`dal ${fmtDate(device.down_since)}`}>{statusLabel[st]} da {since(device.down_since)}</span>}
        {access.map(a => a.href.startsWith('winbox:')
          ? <a key={a.href} className="small" href={a.href} title={a.hint}>{a.label}</a>
          : <a key={a.href} className="small" href={a.href} target="_blank" rel="noreferrer">{a.label} ↗</a>)}
        {device.muted_until && <span className="badge muted-badge">Notifiche silenziate fino alle {new Date(device.muted_until).toLocaleString('it-IT', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}</span>}
        {isAdmin && <>
          <select value="" aria-label="Silenzia notifiche" onChange={e => { if (e.target.value !== '') api.muteDevice(device.id, Number(e.target.value)).then(load) }}>
            <option value="">{device.muted_until ? 'Notifiche silenziate…' : 'Silenzia notifiche…'}</option>
            {device.muted_until && <option value="0">Riattiva ora</option>}
            <option value="60">per 1 ora</option>
            <option value="240">per 4 ore</option>
            <option value="1440">per 24 ore</option>
            <option value="10080">per 7 giorni</option>
          </select>
          {device.kind !== 'uisp' && <button className="secondary" onClick={() => setEditing(e => !e)}>{editing ? 'Annulla' : 'Modifica'}</button>}
          {device.archived_at
            ? <button className="secondary" onClick={() => archive('restore')}>Ripristina dall'archivio</button>
            : <button className="secondary" onClick={() => archive('archive')}>Archivia</button>}
          <button className="danger" onClick={remove}>Elimina</button>
        </>}
      </div>
      {device.archived_at && <p className="card small">Questo dispositivo è nell'archivio dal {fmtDate(device.archived_at)}: non viene controllato e non compare nelle mappe.</p>}
      {device.kind === 'uisp' && <p className="muted small">Importato da UISP: nome, indirizzo e modello si aggiornano da soli a ogni sincronizzazione.</p>}
      {device.uisp && <UispBox info={device.uisp} />}
      {editing && <DeviceForm device={device} onDone={() => { setEditing(false); load() }} />}

      <section>
        <h2>Sonde</h2>
        <table>
          <thead><tr><th>Stato</th><th>Tipo</th><th>Intervallo</th><th>Ultimo controllo</th><th>Dettaglio</th>{isAdmin && <th />}</tr></thead>
          <tbody>
            {probes.map(p => (
              <tr key={p.id}>
                <td><span className={`dot ${p.status}`} /> {statusLabel[p.status]}</td>
                <td>{probeLabel[p.kind] ?? p.kind}{p.port ? ` ${p.port}` : ''}</td>
                <td>{p.interval_s} s</td>
                <td>{ago(p.checked_at)}</td>
                <td className="small">{p.message ?? ''}</td>
                {isAdmin && <td><button className="link" onClick={() => api.deleteProbe(p.id).then(load)}>Rimuovi</button></td>}
              </tr>
            ))}
            {probes.length === 0 && <tr><td colSpan={6} className="muted">Nessuna sonda.</td></tr>}
          </tbody>
        </table>
        {isAdmin && <AddProbe deviceId={device.id} onAdded={load} />}
      </section>

      <Charts probes={probes} />

      <section>
        <h2>Eventi recenti</h2>
        <EventList events={events} />
      </section>
    </div>
  )
}

function AddProbe({ deviceId, onAdded }: { deviceId: number; onAdded: () => void }) {
  const [kind, setKind] = useState('tcp')
  const [port, setPort] = useState('')
  const [interval, setInterval] = useState('60')
  const [error, setError] = useState('')
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      await api.createProbe(deviceId, { kind, port: port ? Number(port) : null, interval_s: Number(interval) })
      setPort('')
      setError('')
      onAdded()
    } catch (err) {
      setError((err as Error).message)
    }
  }
  return (
    <form className="row inline-form" onSubmit={submit}>
      <select value={kind} onChange={e => setKind(e.target.value)} aria-label="Tipo di sonda">
        {Object.entries(probeLabel).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
      </select>
      {kind === 'tcp' && <input placeholder="Porta" inputMode="numeric" value={port} onChange={e => setPort(e.target.value)} required size={6} />}
      <select value={interval} onChange={e => setInterval(e.target.value)} aria-label="Intervallo">
        {[15, 30, 60, 120, 300].map(s => <option key={s} value={s}>ogni {s} s</option>)}
      </select>
      <button type="submit" className="secondary">Aggiungi sonda</button>
      {error && <span className="error small">{error}</span>}
    </form>
  )
}

const metricLabel = (n: string) => {
  const m: Record<string, string> = {
    'cpu.load_pct': 'CPU', 'mem.used_pct': 'Memoria usata', 'uptime_s': 'Uptime',
    'ping.rtt_ms': 'Latenza ping', 'wireless.signal_dbm': 'Segnale radio (dBm)', 'temperature_c': 'Temperatura (°C)', 'ping.loss_pct': 'Perdita pacchetti', 'tcp.connect_ms': 'Tempo di connessione',
  }
  if (m[n]) return m[n]
  const r = n.match(/^if\.(.+)\.(rx_bytes|tx_bytes|running)$/)
  if (r) return `${r[1]} ${r[2] === 'rx_bytes' ? 'ricevuto' : r[2] === 'tx_bytes' ? 'trasmesso' : 'collegata'}`
  return n
}

function Charts({ probes }: { probes: Probe[] }) {
  const [options, setOptions] = useState<{ probe: number; name: string }[]>([])
  const [pick, setPick] = useState('')
  const [range, setRange] = useState(3600)
  const [series, setSeries] = useState<Series | null>(null)

  useEffect(() => {
    Promise.all(probes.map(p => api.metricNames(p.id).then(ns => ns.map(name => ({ probe: p.id, name })))))
      .then(r => {
        const all = r.flat().filter(o => !o.name.endsWith('.running'))
        setOptions(all)
        const first = all.find(o => o.name === 'cpu.load_pct') ?? all.find(o => o.name === 'ping.rtt_ms') ?? all[0]
        setPick(cur => cur || (first ? `${first.probe}|${first.name}` : ''))
      }).catch(() => {})
  }, [probes])

  useEffect(() => {
    if (!pick) return
    const [p, name] = pick.split('|')
    const load = () => api.metrics(Number(p), name, range).then(setSeries).catch(() => {})
    load()
    const t = window.setInterval(load, 30000)
    return () => window.clearInterval(t)
  }, [pick, range])

  return (
    <section>
      <div className="page-head">
        <h2>Grafici</h2>
        {options.length > 0 && <select value={pick} onChange={e => setPick(e.target.value)} aria-label="Metrica">
          {options.map(o => <option key={`${o.probe}|${o.name}`} value={`${o.probe}|${o.name}`}>{metricLabel(o.name)}</option>)}
        </select>}
        <div className="seg">
          {ranges.map(r => <button key={r.s} className={r.s === range ? 'on' : ''} onClick={() => setRange(r.s)}>{r.label}</button>)}
        </div>
      </div>
      {options.length === 0 ? <p className="muted">Ancora nessuna metrica: i dati arrivano dopo il primo controllo.</p>
        : series && <Chart series={series} label={metricLabel(series.name)} />}
    </section>
  )
}

export function EventList({ events, showDevice }: { events: NetEvent[]; showDevice?: boolean }) {
  const navigate = useNavigate()
  if (events.length === 0) return <p className="muted">Nessun evento.</p>
  return (
    <table>
      <thead><tr><th>Quando</th>{showDevice && <th>Dispositivo</th>}<th>Sonda</th><th>Cambio</th><th>Dettaglio</th></tr></thead>
      <tbody>
        {events.map(e => (
          <tr key={e.id} className={showDevice ? 'clickable' : ''} onClick={() => showDevice && navigate(`/dispositivi/${e.device_id}`)}>
            <td>{new Date(e.at).toLocaleString('it-IT')}</td>
            {showDevice && <td>{e.device_name}</td>}
            <td>{probeLabel[e.probe_kind] ?? e.probe_kind}</td>
            <td><span className={`dot ${e.new_status}`} /> {statusLabel[e.old_status]} → {statusLabel[e.new_status]}</td>
            <td className="small">{e.message ?? ''}</td>
          </tr>
        ))}
      </tbody>
    </table>
  )
}

const uptime = (s: number) => {
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  return d > 0 ? `${d} g ${h} h` : h > 0 ? `${h} h ${m} min` : `${m} min`
}

// Quello che UISP sa del dispositivo, letto all'ultima sincronizzazione.
function UispBox({ info }: { info: UispInfo }) {
  const rows: [string, string | undefined][] = [
    ['Stato in UISP', info.label],
    ['Tipo', [info.type, info.role].filter(Boolean).join(' · ') || undefined],
    ['Sito', info.site],
    ['Agganciato a', info.ap],
    ['SSID', info.ssid],
    ['Modalità wireless', info.mode],
    ['Segnale', info.signal_dbm != null ? `${info.signal_dbm} dBm` : undefined],
    ['Uptime', info.uptime_s != null ? uptime(info.uptime_s) : undefined],
  ]
  return (
    <section className="card small">
      <h2>UISP</h2>
      <dl className="kv">
        {rows.filter(([, v]) => v).map(([k, v]) => <div key={k}><dt className="muted">{k}</dt><dd>{v}</dd></div>)}
      </dl>
      {info.pending && <p className="muted">In attesa di adozione: UISP non controlla questo dispositivo, quindi lo stato in NewDude lo dà il ping. Quando lo adotti in UISP la sonda UISP si riattiva da sola.</p>}
      <p className="muted">Aggiornato {ago(info.synced_at)}. NewDude legge soltanto da UISP, non modifica nulla.</p>
    </section>
  )
}
