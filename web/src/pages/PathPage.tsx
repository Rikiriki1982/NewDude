import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import {
  Background, Controls, Handle, MiniMap, Position, ReactFlow, ReactFlowProvider, useReactFlow,
  type Edge, type Node, type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { api, type Status, type Topology, type TopoNode } from '../api'
import { useLive } from '../live'
import { ContextMenu, deviceMenu, RemotePreview, type MenuItem } from '../preview'

// Percorso: tutta la rete (tutte le mappe unite) disposta ad albero a partire
// da un dispositivo o da un sito. Serve a seguire l'instradamento: da
// Vigevano, attraverso i ponti, fino a Garlasco e oltre.

type PNodeData = { t: TopoNode; status: Status; hidden: number; root: boolean; onPath: boolean }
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
    return <div className={`map-node map-submap ${cls}`}>{handles}<div className="map-node-name">{t.name}</div>{more}</div>
  }
  return (
    <div className={`map-node ${data.status} ${cls}`}>
      {handles}
      <span className={`dot ${data.status}`} />
      <div>
        <div className="map-node-name">{t.name}</div>
        <div className="map-node-addr">{t.address}</div>
      </div>
      {t.clients != null && <span className="client-badge" title={`${t.clients} client collegati`}>{t.clients}</span>}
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
  const [depth, setDepth] = useState(3)
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [hover, setHover] = useState<{ id: number; x: number; y: number } | null>(null)
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null)
  const [query, setQuery] = useState('')
  const [toQuery, setToQuery] = useState('')
  const closeMenu = useCallback(() => setMenu(null), [])

  useEffect(() => { api.topology().then(setTopo).catch(e => setError(e.message)) }, [])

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

  // Punto di partenza: quello dell'indirizzo, altrimenti il sito più collegato.
  const rootId = useMemo(() => {
    const p = params.get('da')
    if (p && byId.has(p)) return p
    let best = '', deg = -1
    for (const n of topo?.nodes ?? []) {
      const d = adj.get(n.id)?.length ?? 0
      if (n.kind === 'site' && d > deg) { best = n.id; deg = d }
    }
    return best
  }, [params, byId, adj, topo])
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
        data: { t, status: st, hidden, root: id === rootId, onPath: path.has(id) }, draggable: false,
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
      const st = stS === 'down' || stT === 'down' ? 'down' : stS === 'up' && stT === 'up' ? 'up' : 'unknown'
      const onPath = path.has(e.a) && path.has(e.b) && tree
      es.push({
        id: `${e.a}-${e.b}`, source: s, target: t,
        className: `link ${st}${e.kind && wirelessKinds.has(e.kind) ? ' wireless' : ''}${tree ? '' : ' extra'}${e.hub ? ' hub' : ''}${onPath ? ' on-path' : ''}`,
        label: e.kind && tree ? e.kind : undefined,
        labelBgPadding: [5, 2] as [number, number], labelBgBorderRadius: 4,
      })
    }
    return { nodes: ns, edges: es, stats: { shown: devs, down, reach: bfs.level.size } }
  }, [bfs, depth, expanded, path, rootId, byId, topo, status])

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
      items = deviceMenu({ deviceId: t.device_id, name: t.name, address: t.address, kind: t.device_kind })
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
          onNodeMouseEnter={(e, n) => !menu && n.data.t.device_id != null && setHover({ id: n.data.t.device_id, x: e.clientX, y: e.clientY })}
          onNodeMouseLeave={() => setHover(null)}
          onMoveStart={() => setHover(null)}
          onPaneClick={() => setMenu(null)}
          minZoom={0.05} forceColorMode="dark" proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls showInteractive={false} />
          <MiniMap pannable zoomable bgColor="#161c24" maskColor="rgba(15,20,25,0.6)" nodeColor={n => `var(--${(n.data as PNodeData).status})`} />
        </ReactFlow>
        {hover && <RemotePreview deviceId={hover.id} x={hover.x} y={hover.y} />}
        {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={closeMenu} />}
        {!topo && !error && <p className="muted" style={{ padding: 24 }}>Caricamento della rete…</p>}
      </div>
    </div>
  )
}
