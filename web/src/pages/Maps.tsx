import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, fmtDate, originLabel, type DismissedMap, type MapSummary } from '../api'
import { useIsAdmin } from '../App'

// Elenco di tutte le mappe: ricerca, filtri ed eliminazione (anche di più
// mappe insieme). Eliminare una mappa tocca solo NewDude: i dispositivi restano.
export default function Maps() {
  const isAdmin = useIsAdmin()
  const [maps, setMaps] = useState<MapSummary[] | null>(null)
  const [dismissed, setDismissed] = useState<DismissedMap[]>([])
  const [q, setQ] = useState('')
  const [origin, setOrigin] = useState('')
  const [state, setState] = useState('')
  const [empty, setEmpty] = useState(false)
  const [sel, setSel] = useState<Set<number>>(new Set())
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  const load = () => {
    api.maps().then(setMaps).catch(e => setError(e.message))
    if (isAdmin) api.dismissedMaps().then(setDismissed).catch(() => {})
  }
  useEffect(load, [isAdmin])

  const t = q.trim().toLowerCase()
  const rows = (maps ?? [])
    .filter(m => !t || m.name.toLowerCase().includes(t))
    .filter(m => !origin || m.origin === origin)
    .filter(m => !state || (state === 'down' ? m.down > 0 : m.down === 0 && m.devices > 0))
    .filter(m => !empty || m.devices === 0)
    .sort((a, b) => a.name.localeCompare(b.name, 'it'))
  const allSel = rows.length > 0 && rows.every(m => sel.has(m.id))
  const toggle = (id: number) => setSel(s => { const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n })
  const chosen = (maps ?? []).filter(m => sel.has(m.id))

  const remove = async (list: MapSummary[]) => {
    if (list.length === 0) return
    const uisp = list.filter(m => m.origin === 'uisp').length
    const names = list.slice(0, 10).map(m => `• ${m.name}`).join('\n') + (list.length > 10 ? `\n… e altre ${list.length - 10}` : '')
    if (!window.confirm(`Eliminare ${list.length === 1 ? 'questa mappa' : `queste ${list.length} mappe`}?\n\n${names}\n\n` +
      'I dispositivi restano in NewDude: spariscono solo da queste mappe. Sulla rete non cambia nulla.' +
      (uisp > 0 ? `\n${uisp} sono mappe automatiche UISP: non verranno ricreate (puoi ripristinarle qui sotto).` : ''))) return
    setBusy(true)
    try {
      await api.deleteMaps(list.map(m => m.id))
      setSel(new Set())
      load()
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="page">
      <div className="page-head">
        <h1>Mappe</h1>
        <span className="muted">{maps ? `${rows.length} di ${maps.length}` : ''}</span>
      </div>
      <div className="filters">
        <input type="search" placeholder="Cerca mappa per nome" value={q} onChange={e => setQ(e.target.value)} aria-label="Cerca mappa" autoFocus />
        <select value={origin} onChange={e => setOrigin(e.target.value)} aria-label="Origine">
          <option value="">Tutte le origini</option>
          <option value="manual">Create a mano</option>
          <option value="dude">Importate da The Dude</option>
          <option value="uisp">Automatiche UISP</option>
        </select>
        <select value={state} onChange={e => setState(e.target.value)} aria-label="Stato">
          <option value="">Qualsiasi stato</option>
          <option value="down">Con dispositivi giù</option>
          <option value="ok">Tutto a posto</option>
        </select>
        <label className="row" style={{ flexDirection: 'row', alignItems: 'center' }}>
          <input type="checkbox" checked={empty} onChange={e => setEmpty(e.target.checked)} /> Solo mappe senza dispositivi
        </label>
      </div>
      {isAdmin && sel.size > 0 && (
        <div className="bulkbar">
          <span>{sel.size} selezionate</span>
          <button className="danger" disabled={busy} onClick={() => remove(chosen)}>Elimina selezionate</button>
          <button className="secondary" onClick={() => setSel(new Set())}>Deseleziona</button>
        </div>
      )}
      {error && <p className="error" onClick={() => setError('')}>{error}</p>}
      {maps === null ? <p className="muted">Caricamento…</p> : (
        <table>
          <thead><tr>
            {isAdmin && <th className="check"><input type="checkbox" aria-label="Seleziona tutte" checked={allSel}
              onChange={() => setSel(allSel ? new Set() : new Set(rows.map(m => m.id)))} /></th>}
            <th>Nome</th><th>Origine</th><th>Dispositivi</th><th>Stato</th>{isAdmin && <th />}
          </tr></thead>
          <tbody>
            {rows.map(m => (
              <tr key={m.id}>
                {isAdmin && <td className="check"><input type="checkbox" aria-label={`Seleziona ${m.name}`} checked={sel.has(m.id)} onChange={() => toggle(m.id)} /></td>}
                <td><Link to={`/mappa/${m.id}`}>{m.name}</Link></td>
                <td className="muted small">{originLabel[m.origin]}</td>
                <td>{m.devices}{m.nodes > m.devices ? <span className="muted small"> (+{m.nodes - m.devices} altri elementi)</span> : ''}</td>
                <td>{m.devices === 0 ? <span className="muted">vuota</span>
                  : m.down > 0 ? <><span className="dot down" /> {m.down} giù</> : <><span className="dot up" /> {m.up}/{m.devices} su</>}</td>
                {isAdmin && <td><button className="link danger-link" onClick={() => remove([m])}>Elimina</button></td>}
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={6} className="muted">Nessuna mappa trovata.</td></tr>}
          </tbody>
        </table>
      )}
      {isAdmin && dismissed.length > 0 && (
        <section>
          <h2>Mappe UISP eliminate</h2>
          <p className="muted small">Queste mappe automatiche non vengono più ricreate. Ripristinandole, tornano alla prossima sincronizzazione con UISP.</p>
          <table>
            <thead><tr><th>Nome</th><th>Integrazione</th><th>Eliminata il</th><th /></tr></thead>
            <tbody>
              {dismissed.map(d => (
                <tr key={`${d.integration_id}|${d.key}`}>
                  <td>{d.name}</td><td>{d.integration_name}</td><td>{fmtDate(d.at)}</td>
                  <td><button className="link" onClick={() => api.restoreDismissedMap(d.integration_id, d.key).then(load).catch(e => setError(e.message))}>Ripristina</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}
    </div>
  )
}
