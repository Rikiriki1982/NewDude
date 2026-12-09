import { useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, kindLabel, statusLabel, type Device } from '../api'
import { useLive } from '../live'
import { useIsAdmin } from '../App'
import ImportDevices from './ImportDevices'

export default function Devices() {
  const [devices, setDevices] = useState<Device[] | null>(null)
  const [filter, setFilter] = useState('')
  const [adding, setAdding] = useState(false)
  const [importing, setImporting] = useState(false)
  const { status } = useLive()
  const isAdmin = useIsAdmin()

  const load = () => api.devices().then(setDevices).catch(() => setDevices([]))
  useEffect(() => { load() }, [])

  const q = filter.toLowerCase()
  const rows = (devices ?? [])
    .map(d => ({ ...d, status: status[d.id] ?? d.status }))
    .filter(d => !q || d.name.toLowerCase().includes(q) || d.address.includes(q))
    .sort((a, b) => (a.status === 'down' ? 0 : 1) - (b.status === 'down' ? 0 : 1) || a.name.localeCompare(b.name))

  return (
    <div className="page">
      <div className="page-head">
        <h1>Dispositivi</h1>
        <input placeholder="Cerca per nome o indirizzo" value={filter} onChange={e => setFilter(e.target.value)} />
        {isAdmin && <button onClick={() => { setAdding(a => !a); setImporting(false) }}>{adding ? 'Annulla' : 'Aggiungi dispositivo'}</button>}
        {isAdmin && <button onClick={() => { setImporting(i => !i); setAdding(false) }}>{importing ? 'Chiudi importazione' : 'Importa CSV'}</button>}
      </div>
      {adding && <DeviceForm onDone={() => { setAdding(false); load() }} />}
      {importing && <ImportDevices onDone={load} />}
      {devices === null ? <p className="muted">Caricamento…</p> : (
        <table>
          <thead><tr><th>Stato</th><th>Nome</th><th>Indirizzo</th><th>Tipo</th><th>Modello</th><th>Versione</th></tr></thead>
          <tbody>
            {rows.map(d => (
              <tr key={d.id}>
                <td><span className={`dot ${d.status}`} /> {statusLabel[d.status]}</td>
                <td><Link to={`/dispositivi/${d.id}`}>{d.name}</Link></td>
                <td className="mono">{d.address}{d.api_port && d.kind === 'mikrotik' ? `:${d.api_port}` : ''}</td>
                <td>{kindLabel[d.kind] ?? d.kind}</td>
                <td>{d.model ?? '–'}</td>
                <td>{d.os_version ?? '–'}</td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={6} className="muted">Nessun dispositivo.</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  )
}

export function DeviceForm({ device, onDone }: { device?: Device; onDone: () => void }) {
  const navigate = useNavigate()
  const [f, setF] = useState({
    name: device?.name ?? '', address: device?.address ?? '', kind: device?.kind ?? 'mikrotik',
    api_user: device?.api_user ?? '', api_pass: '', api_scheme: device?.api_scheme ?? 'https',
    api_port: device?.api_port ? String(device.api_port) : '', snmp_community: '',
  })
  const [error, setError] = useState('')
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    const body = {
      ...f, api_user: f.api_user || null, api_port: f.api_port ? Number(f.api_port) : null,
      api_pass: f.api_pass || null, snmp_community: f.snmp_community || null, default_probes: !device,
    }
    try {
      if (device) {
        await api.updateDevice(device.id, body)
        onDone()
      } else {
        const r = await api.createDevice(body)
        navigate(`/dispositivi/${r.id}`)
      }
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <form className="card form-grid" onSubmit={submit}>
      <label>Nome<input value={f.name} onChange={set('name')} required /></label>
      <label>Indirizzo IP o nome host<input value={f.address} onChange={set('address')} required /></label>
      <label>Tipo
        <select value={f.kind} onChange={set('kind')}>
          <option value="mikrotik">MikroTik</option>
          <option value="generic">Altro (SNMP)</option>
        </select>
      </label>
      {f.kind === 'mikrotik' && <>
        <label>Utente API<input value={f.api_user} onChange={set('api_user')} autoComplete="off" /></label>
        <label>Password API<input type="password" value={f.api_pass} onChange={set('api_pass')} autoComplete="new-password"
          placeholder={device?.has_api_pass ? 'invariata' : ''} /></label>
        <label>Protocollo
          <select value={f.api_scheme} onChange={set('api_scheme')}>
            <option value="https">HTTPS</option>
            <option value="http">HTTP (solo per test)</option>
          </select>
        </label>
        <label>Porta API<input inputMode="numeric" value={f.api_port} onChange={set('api_port')} placeholder="predefinita" /></label>
      </>}
      <label>Community SNMP<input type="password" value={f.snmp_community} onChange={set('snmp_community')} autoComplete="off"
        placeholder={device?.has_snmp ? 'invariata' : 'vuoto = niente SNMP'} /></label>
      {!device && <p className="muted small span">Verranno create le sonde ping, API RouterOS (se c'è l'utente) e SNMP (se c'è la community).</p>}
      {error && <p className="error span">{error}</p>}
      <div className="row span"><button type="submit">{device ? 'Salva' : 'Aggiungi'}</button></div>
    </form>
  )
}
