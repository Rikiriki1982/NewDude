import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, fmtDate, lineStyleLabel, originLabel, type DismissedMap, type LinkType, type MapSummary } from '../api'
import { LineSample } from './MapPage'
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
      <LinkTypes />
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

// Tipi di collegamento: nome, colore e tratto usati sulle mappe e nella legenda.
function LinkTypes() {
  const isAdmin = useIsAdmin()
  const [types, setTypes] = useState<LinkType[]>([])
  const [error, setError] = useState('')
  const load = () => api.linkTypes().then(setTypes).catch(e => setError(e.message))
  useEffect(() => { load() }, [])
  const blank: Pick<LinkType, 'name' | 'color' | 'style' | 'width'> = { name: '', color: '#ffd33d', style: 'solid', width: 2 }
  const [draft, setDraft] = useState(blank)

  const save = (t: Pick<LinkType, 'name' | 'color' | 'style' | 'width'>, id: number | null) =>
    api.saveLinkType(id, t).then(() => { if (!id) setDraft(blank); load() }).catch(e => setError(e.message))
  const remove = (t: LinkType) => {
    if (!window.confirm(`Eliminare il tipo "${t.name}"?${t.links > 0 ? ` I ${t.links} collegamenti che lo usano restano, senza tipo.` : ''}`)) return
    api.deleteLinkType(t.id).then(load).catch(e => setError(e.message))
  }
  const set = (id: number, k: keyof LinkType, v: string | number) => setTypes(ts => ts.map(t => t.id === id ? { ...t, [k]: v } : t))

  return (
    <section>
      <h2>Tipi di collegamento</h2>
      <p className="muted small">Ogni tipo ha un colore e un tratto. Lo scegli cliccando (o col tasto destro) su un collegamento nella mappa. Se un'estremità è giù, il collegamento diventa rosso.</p>
      {error && <p className="error" onClick={() => setError('')}>{error}</p>}
      <table className="link-types">
        <thead><tr><th>Esempio</th><th>Nome</th><th>Colore</th><th>Tratto</th><th>Spessore</th><th>Usato</th>{isAdmin && <th />}</tr></thead>
        <tbody>
          {types.map(t => (
            <tr key={t.id}>
              <td><LineSample color={t.color} style={t.style} width={t.width} /></td>
              {isAdmin ? <>
                <td><input value={t.name} onChange={e => set(t.id, 'name', e.target.value)} aria-label="Nome" /></td>
                <td><input type="color" value={t.color} onChange={e => set(t.id, 'color', e.target.value)} aria-label="Colore" /></td>
                <td><select value={t.style} onChange={e => set(t.id, 'style', e.target.value)} aria-label="Tratto">
                  {Object.entries(lineStyleLabel).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
                </select></td>
                <td><select value={t.width} onChange={e => set(t.id, 'width', Number(e.target.value))} aria-label="Spessore">
                  {[1, 2, 3, 4, 5].map(w => <option key={w} value={w}>{w}</option>)}
                </select></td>
              </> : <><td>{t.name}</td><td className="mono small">{t.color}</td><td>{lineStyleLabel[t.style]}</td><td>{t.width}</td></>}
              <td className="muted small">{t.links} collegamenti</td>
              {isAdmin && <td><div className="row">
                <button className="link" onClick={() => save(t, t.id)}>Salva</button>
                <button className="link danger-link" onClick={() => remove(t)}>Elimina</button>
              </div></td>}
            </tr>
          ))}
          {isAdmin && (
            <tr>
              <td><LineSample color={draft.color} style={draft.style} width={draft.width} /></td>
              <td><input value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} placeholder="Nuovo tipo, es. Rame telefonico" aria-label="Nome nuovo tipo" /></td>
              <td><input type="color" value={draft.color} onChange={e => setDraft({ ...draft, color: e.target.value })} aria-label="Colore nuovo tipo" /></td>
              <td><select value={draft.style} onChange={e => setDraft({ ...draft, style: e.target.value as LinkType['style'] })} aria-label="Tratto nuovo tipo">
                {Object.entries(lineStyleLabel).map(([k, v]) => <option key={k} value={k}>{v}</option>)}
              </select></td>
              <td><select value={draft.width} onChange={e => setDraft({ ...draft, width: Number(e.target.value) })} aria-label="Spessore nuovo tipo">
                {[1, 2, 3, 4, 5].map(w => <option key={w} value={w}>{w}</option>)}
              </select></td>
              <td />
              <td><button className="secondary" disabled={!draft.name.trim()} onClick={() => save(draft, null)}>Aggiungi</button></td>
            </tr>
          )}
        </tbody>
      </table>
    </section>
  )
}
