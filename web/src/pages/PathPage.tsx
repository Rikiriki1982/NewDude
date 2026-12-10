import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import {
  Background, Controls, Handle, MiniMap, Position, ReactFlow, ReactFlowProvider, useReactFlow,
  type Edge, type Node, type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { Link } from 'react-router-dom'
import { api, type SpofItem, type Status, type Topology, type TopologyDiff, type TopoNode } from '../api'
import { useLive } from '../live'
import { useIsAdmin } from '../App'
import { ContextMenu, deviceMenu, HealthLine, linkQuality, PreviewCard, RemotePreview, type MenuItem } from '../preview'

// Percorso: tutta la rete (tutte le mappe unite) disposta ad albero a partire
// da un dispositivo o da un sito. Serve a seguire l'instradamento: da
// Vigevano, attraverso i ponti, fino a Garlasco e oltre.

type PNodeData = { t: TopoNode; status: Status; hidden: number; root: boolean; onPath: boolean; isolates?: number }
type PNode = Node<PNodeData>

const wirelessKinds = new Set(['point to point', 'wireless'])
const COL = 290, ROW = 62

function PathNodeView({ data }: NodeProps<PNode>) {
  const t = data.t
  const cls = `${data.root ? 'root' : ''} ${data.onPath ? 'on-path' : ''}`
  const more = data.hidden > 0 && <span className="more-chip" title="Clic per aprire questo ramo">+{data.hidden}</span>
  const handles = <>
    <Handle type="target" position={Position.Left} isConnectable={false} />
    <Handle type="source" position={Position.Right} isConnectable={false} />
  </>
  if (t.kind === 'junction') {
    return <div className={`map-node map-label dot-only ${cls}`} title="Punto di giunzione">{handles}{more}</div>
  }
  if (t.kind === 'cloud') {
    return <div className={`map-node map-cloud ${cls}`}>{handles}<div className="map-node-name">{t.name}</div>{more}</div>
  }
  if (t.kind === 'site') {
    return <div className={`map-node map-submap ${data.status} ${cls}`}>{handles}<div className="map-node-name">{t.name}</div><HealthLine h={t.health} />{more}</div>
  }
  return (
    <div className={`map-node ${data.status} ${cls}`}>
      {handles}
      <span className={`dot ${data.status}`} />
      <div>
        <div className="map-node-name">{t.name}</div>
        <div className="map-node-addr">{t.address}</div>
      </div>
      {data.isolates != null && <span className="spof-badge" title={`Punto critico: se cade isola ${data.isolates} dispositivi`}>⚠ {data.isolates}</span>}
      {t.clients != null && t.clients > 1 && <span className="client-badge" title={`${t.clients} client collegati`}>{t.clients}</span>}
      {more}
    </div>
  )
}

const nodeTypes = { p: PathNodeView }

export default function PathPage() {
  return <ReactFlowProvider><PathView /></ReactFlowProvider>
}

function label(t: TopoNode) {
  if (t.kind === 'site') return `${t.name} (mappa)`
  if (t.kind === 'device') return `${t.name} (${t.address})`
  return t.name || 'giunzione'
}

function PathView() {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const flow = useReactFlow()
  const { status } = useLive()
  const [topo, setTopo] = useState<Topology | null>(null)
  const [error, setError] = useState('')
  const isAdmin = useIsAdmin()
  const [depth, setDepth] = useState(() => Number(params.get('liv')) || 3)
  const [gateway, setGateway] = useState<string>('')
  const [diff, setDiff] = useState<TopologyDiff | null>(null)
  const [showDiff, setShowDiff] = useState(false)
  const [spof, setSpof] = useState<SpofItem[] | null>(null)
  const [showSpof, setShowSpof] = useState(false)
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [hover, setHover] = useState<{ t: TopoNode; x: number; y: number } | null>(null)
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null)
  const [query, setQuery] = useState('')
  const [toQuery, setToQuery] = useState('')
  const closeMenu = useCallback(() => setMenu(null), [])

  const reload = useCallback(() => {
    api.topology().then(setTopo).catch(e => setError(e.message))
    api.getRoot().then(r => setGateway(r.device_id ? `d${r.device_id}` : '')).catch(() => {})
  }, [])
  useEffect(reload, [reload])
  useEffect(() => { api.topologySpof().then(r => setSpof(r.items)).catch(() => {}) }, [gateway])
  const spofBy = useMemo(() => new Map((spof ?? []).map(s => [`d${s.device_id}`, s])), [spof])
  useEffect(() => { if (showDiff && !diff) api.topologyDiff().then(setDiff).catch(e => setError(e.message)) }, [showDiff, diff])

  const byId = useMemo(() => new Map((topo?.nodes ?? []).map(n => [n.id, n])), [topo])
  const adj = useMemo(() => {
    const a = new Map<string, { to: string; hub: boolean }[]>()
    for (const e of topo?.edges ?? []) {
      if (!a.has(e.a)) a.set(e.a, [])
      if (!a.has(e.b)) a.set(e.b, [])
      a.get(e.a)!.push({ to: e.b, hub: !!e.hub })
      a.get(e.b)!.push({ to: e.a, hub: !!e.hub })
    }
    return a
  }, [topo])

  // Punto di partenza: quello dell'indirizzo, poi il gateway principale,
  // altrimenti il sito più collegato.
  const rootId = useMemo(() => {
    const p = params.get('da')
    if (p && byId.has(p)) return p
    if (gateway && byId.has(gateway)) return gateway
    let best = '', deg = -1
    for (const n of topo?.nodes ?? []) {
      const d = adj.get(n.id)?.length ?? 0
      if (n.kind === 'site' && d > deg) { best = n.id; deg = d }
    }
    return best
  }, [params, byId, adj, topo, gateway])
  const targetId = params.get('a') ?? ''

  useEffect(() => { setExpanded(new Set()) }, [rootId])

  // Percorso più breve da rootId verso ogni nodo. Le unioni "sito" (non
  // fisiche) costano di più, così il percorso segue i collegamenti veri
  // (es. il ponte M -> S) e passa dal sito solo se non c'è altro.
  // level = numero di salti lungo il percorso scelto, parent = nodo precedente.
  const bfs = useMemo(() => {
    const level = new Map<string, number>(), parent = new Map<string, string>()
    if (!rootId) return { level, parent }
    const dist = new Map<string, number>([[rootId, 0]])
    level.set(rootId, 0)
    const done = new Set<string>()
    const buckets: string[][] = [[rootId]]
    for (let d = 0; d < buckets.length; d++) {
      const bucket = (buckets[d] ?? []).sort((x, y) => (byId.get(x)?.name ?? '').localeCompare(byId.get(y)?.name ?? ''))
      for (const cur of bucket) {
        if (done.has(cur) || dist.get(cur) !== d) continue
        done.add(cur)
        for (const { to, hub } of adj.get(cur) ?? []) {
          const nd = d + (hub ? 3 : 1)
          if (dist.has(to) && dist.get(to)! <= nd) continue
          dist.set(to, nd)
          level.set(to, level.get(cur)! + 1)
          parent.set(to, cur)
          ;(buckets[nd] ??= []).push(to)
        }
      }
    }
    return { level, parent }
  }, [rootId, adj, byId])

  const path = useMemo(() => {
    const s = new Set<string>()
    if (!targetId || !bfs.level.has(targetId)) return s
    for (let c: string | undefined = targetId; c; c = bfs.parent.get(c)) s.add(c)
    return s
  }, [targetId, bfs])

  const { nodes, edges, stats } = useMemo(() => {
    const children = new Map<string, string[]>()
    for (const [c, p] of bfs.parent) {
      if (!children.has(p)) children.set(p, [])
      children.get(p)!.push(c)
    }
    const visible = new Set<string>()
    for (const [id, l] of bfs.level) if (l <= depth) visible.add(id)
    for (const id of path) visible.add(id)
    // I rami aperti a mano mostrano un livello in più.
    for (const id of expanded) if (visible.has(id)) for (const c of children.get(id) ?? []) visible.add(c)

    // Albero ordinato: le foglie una sotto l'altra, i genitori al centro dei figli.
    const row = new Map<string, number>()
    let next = 0
    const place = (id: string) => {
      const kids = (children.get(id) ?? []).filter(c => visible.has(c))
      if (kids.length === 0) { row.set(id, next++); return }
      kids.forEach(place)
      row.set(id, (row.get(kids[0])! + row.get(kids[kids.length - 1])!) / 2)
    }
    if (rootId) place(rootId)

    const ns: PNode[] = []
    let down = 0, devs = 0
    for (const id of visible) {
      const t = byId.get(id)
      if (!t) continue
      const st = (t.device_id != null && status[t.device_id]) || t.status
      if (t.kind === 'device') { devs++; if (st === 'down') down++ }
      const hidden = (children.get(id) ?? []).filter(c => !visible.has(c)).length
      ns.push({
        id, type: 'p', position: { x: bfs.level.get(id)! * COL, y: row.get(id)! * ROW },
        data: { t, status: st, hidden, root: id === rootId, onPath: path.has(id), isolates: spofBy.get(id)?.devices }, draggable: false,
      })
    }
    const es: Edge[] = []
    for (const e of topo?.edges ?? []) {
      if (!visible.has(e.a) || !visible.has(e.b)) continue
      const tree = bfs.parent.get(e.a) === e.b || bfs.parent.get(e.b) === e.a
      if (e.hub && !tree) continue // unione col sito non usata: non è un cavo, non la si disegna
      // Verso destra: dal livello più basso al più alto.
      const [s, t] = (bfs.level.get(e.a)! <= bfs.level.get(e.b)!) ? [e.a, e.b] : [e.b, e.a]
      const sa = byId.get(s), ta = byId.get(t)
      const stS = sa?.device_id != null ? (status[sa.device_id] ?? sa.status) : 'unknown'
      const stT = ta?.device_id != null ? (status[ta.device_id] ?? ta.status) : 'unknown'
      const st = stS === 'down' || stT === 'down' ? 'down' : stS === 'unreachable' || stT === 'unreachable' ? 'unreachable'
        : stS === 'up' && stT === 'up' ? 'up' : 'unknown'
      const q = linkQuality(sa?.metrics?.['wireless.signal_dbm'] != null || sa?.metrics?.['wireless.capacity_down_bps'] != null ? sa?.metrics : ta?.metrics)
      const isRadio = (e.kind && wirelessKinds.has(e.kind)) || q != null
      const onPath = path.has(e.a) && path.has(e.b) && tree
      es.push({
        id: `${e.a}-${e.b}`, source: s, target: t,
        className: `link ${st}${e.kind && wirelessKinds.has(e.kind) ? ' wireless' : ''}${tree ? '' : ' extra'}${e.hub ? ' hub' : ''}${onPath ? ' on-path' : ''}`,
        label: tree && (e.kind || q) ? [e.kind, isRadio ? q : null].filter(Boolean).join(' · ') : undefined,
        labelBgPadding: [5, 2] as [number, number], labelBgBorderRadius: 4,
      })
    }
    return { nodes: ns, edges: es, stats: { shown: devs, down, reach: bfs.level.size } }
  }, [bfs, depth, expanded, path, rootId, byId, topo, status, spofBy])

  // Inquadra quando cambia il punto di partenza o la destinazione.
  useEffect(() => {
    const t = window.setTimeout(() => {
      if (targetId && path.size > 0) flow.fitView({ nodes: [...path].map(id => ({ id })), padding: 0.3, duration: 300 })
      else flow.fitView({ padding: 0.15, duration: 300 })
    }, 50)
    return () => window.clearTimeout(t)
  }, [rootId, targetId, path, flow, topo])

  const options = useMemo(() => (topo?.nodes ?? []).filter(n => n.kind === 'device' || n.kind === 'site')
    .sort((a, b) => a.name.localeCompare(b.name)), [topo])
  const pick = (text: string) => options.find(n => label(n) === text)

  const setRoot = (id: string) => { setParams(p => { p.set('da', id); p.delete('a'); return p }); setQuery('') }
  const setTarget = (id: string) => { setParams(p => { p.set('a', id); return p }); setToQuery('') }

  const toggle = (id: string) => setExpanded(s => { const n = new Set(s); n.has(id) ? n.delete(id) : n.add(id); return n })

  const openMenu = (e: React.MouseEvent, n: PNode) => {
    e.preventDefault()
    setHover(null)
    const t = n.data.t
    let items: MenuItem[] = []
    if (t.kind === 'device' && t.device_id != null) {
      items = deviceMenu({ deviceId: t.device_id, name: t.name, address: t.address, kind: t.device_kind,
        clients: t.metrics?.['wireless.clients'], isAdmin, onSetRoot: () => { reload(); setRoot(t.id) }, onChanged: reload })
        .filter(i => !(typeof i === 'object' && 'to' in i && i.to?.startsWith('/percorso')))
    } else if (t.kind === 'site' && t.map_id != null) {
      items = [{ title: t.name }, { label: 'Apri la mappa', to: `/mappa/${t.map_id}` }]
    }
    if (t.kind !== 'junction') {
      items.push('sep', { label: 'Riparti da qui', onClick: () => setRoot(t.id) })
      if (t.id !== rootId) items.push({ label: 'Mostra il percorso fin qui', onClick: () => setTarget(t.id) })
    }
    if (n.data.hidden > 0 || expanded.has(t.id)) items.push({ label: expanded.has(t.id) ? 'Chiudi il ramo' : `Apri il ramo (+${n.data.hidden})`, onClick: () => toggle(t.id) })
    setMenu({ x: e.clientX, y: e.clientY, items })
  }

  const root = byId.get(rootId)
  const target = byId.get(targetId)

  return (
    <div className="map-page">
      <div className="toolbar">
        <label className="inline">Parti da
          <input list="path-opts" value={query} placeholder={root ? label(root) : 'cerca dispositivo o mappa…'}
            onChange={e => { setQuery(e.target.value); const n = pick(e.target.value); if (n) setRoot(n.id) }} style={{ minWidth: 260 }} />
        </label>
        <label className="inline">fino a
          <input list="path-opts" value={toQuery} placeholder={target ? label(target) : 'facoltativo'}
            onChange={e => { setToQuery(e.target.value); const n = pick(e.target.value); if (n) setTarget(n.id) }} style={{ minWidth: 220 }} />
        </label>
        {target && <button className="secondary" onClick={() => setParams(p => { p.delete('a'); return p })}>Togli</button>}
        <datalist id="path-opts">{options.map(n => <option key={n.id} value={label(n)} />)}</datalist>
        <label className="inline">Livelli
          <select value={depth} onChange={e => setDepth(Number(e.target.value))}>
            {[1, 2, 3, 4, 5, 6, 8].map(d => <option key={d} value={d}>{d}</option>)}
            <option value={99}>tutti</option>
          </select>
        </label>
        {topo && <span className="muted small">
          {stats.shown} dispositivi mostrati{stats.down > 0 && <>, <span className="error">{stats.down} giù</span></>} · {stats.reach} elementi raggiungibili
          {target && !bfs.level.has(targetId) && <span className="error"> · {target.name} non è collegato a questo punto di partenza</span>}
        </span>}
        <button className="secondary" onClick={() => setShowDiff(s => !s)}>Mappa e rete reale</button>
        <button className="secondary" onClick={() => setShowSpof(s => !s)} disabled={!gateway}>Punti critici{spof ? ` (${spof.length})` : ''}</button>
        {gateway && byId.get(gateway) && <span className="muted small">Gateway principale: <b>{byId.get(gateway)!.name}</b></span>}
        {!gateway && isAdmin && <span className="muted small">Nessun gateway principale: tasto destro su un dispositivo → "Imposta come gateway principale"</span>}
        {error && <span className="error small">{error}</span>}
      </div>
      <div className="crumbs">
        <span className="muted small">
          Tutte le mappe unite in una sola rete. Passa sopra un nodo per CPU, RAM e client; tasto destro per entrare nel dispositivo;
          doppio clic per ripartire da lì; clic su un nodo con <span className="more-chip static">+N</span> per aprire il ramo.
          Le linee tratteggiate chiare sono collegamenti di riserva.
        </span>
      </div>
      <div className="map-canvas">
        <ReactFlow
          nodes={nodes} edges={edges} nodeTypes={nodeTypes}
          nodesDraggable={false} nodesConnectable={false} elementsSelectable={false}
          onNodeClick={(_, n) => { if (n.data.hidden > 0 || expanded.has(n.id)) toggle(n.id) }}
          onNodeDoubleClick={(_, n) => {
            if (n.data.t.kind === 'site' && n.id === rootId && n.data.t.map_id != null) navigate(`/mappa/${n.data.t.map_id}`)
            else if (n.data.t.kind !== 'junction') setRoot(n.id)
          }}
          onNodeContextMenu={openMenu}
          onNodeMouseEnter={(e, n) => !menu && n.data.t.kind !== 'junction' && setHover({ t: n.data.t, x: e.clientX, y: e.clientY })}
          onNodeMouseLeave={() => setHover(null)}
          onMoveStart={() => setHover(null)}
          onPaneClick={() => setMenu(null)}
          minZoom={0.05} forceColorMode="dark" proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls showInteractive={false} />
          <MiniMap pannable zoomable bgColor="#161c24" maskColor="rgba(15,20,25,0.6)" nodeColor={n => `var(--${(n.data as PNodeData).status})`} />
        </ReactFlow>
        {hover && hover.t.device_id != null && <RemotePreview deviceId={hover.t.device_id} x={hover.x} y={hover.y} />}
        {hover && hover.t.kind === 'site' && <PreviewCard d={{ name: hover.t.name, status: hover.t.status, health: hover.t.health }} x={hover.x} y={hover.y}
          extra={<div className="muted small">Doppio clic per ripartire da qui, tasto destro per aprire la mappa</div>} />}
        {showSpof && <SpofPanel items={spof} onClose={() => setShowSpof(false)} onPick={id => { setShowSpof(false); setRoot(id) }} />}
        {showDiff && <DiffPanel diff={diff} onClose={() => setShowDiff(false)} />}
        {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={closeMenu} />}
        {!topo && !error && <p className="muted" style={{ padding: 24 }}>Caricamento della rete…</p>}
      </div>
    </div>
  )
}

// Differenze tra le mappe e i vicini visti dagli apparati.
function DiffPanel({ diff, onClose }: { diff: TopologyDiff | null; onClose: () => void }) {
  const list = (title: string, help: string, rows: { a: string; a_id: number; b: string; b_id: number; iface?: string }[]) => (
    <details open={rows.length > 0 && rows.length < 40}>
      <summary><b>{rows.length}</b> {title}</summary>
      <p className="muted small">{help}</p>
      {rows.length > 0 && <table><tbody>{rows.slice(0, 300).map((r, i) => (
        <tr key={i}><td><Link to={`/dispositivi/${r.a_id}`}>{r.a}</Link></td><td className="muted">{r.iface}</td><td><Link to={`/dispositivi/${r.b_id}`}>{r.b}</Link></td></tr>
      ))}</tbody></table>}
    </details>
  )
  return (
    <div className="diff-panel card stack">
      <div className="row"><h3 style={{ margin: 0 }}>Mappa e rete reale</h3><span className="grow" style={{ flex: 1 }} /><button className="secondary" onClick={onClose}>Chiudi</button></div>
      {!diff ? <p className="muted">Confronto in corso…</p> : <>
        <p className="muted small">
          Confronto tra i collegamenti delle mappe e i vicini (MNDP/LLDP/CDP) che gli apparati MikroTik dichiarano via API.
          Dati disponibili da <b>{diff.devices_with_data}</b> dispositivi su {diff.devices}: per gli altri servono utente API e raggiungibilità.
        </p>
        {list('collegamenti confermati', 'Sulla mappa e visti dagli apparati.', diff.confirmed)}
        {list('sulla mappa ma non visti', 'Disegnati sulla mappa, ma l\'apparato non vede l\'altro come vicino: collegamento cambiato, o passa da uno switch non gestito.', diff.unconfirmed)}
        {list('in rete ma non sulla mappa', 'I due apparati si vedono come vicini ma sulla mappa non sono collegati.', diff.missing)}
        <details>
          <summary><b>{diff.unknown.length}</b> vicini sconosciuti a NewDude</summary>
          <p className="muted small">Apparati visti in rete che non sono tra i dispositivi: forse da aggiungere.</p>
          <table><tbody>{diff.unknown.slice(0, 300).map((u, i) => (
            <tr key={i}><td>{u.identity || u.mac}</td><td className="mono">{u.address}</td><td className="muted">{u.board || u.platform}</td><td className="muted">da {u.seen_by} ({u.iface})</td></tr>
          ))}</tbody></table>
        </details>
      </>}
    </div>
  )
}

// Punti singoli di guasto: se cadono, isolano dal gateway una parte della rete.
function SpofPanel({ items, onClose, onPick }: { items: SpofItem[] | null; onClose: () => void; onPick: (id: string) => void }) {
  return (
    <div className="diff-panel card stack">
      <div className="row"><h3 style={{ margin: 0 }}>Punti critici</h3><span style={{ flex: 1 }} /><button className="secondary" onClick={onClose}>Chiudi</button></div>
      <p className="muted small">Dispositivi senza strada alternativa: se cadono, quelli a valle restano isolati dal gateway principale. Calcolato sui collegamenti delle mappe; clic su un nome per vederne il ramo.</p>
      {!items ? <p className="muted">Calcolo in corso…</p> : items.length === 0 ? <p className="muted">Nessuno.</p> :
        <table><thead><tr><th>Dispositivo</th><th>Isola</th><th>Client</th></tr></thead><tbody>
          {items.slice(0, 200).map(s => (
            <tr key={s.device_id}>
              <td><span className={`dot ${s.status}`} /> <a href="#" onClick={e => { e.preventDefault(); onPick(`d${s.device_id}`) }}>{s.name}</a></td>
              <td><b>{s.devices}</b></td><td>{s.clients || ''}</td>
            </tr>
          ))}
        </tbody></table>}
    </div>
  )
}