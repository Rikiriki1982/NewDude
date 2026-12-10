import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, fmtDate, kindLabel, since, statusLabel, type Device } from '../api'
import { HwIcon, hwOf } from '../hardware'
import { accessLinks, ContextMenu, deviceMenu, type MenuItem } from '../preview'
import { useLive } from '../live'
import { useIsAdmin } from '../App'
import ImportDevices from './ImportDevices'

// Soglie per il filtro "giù da più di".
const downFor = [
  { label: '10 minuti', s: 600 }, { label: '1 ora', s: 3600 }, { label: '1 giorno', s: 86400 },
  { label: '7 giorni', s: 7 * 86400 }, { label: '30 giorni', s: 30 * 86400 },
]

export default function Devices() {
  const [tab, setTab] = useState<'active' | 'archive'>('active')
  const [devices, setDevices] = useState<Device[] | null>(null)
  const [archived, setArchived] = useState<Device[] | null>(null)
  const [filter, setFilter] = useState('')
  const [fStatus, setFStatus] = useState('')
  const [fKind, setFKind] = useState('')
  const [fMap, setFMap] = useState('')
  const [fDown, setFDown] = useState('')
  const [fUisp, setFUisp] = useState('')
  const [sel, setSel] = useState<Set<number>>(new Set())
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null)
  const closeMenu = useCallback(() => setMenu(null), [])
  const [adding, setAdding] = useState(false)
  const [importing, setImporting] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const { status } = useLive()
  const isAdmin = useIsAdmin()

  const load = useCallback(() => {
    api.devices().then(setDevices).catch(() => setDevices([]))
    api.archivedDevices().then(setArchived).catch(() => setArchived([]))
  }, [])
  useEffect(() => {
    load()
    const t = window.setInterval(load, 60000) // aggiorna "giù da"
    return () => window.clearInterval(t)
  }, [load])
  useEffect(() => { setSel(new Set()) }, [tab])

  const list = tab === 'active' ? devices : archived
  const allMaps = [...new Map((devices ?? []).flatMap(d => d.maps ?? []).map(m => [m.id, m])).values()]
    .sort((a, b) => a.name.localeCompare(b.name, 'it'))
  const q = filter.trim().toLowerCase()
  const now = Date.now()
  const rows = (list ?? [])
    .map(d => ({ ...d, status: tab === 'active' ? (status[d.id] ?? d.status) : d.status }))
    .filter(d => !q || d.name.toLowerCase().includes(q) || d.address.toLowerCase().includes(q)
      || (d.model ?? '').toLowerCase().includes(q) || (d.mac ?? '').toLowerCase().includes(q))
    .filter(d => !fStatus || (fStatus === 'down' ? d.status === 'down' || d.status === 'unreachable' : d.status === fStatus))
    .filter(d => !fKind || d.kind === fKind)
    .filter(d => !fMap || (fMap === 'none' ? !(d.maps?.length) : d.maps?.some(m => String(m.id) === fMap)))
    .filter(d => !fUisp || (fUisp === 'pending' ? d.uisp?.pending : fUisp === 'offline' ? d.uisp?.status === 'disconnected' && !d.uisp.pending : fUisp === 'any' ? !!d.uisp : !d.uisp))
    .filter(d => !fDown || (d.down_since != null && now - new Date(d.down_since).getTime() >= Number(fDown) * 1000))
    .sort((a, b) => {
      if (tab === 'active') {
        const da = a.status === 'down' || a.status === 'unreachable' ? 0 : 1, db = b.status === 'down' || b.status === 'unreachable' ? 0 : 1
        if (da !== db) return da - db
        // Prima quelli giù da più tempo.
        if (da === 0 && a.down_since && b.down_since) return a.down_since.localeCompare(b.down_since)
      }
      return a.name.localeCompare(b.name, 'it')
    })
  const filtered = !!(q || fStatus || fKind || fMap || fDown || fUisp)
  const allSel = rows.length > 0 && rows.every(d => sel.has(d.id))
  const toggle = (id: number) => setSel(s => { const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n })

  const bulk = async (action: 'archive' | 'restore' | 'delete', ids: number[]) => {
    if (ids.length === 0) return
    const names = (list ?? []).filter(d => ids.includes(d.id))
    const what = ids.length === 1 ? names[0]?.name ?? 'il dispositivo' : `${ids.length} dispositivi`
    const msg = {
      archive: `Archiviare ${what}? Non verranno più controllati e spariranno da mappe e allarmi. Restano nell'Archivio con il loro storico, da dove puoi ripristinarli.`,
      restore: `Ripristinare ${what}? Torneranno a essere controllati e a comparire nelle mappe in cui erano.`,
      delete: `Eliminare definitivamente ${what} e tutto il loro storico? Non si può annullare.` +
        (names.some(d => d.kind === 'uisp') ? '\nI dispositivi UISP eliminati non verranno ricreati dalla sincronizzazione.' : ''),
    }[action]
    if (!window.confirm(msg + '\n\nSulla rete vera non cambia nulla: è solo NewDude.')) return
    setBusy(true)
    try {
      await api.bulkDevices(ids, action)
      setSel(new Set())
      load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const openMenu = (e: React.MouseEvent, d: Device) => {
    e.preventDefault()
    let items: MenuItem[]
    if (tab === 'active') {
      items = deviceMenu({ deviceId: d.id, name: d.name, address: d.address, kind: d.kind, maps: d.maps ?? [], isAdmin, onChanged: load })
    } else {
      items = [{ title: d.name }, ...accessLinks(d.kind, d.address), 'sep', { label: 'Apri la scheda del dispositivo', to: `/dispositivi/${d.id}` }]
      if (isAdmin) items.push('sep', { label: 'Ripristina', onClick: () => bulk('restore', [d.id]) },
        { label: 'Elimina definitivamente', danger: true, onClick: () => bulk('delete', [d.id]) })
    }
    setMenu({ x: e.clientX, y: e.clientY, items })
  }

  return (
    <div className="page">
      <div className="page-head">
        <h1>Dispositivi</h1>
        {isAdmin && tab === 'active' && <button onClick={() => { setAdding(a => !a); setImporting(false) }}>{adding ? 'Annulla' : 'Aggiungi dispositivo'}</button>}
        {isAdmin && tab === 'active' && <button onClick={() => { setImporting(i => !i); setAdding(false) }}>{importing ? 'Chiudi importazione' : 'Importa CSV'}</button>}
      </div>
      <div className="tabs" role="tablist">
        <button role="tab" aria-selected={tab === 'active'} className={tab === 'active' ? 'active' : ''} onClick={() => setTab('active')}>
          In uso{devices ? ` (${devices.length})` : ''}</button>
        <button role="tab" aria-selected={tab === 'archive'} className={tab === 'archive' ? 'active' : ''} onClick={() => setTab('archive')}>
          Archivio{archived ? ` (${archived.length})` : ''}</button>
      </div>
      {tab === 'archive' && <p className="muted small">Dispositivi non più usati: non vengono controllati e non compaiono nelle mappe. Puoi ripristinarli o eliminarli per sempre.</p>}
      {adding && <DeviceForm onDone={() => { setAdding(false); load() }} />}
      {importing && <ImportDevices onDone={load} />}
      <div className="filters">
        <input type="search" placeholder="Cerca per nome, IP, modello o MAC" value={filter} onChange={e => setFilter(e.target.value)} aria-label="Cerca dispositivo" />
        {tab === 'active' && <select value={fStatus} onChange={e => setFStatus(e.target.value)} aria-label="Stato">
          <option value="">Qualsiasi stato</option>
          <option value="down">Giù o irraggiungibili</option>
          <option value="up">Attivi</option>
          <option value="unknown">Sconosciuti</option>
        </select>}
        <select value={fKind} onChange={e => setFKind(e.target.value)} aria-label="Tipo">
          <option value="">Tutti i tipi</option>
          {Object.entries(kindLabel).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
        </select>
        {tab === 'active' && <select value={fMap} onChange={e => setFMap(e.target.value)} aria-label="Mappa">
          <option value="">Tutte le mappe</option>
          <option value="none">In nessuna mappa</option>
          {allMaps.map(m => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>}
        {tab === 'active' && <select value={fDown} onChange={e => setFDown(e.target.value)} aria-label="Giù da più di">
          <option value="">Giù da: qualsiasi</option>
          {downFor.map(o => <option key={o.s} value={o.s}>giù da più di {o.label}</option>)}
        </select>}
        {list?.some(d => d.uisp) && <select value={fUisp} onChange={e => setFUisp(e.target.value)} aria-label="UISP">
          <option value="">UISP: tutti</option>
          <option value="any">Collegati a UISP</option>
          <option value="pending">In attesa di adozione in UISP</option>
          <option value="offline">Disconnessi per UISP</option>
          <option value="none">Non in UISP</option>
        </select>}
        {filtered && <button className="link" onClick={() => { setFilter(''); setFStatus(''); setFKind(''); setFMap(''); setFDown(''); setFUisp('') }}>Azzera filtri</button>}
        <span className="muted small">{list ? `${rows.length} di ${list.length}` : ''}</span>
      </div>
      {isAdmin && sel.size > 0 && (
        <div className="bulkbar">
          <span>{sel.size} selezionati</span>
          {tab === 'active'
            ? <button className="secondary" disabled={busy} onClick={() => bulk('archive', [...sel])}>Archivia</button>
            : <button className="secondary" disabled={busy} onClick={() => bulk('restore', [...sel])}>Ripristina</button>}
          <button className="danger" disabled={busy} onClick={() => bulk('delete', [...sel])}>Elimina definitivamente</button>
          <button className="link" onClick={() => setSel(new Set())}>Deseleziona</button>
        </div>
      )}
      {error && <p className="error" onClick={() => setError('')}>{error}</p>}
      {list === null ? <p className="muted">Caricamento…</p> : (
        <table>
          <thead><tr>
            {isAdmin && <th className="check"><input type="checkbox" aria-label="Seleziona tutti" checked={allSel}
              onChange={() => setSel(allSel ? new Set() : new Set(rows.map(d => d.id)))} /></th>}
            <th>Stato</th><th>Nome</th><th>Indirizzo</th><th>Tipo</th><th>Modello</th>
            {tab === 'active' ? <><th>Giù da</th><th>Mappe</th></> : <th>Archiviato il</th>}
          </tr></thead>
          <tbody>
            {rows.map(d => (
              <tr key={d.id} className="ctx-row" onContextMenu={e => openMenu(e, d)} title="Tasto destro per entrare nel dispositivo">
                {isAdmin && <td className="check"><input type="checkbox" aria-label={`Seleziona ${d.name}`} checked={sel.has(d.id)} onChange={() => toggle(d.id)} /></td>}
                <td>{tab === 'active' ? <><span className={`dot ${d.status}`} /> {statusLabel[d.status]}</> : <span className="muted">Archiviato</span>}</td>
                <td><Link to={`/dispositivi/${d.id}`}>{d.name}</Link>
                  {d.uisp && (d.uisp.pending || d.uisp.status === 'disconnected') &&
                    <span className="muted small" title={d.uisp.site ? `UISP, ${d.uisp.site}` : 'UISP'}> · UISP: {d.uisp.label}</span>}</td>
                <td className="mono">{d.address}{d.api_port && d.kind === 'mikrotik' ? `:${d.api_port}` : ''}</td>
                <td>{kindLabel[d.kind] ?? d.kind}</td>
                <td className="hw-cell"><HwIcon hw={hwOf({ ...d, role: d.uisp?.role })} />{d.model ?? '–'}</td>
                {tab === 'active' ? <>
                  <td>{d.down_since && (d.status === 'down' || d.status === 'unreachable')
                    ? <span className="down-since" title={`dal ${fmtDate(d.down_since)}`}>{since(d.down_since)}</span> : <span className="muted">–</span>}</td>
                  <td className="small">{d.maps?.length ? <>{d.maps.slice(0, 2).map((m, i) => <span key={m.id}>{i > 0 && ', '}<Link to={`/mappa/${m.id}`}>{m.name}</Link></span>)}
                    {d.maps.length > 2 && <span className="muted"> +{d.maps.length - 2}</span>}</> : <span className="muted">nessuna</span>}</td>
                </> : <td>{fmtDate(d.archived_at)}</td>}
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={9} className="muted">{tab === 'archive' && !filtered ? 'L\'archivio è vuoto.' : 'Nessun dispositivo.'}</td></tr>}
          </tbody>
        </table>
      )}
      {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={closeMenu} />}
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
