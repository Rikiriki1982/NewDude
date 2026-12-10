import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  Background, ConnectionMode, Controls, Handle, MiniMap, Position, ReactFlow, ReactFlowProvider,
  useEdgesState, useNodesState, useReactFlow,
  type Connection, type Edge, type Node, type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { api, formatBps, since, type Device, type MapSummary, type MapLink, type MapNode, type NetMap, type NodeKind, type Status } from '../api'
import { clientCount, ContextMenu, deviceMenu, HealthLine, PreviewCard, RemotePreview, type MenuItem } from '../preview'
import { useLive } from '../live'
import { useIsAdmin } from '../App'

type DeviceNodeData = {
  kind: NodeKind; name: string; address: string; status: Status
  deviceId: number | null; targetMapId: number | null; up: number; down: number; total: number
  src: MapNode
}
type DeviceNode = Node<DeviceNodeData, NodeKind>

// Punti di attacco dei collegamenti: SLOTS per lato, distribuiti lungo tutto
// il lato. Quello centrale serve anche per creare i collegamenti a mano; gli
// altri sono invisibili e li usano i collegamenti quando su un lato ne
// arrivano più di uno, così non partono tutti dallo stesso punto.
const SLOTS = 9
const MID = (SLOTS - 1) / 2
const sides = [
  { id: 't', pos: Position.Top, axis: 'left' },
  { id: 'b', pos: Position.Bottom, axis: 'left' },
  { id: 'l', pos: Position.Left, axis: 'top' },
  { id: 'r', pos: Position.Right, axis: 'top' },
] as const

function Handles() {
  return <>
    {sides.flatMap(sd => Array.from({ length: SLOTS }, (_, i) => (
      <Handle key={sd.id + i} type="source" id={sd.id + i} position={sd.pos}
        className={i === MID ? 'main' : 'slot'} isConnectable={i === MID}
        style={{ [sd.axis]: `${((i + 1) / (SLOTS + 1)) * 100}%` }} />
    )))}
  </>
}

type Side = 't' | 'b' | 'l' | 'r'
type Geom = { x: number; y: number; w: number; h: number }

// Lato di a che guarda verso b (e viceversa).
function facingSides(a: Geom, b: Geom): [Side, Side] {
  const dx = (b.x + b.w / 2) - (a.x + a.w / 2), dy = (b.y + b.h / 2) - (a.y + a.h / 2)
  if (Math.abs(dy) >= Math.abs(dx) * 0.6) return dy > 0 ? ['b', 't'] : ['t', 'b']
  return dx > 0 ? ['r', 'l'] : ['l', 'r']
}

// Assegna a ogni estremità di collegamento un punto del lato: i collegamenti
// che arrivano sullo stesso lato si dividono il lato, in ordine di posizione
// dell'altro nodo, così non si incrociano.
export function spreadHandles(links: { id: string; a: string; b: string }[], geom: Map<string, Geom>) {
  type End = { link: string; end: 'a' | 'b'; other: Geom }
  const groups = new Map<string, End[]>()
  const side = new Map<string, Side>()
  for (const l of links) {
    const ga = geom.get(l.a), gb = geom.get(l.b)
    if (!ga || !gb) continue
    const [sa, sb] = facingSides(ga, gb)
    side.set(l.id + 'a', sa); side.set(l.id + 'b', sb)
    const push = (k: string, e: End) => { const g = groups.get(k); if (g) g.push(e); else groups.set(k, [e]) }
    push(`${l.a}|${sa}`, { link: l.id, end: 'a', other: gb })
    push(`${l.b}|${sb}`, { link: l.id, end: 'b', other: ga })
  }
  const out = new Map<string, string>() // link+end -> id del punto
  for (const [k, ends] of groups) {
    const s = k.slice(k.lastIndexOf('|') + 1) as Side
    const horiz = s === 't' || s === 'b'
    ends.sort((p, q) => horiz ? (p.other.x + p.other.w / 2) - (q.other.x + q.other.w / 2) : (p.other.y + p.other.h / 2) - (q.other.y + q.other.h / 2))
    ends.forEach((e, i) => {
      const frac = (i + 1) / (ends.length + 1)
      const slot = Math.min(SLOTS - 1, Math.max(0, Math.round(frac * (SLOTS + 1)) - 1))
      out.set(e.link + e.end, s + slot)
    })
  }
  return { handle: (link: string, end: 'a' | 'b') => out.get(link + end) ?? ((side.get(link + end) ?? (end === 'a' ? 'b' : 't')) + MID) }
}

function DeviceNodeView({ data, selected }: NodeProps<DeviceNode>) {
  return (
    <div className={`map-node ${data.status} ${selected ? 'selected' : ''}`}>
      <Handles />
      <span className={`dot ${data.status}`} />
      <div>
        <div className="map-node-name">{data.name}</div>
        <div className="map-node-addr">{data.address}</div>
        {data.src.down_since && (data.status === 'down' || data.status === 'unreachable') &&
          <div className="map-node-since">giù da {since(data.src.down_since)}</div>}
      </div>
      <ClientBadge node={data.src} />
    </div>
  )
}

function ClientBadge({ node }: { node: MapNode }) {
  const c = clientCount(node.metrics)
  if (!c) return null
  return <span className="client-badge" title={` `}>{c.n}</span>
}

// Rimando a un'altra mappa: mostra lo stato dei suoi dispositivi, doppio clic per aprirla.
function SubmapNodeView({ data, selected }: NodeProps<DeviceNode>) {
  return (
    <div className={`map-node map-submap ${data.status} ${selected ? 'selected' : ''}`}>
      <Handles />
      <div className="map-node-name">{data.name}</div>
      <div className="counts">
        {data.total === 0 ? 'nessun dispositivo' : <>
          <span className="dot up" /> {data.up}{data.down > 0 && <> · <span className="dot down" /> {data.down} giù</>}
          {(data.src.health?.unreachable ?? 0) > 0 && <> · <span className="dot unreachable" /> {data.src.health!.unreachable}</>} / {data.total}
          {(data.src.health?.aps ?? 0) > 0 && <> · {data.src.health!.aps} AP, {data.src.health!.clients} client</>}
        </>}
      </div>
    </div>
  )
}

function CloudNodeView({ data, selected }: NodeProps<DeviceNode>) {
  return (
    <div className={`map-node map-cloud ${selected ? 'selected' : ''}`}>
      <Handles />
      <div className="map-node-name">{data.name}</div>
    </div>
  )
}

function LabelNodeView({ data, selected }: NodeProps<DeviceNode>) {
  return (
    <div className={`map-node map-label ${data.name ? '' : 'dot-only'} ${selected ? 'selected' : ''}`}>
      <Handles />
      {data.name}
    </div>
  )
}

const nodeTypes = { device: DeviceNodeView, submap: SubmapNodeView, cloud: CloudNodeView, label: LabelNodeView }

// Tipi di collegamento disegnati tratteggiati (radio).
const wirelessKinds = new Set(['point to point', 'wireless'])

export default function MapPage() {
  return (
    <ReactFlowProvider>
      <MapEditor />
    </ReactFlowProvider>
  )
}

function MapEditor() {
  const { id } = useParams()
  const navigate = useNavigate()
  const isAdmin = useIsAdmin()
  const { status } = useLive()
  const flow = useReactFlow()

  const [maps, setMaps] = useState<MapSummary[] | null>(null)
  const [find, setFind] = useState('')
  const [map, setMap] = useState<NetMap | null>(null)
  const [devices, setDevices] = useState<Device[]>([])
  const [nodes, setNodes, onNodesChange] = useNodesState<DeviceNode>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([])
  const [selectedLink, setSelectedLink] = useState<MapLink | null>(null)
  const [hover, setHover] = useState<{ node: MapNode; x: number; y: number } | null>(null)
  const [menu, setMenu] = useState<{ x: number; y: number; items: MenuItem[] } | null>(null)
  const closeMenu = useCallback(() => setMenu(null), [])
  const fitted = useRef<number | null>(null)
  const [error, setError] = useState('')

  const mapId = id ? Number(id) : null

  useEffect(() => {
    api.maps().then(ms => {
      setMaps(ms)
      if (!mapId && ms.length > 0) navigate(`/mappa/${ms[0].id}`, { replace: true })
    }).catch(e => setError(e.message))
    api.devices().then(setDevices).catch(() => {})
  }, [mapId, navigate])

  const load = useCallback(() => {
    if (!mapId) return
    api.map(mapId).then(setMap).catch(e => setError(e.message))
  }, [mapId])

  useEffect(() => {
    load()
    const t = window.setInterval(load, 30000) // traffico dei collegamenti
    return () => window.clearInterval(t)
  }, [load])

  // Le posizioni arrivano dal server solo al caricamento; durante il
  // trascinamento comanda React Flow.
  // Cambiando mappa: via anteprima e menu, e si inquadra la nuova mappa.
  useEffect(() => { setHover(null); setMenu(null); setSelectedLink(null) }, [mapId])
  useEffect(() => {
    if (!map || fitted.current === map.id) return
    fitted.current = map.id
    const t = window.setTimeout(() => flow.fitView({ padding: 0.1 }), 60)
    return () => window.clearTimeout(t)
  }, [map, flow])

  useEffect(() => {
    if (!map) return
    setNodes(prev => {
      const old = new Map(prev.map(n => [n.id, n]))
      return map.nodes.map(n => {
        const o = old.get(String(n.id))
        return {
          id: String(n.id), type: n.kind,
          position: o ? o.position : { x: n.x, y: n.y },
          selected: o?.selected,
          data: {
            kind: n.kind, name: n.name, address: n.address, status: n.status, deviceId: n.device_id,
            targetMapId: n.target_map_id, up: n.up, down: n.down, total: n.total, src: n,
          },
        }
      })
    })
  }, [map, setNodes])

  // Stato in tempo reale dal WebSocket.
  useEffect(() => {
    setNodes(ns => ns.map(n => {
      const s = n.data.deviceId != null ? status[n.data.deviceId] : undefined
      return s && s !== n.data.status ? { ...n, data: { ...n.data, status: s } } : n
    }))
  }, [status, setNodes])

  const nodeStatus = useMemo(() => new Map(nodes.map(n => [n.id, n.data.status])), [nodes])
  const nodeGeom = useMemo(() => new Map<string, Geom>(nodes.map(n => [n.id,
    { x: n.position.x, y: n.position.y, w: n.measured?.width ?? 120, h: n.measured?.height ?? 40 }])), [nodes])

  useEffect(() => {
    if (!map) return
    const spread = spreadHandles(map.links.map(l => ({ id: String(l.id), a: String(l.node_a), b: String(l.node_b) })), nodeGeom)
    setEdges(map.links.map(l => {
      // Nuvole ed etichette non hanno uno stato: contano solo i dispositivi
      // (e le sottomappe) alle estremità.
      const kindOf = (id: number) => map.nodes.find(n => n.id === id)?.kind
      const ends = [l.node_a, l.node_b]
        .filter(id => { const k = kindOf(id); return k === 'device' || k === 'submap' })
        .map(id => nodeStatus.get(String(id)))
      const st = ends.includes('down') ? 'down' : ends.includes('unreachable') ? 'unreachable'
        : ends.length > 0 && ends.every(s => s === 'up') ? 'up' : 'unknown'
      const label = l.rx_bps != null || l.tx_bps != null ? `↓ ${formatBps(l.rx_bps)}  ↑ ${formatBps(l.tx_bps)}` : undefined
      // Collega i lati dei due nodi che si guardano, distribuendo i punti lungo il lato.
      const sh = spread.handle(String(l.id), 'a'), th = spread.handle(String(l.id), 'b')
      return {
        id: String(l.id), source: String(l.node_a), target: String(l.node_b), sourceHandle: sh, targetHandle: th,
        label, className: `link ${st}${l.kind && wirelessKinds.has(l.kind) ? ' wireless' : ''}`, data: { link: l },
        labelBgPadding: [6, 3] as [number, number], labelBgBorderRadius: 4,
      }
    }))
  }, [map, nodeStatus, nodeGeom, setEdges])

  const onConnect = useCallback((c: Connection) => {
    if (!mapId || !isAdmin) return
    api.addLink(mapId, { node_a: Number(c.source), node_b: Number(c.target) }).then(load).catch(e => setError(e.message))
  }, [mapId, isAdmin, load])

  const onNodeDragStop = useCallback((_: unknown, n: DeviceNode) => {
    if (!mapId || !isAdmin) return
    api.moveNode(mapId, Number(n.id), Math.round(n.position.x), Math.round(n.position.y)).catch(e => setError(e.message))
  }, [mapId, isAdmin])

  const onNodesDelete = useCallback((ns: DeviceNode[]) => {
    if (!mapId) return
    Promise.all(ns.map(n => api.deleteNode(mapId, Number(n.id)))).then(load).catch(e => setError(e.message))
  }, [mapId, load])

  const onEdgesDelete = useCallback((es: Edge[]) => {
    if (!mapId) return
    Promise.all(es.map(e => api.deleteLink(mapId, Number(e.id)))).then(load).catch(e => setError(e.message))
    setSelectedLink(null)
  }, [mapId, load])

  const onMapDevices = new Set(map?.nodes.map(n => n.device_id).filter(id => id != null))
  const available = devices.filter(d => !onMapDevices.has(d.id))
  const otherMaps = (maps ?? []).filter(m => m.id !== mapId)

  const center = () => {
    const el = document.querySelector('.map-canvas')!.getBoundingClientRect()
    const p = flow.screenToFlowPosition({ x: el.left + el.width / 2, y: el.top + el.height / 2 })
    return { x: Math.round(p.x), y: Math.round(p.y) }
  }

  const addDevice = (deviceId: number) => {
    if (!mapId) return
    const p = center()
    api.addNode(mapId, deviceId, p.x, p.y).then(load).catch(e => setError(e.message))
  }

  const addElement = (kind: 'submap' | 'cloud' | 'label', target?: number) => {
    if (!mapId) return
    let label: string | undefined
    if (kind !== 'submap') {
      const v = window.prompt(kind === 'cloud' ? 'Nome della nuvola (es. operatore o rete)' : 'Testo dell\'etichetta')
      if (v == null || (kind === 'cloud' && !v.trim())) return
      label = v
    }
    api.addElement(mapId, { kind, target_map_id: target, label, ...center() }).then(load).catch(e => setError(e.message))
  }

  const onNodeDoubleClick = (n: DeviceNode) => {
    if (n.data.kind === 'device' && n.data.deviceId != null) navigate(`/dispositivi/${n.data.deviceId}`)
    else if (n.data.kind === 'submap' && n.data.targetMapId != null) navigate(`/mappa/${n.data.targetMapId}`)
    else if (isAdmin && mapId && (n.data.kind === 'cloud' || n.data.kind === 'label')) {
      const v = window.prompt('Nuovo testo', n.data.name)
      if (v == null || (n.data.kind === 'cloud' && !v.trim())) return
      api.moveNode(mapId, Number(n.id), Math.round(n.position.x), Math.round(n.position.y), v).then(load).catch(e => setError(e.message))
    }
  }

  const openMenu = (e: React.MouseEvent, n: DeviceNode) => {
    e.preventDefault()
    setHover(null)
    const src = n.data.src
    let items: MenuItem[] = []
    if (src.kind === 'device' && src.device_id != null) {
      items = deviceMenu({ deviceId: src.device_id, name: src.name, address: src.address, kind: src.device_kind, maps: src.maps,
        currentMap: mapId ?? undefined, clients: src.metrics?.['wireless.clients'], isAdmin,
        onChanged: () => { load(); api.devices().then(setDevices).catch(() => {}) } })
    } else if (src.kind === 'submap' && src.target_map_id != null) {
      items = [{ title: src.name }, { label: 'Apri la mappa', to: `/mappa/${src.target_map_id}` },
        { label: 'Percorso da qui', to: `/percorso?da=m${src.target_map_id}` }]
    } else if (isAdmin && (src.kind === 'cloud' || src.kind === 'label')) {
      items = [{ label: 'Modifica il testo', onClick: () => onNodeDoubleClick(n) }]
    }
    if (isAdmin && mapId) {
      if (items.length > 0) items.push('sep')
      items.push({ label: 'Togli dalla mappa', danger: true, onClick: () => { if (window.confirm(`Togliere ${src.name || 'questo elemento'} dalla mappa?`)) onNodesDelete([n]) } })
    }
    if (items.length > 0) setMenu({ x: e.clientX, y: e.clientY, items })
  }

  const hoverCard = () => {
    if (!hover) return null
    const n = hover.node
    if (n.kind === 'device') {
      return <RemotePreview deviceId={n.device_id!} x={hover.x} y={hover.y}
        initial={{ name: n.name, address: n.address, status: n.status, info: n.info, metrics: n.metrics, maps: n.maps, down_since: n.down_since }}
        extra={<div className="muted small">Tasto destro per entrare nel dispositivo</div>} />
    }
    if (n.kind === 'submap') {
      return <PreviewCard d={{ name: n.name, status: n.status }} x={hover.x} y={hover.y}
        extra={<div className="small">{n.health ? <HealthLine h={n.health} /> : <>{n.total} dispositivi: {n.up} su{n.down > 0 ? `, ${n.down} giù` : ''}</>}
          <div className="muted">Doppio clic per entrare nella mappa</div></div>} />
    }
    return null
  }

  const createMap = () => {
    const name = window.prompt('Nome della nuova mappa', 'Rete principale')
    if (name) api.createMap(name).then(r => { setMaps(null); navigate(`/mappa/${r.id}`) }).catch(e => setError(e.message))
  }

  // Elimina la mappa aperta (solo in NewDude: i dispositivi restano).
  const deleteMap = () => {
    if (!mapId || !map) return
    const m = maps?.find(x => x.id === mapId)
    const extra = m?.origin === 'uisp' ? '\nÈ una mappa automatica UISP: non verrà ricreata (puoi ripristinarla da Tutte le mappe).' : ''
    if (!window.confirm(`Eliminare la mappa "${map.name}"? I dispositivi restano in NewDude, spariscono solo da questa mappa.${extra}`)) return
    api.deleteMap(mapId).then(() => { fitted.current = null; setMap(null); navigate('/mappa', { replace: true }); setMaps(null) })
      .catch(e => setError(e.message))
  }

  // Trova un elemento nella mappa aperta e lo centra.
  const findOnMap = (q: string) => {
    const t = q.trim().toLowerCase()
    if (!t) return
    const hit = nodes.find(n => n.data.name.toLowerCase() === t || n.data.address === t)
      ?? nodes.find(n => n.data.name.toLowerCase().includes(t) || n.data.address.includes(t))
    if (!hit) { setError(`"${q}" non è in questa mappa`); return }
    setError('')
    setNodes(ns => ns.map(n => ({ ...n, selected: n.id === hit.id })))
    const g = nodeGeom.get(hit.id)
    if (g) flow.setCenter(g.x + g.w / 2, g.y + g.h / 2, { zoom: Math.max(flow.getZoom(), 1.2), duration: 400 })
  }

  if (maps && maps.length === 0) {
    return (
      <div className="empty">
        <h2>Nessuna mappa</h2>
        <p className="muted">Crea una mappa e aggiungi i dispositivi da monitorare.</p>
        {isAdmin ? <button onClick={createMap}>Crea mappa</button> : <p className="muted">Chiedi a un amministratore di crearne una.</p>}
      </div>
    )
  }

  return (
    <div className="map-page">
      <div className="toolbar">
        <select value={mapId ?? ''} onChange={e => navigate(`/mappa/${e.target.value}`)} aria-label="Mappa">
          {maps?.map(m => <option key={m.id} value={m.id}>{m.name}</option>)}
        </select>
        <Link className="small" to="/mappe">Tutte le mappe</Link>
        <form className="find" onSubmit={e => { e.preventDefault(); findOnMap(find) }}>
          <input list="map-find" placeholder="Trova nella mappa…" value={find} onChange={e => setFind(e.target.value)} aria-label="Trova nella mappa" />
          <datalist id="map-find">{nodes.filter(n => n.data.name).map(n => <option key={n.id} value={n.data.name}>{n.data.address}</option>)}</datalist>
        </form>
        {isAdmin && <button className="secondary" onClick={createMap}>Nuova mappa</button>}
        {isAdmin && mapId && <button className="danger" onClick={deleteMap}>Elimina mappa</button>}
        {isAdmin && available.length > 0 && (
          <select value="" onChange={e => e.target.value && addDevice(Number(e.target.value))} aria-label="Aggiungi dispositivo">
            <option value="">+ Aggiungi dispositivo…</option>
            {available.map(d => <option key={d.id} value={d.id}>{d.name} ({d.address})</option>)}
          </select>
        )}
        {isAdmin && otherMaps.length > 0 && (
          <select value="" onChange={e => e.target.value && addElement('submap', Number(e.target.value))} aria-label="Aggiungi sottomappa">
            <option value="">+ Sottomappa…</option>
            {otherMaps.map(m => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        )}
        {isAdmin && <button className="secondary" onClick={() => addElement('cloud')}>+ Nuvola</button>}
        {isAdmin && <button className="secondary" onClick={() => addElement('label')}>+ Etichetta</button>}
        {isAdmin && <span className="muted small">Trascina per spostare, collega i punti per creare un collegamento, Canc per rimuovere. Doppio clic su una sottomappa per aprirla.</span>}
        {error && <span className="error small" role="alert" onClick={() => setError('')}>{error}</span>}
      </div>
      {map && (
        <nav className="crumbs" aria-label="Livelli">
          {map.trail.map(t => <span key={t.id}><Link to={`/mappa/${t.id}`}>{t.name}</Link> ›</span>)}
          <b>{map.name}</b>
          {map.parents.length > 1 && <span className="muted small">
            · sta anche sotto {map.parents.filter(p => !map.trail.some(t => t.id === p.id)).map((p, i) => <span key={p.id}>{i > 0 && ', '}<Link to={`/mappa/${p.id}`}>{p.name}</Link></span>)}
          </span>}
          <span className="grow" />
          <Link className="small" to={`/percorso?da=m${map.id}`}>Vista percorso da questa mappa</Link>
        </nav>
      )}
      <div className="map-canvas">
        <ReactFlow
          nodes={nodes} edges={edges} nodeTypes={nodeTypes}
          onNodesChange={onNodesChange} onEdgesChange={onEdgesChange}
          onConnect={onConnect} onNodeDragStop={onNodeDragStop}
          onNodesDelete={onNodesDelete} onEdgesDelete={onEdgesDelete}
          onNodeDoubleClick={(_, n) => onNodeDoubleClick(n)}
          onNodeContextMenu={openMenu}
          onNodeMouseEnter={(e, n) => !menu && setHover({ node: n.data.src, x: e.clientX, y: e.clientY })}
          onNodeMouseLeave={() => setHover(null)}
          onNodeDragStart={() => setHover(null)}
          onMoveStart={() => setHover(null)}
          onEdgeClick={(_, e) => setSelectedLink((e.data as { link: MapLink }).link)}
          onPaneClick={() => { setSelectedLink(null); setMenu(null) }}
          nodesDraggable={isAdmin} nodesConnectable={isAdmin}
          deleteKeyCode={isAdmin ? ['Delete', 'Backspace'] : null}
          connectionMode={ConnectionMode.Loose}
          forceColorMode="dark" fitView proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls />
          <MiniMap pannable zoomable bgColor="#161c24" maskColor="rgba(15,20,25,0.6)" nodeColor={n => `var(--${(n.data as DeviceNodeData).status})`} />
        </ReactFlow>
        {hoverCard()}
        {menu && <ContextMenu x={menu.x} y={menu.y} items={menu.items} onClose={closeMenu} />}
        {selectedLink && map && isAdmin && (
          <LinkPanel map={map} link={selectedLink} onClose={() => setSelectedLink(null)} onSaved={() => { setSelectedLink(null); load() }} />
        )}
      </div>
    </div>
  )
}

// Pannello per scegliere da quale interfaccia leggere il traffico di un collegamento.
function LinkPanel({ map, link, onClose, onSaved }: { map: NetMap; link: MapLink; onClose: () => void; onSaved: () => void }) {
  const [options, setOptions] = useState<{ probe: number; device: string; ifaces: string[] }[]>([])
  const [choice, setChoice] = useState(link.probe_id && link.iface ? `${link.probe_id}|${link.iface}` : '')
  const [error, setError] = useState('')

  useEffect(() => {
    const devIds = map.nodes.filter(n => (n.id === link.node_a || n.id === link.node_b) && n.device_id != null).map(n => n.device_id as number)
    Promise.all(devIds.map(async id => {
      const { device, probes } = await api.device(id)
      return Promise.all(probes.filter(p => p.kind === 'routeros' || p.kind === 'snmp').map(async p => {
        const names = await api.metricNames(p.id)
        const ifaces = [...new Set(names.filter(n => n.startsWith('if.') && n.endsWith('.rx_bytes')).map(n => n.slice(3, -9)))]
        return { probe: p.id, device: device.name, ifaces }
      }))
    })).then(r => setOptions(r.flat())).catch(e => setError(e.message))
  }, [map, link])

  const save = async () => {
    try {
      await api.deleteLink(map.id, link.id)
      const [probe, iface] = choice.split('|')
      await api.addLink(map.id, { node_a: link.node_a, node_b: link.node_b, ...(choice ? { probe_id: Number(probe), iface } : {}) })
      onSaved()
    } catch (e) {
      setError((e as Error).message)
    }
  }

  return (
    <div className="side-panel card">
      <h3>Collegamento{link.kind && <span className="muted small"> · {link.kind}</span>}</h3>
      <label>Traffico da
        <select value={choice} onChange={e => setChoice(e.target.value)}>
          <option value="">Nessuno</option>
          {options.flatMap(o => o.ifaces.map(i => (
            <option key={`${o.probe}|${i}`} value={`${o.probe}|${i}`}>{o.device} · {i}</option>
          )))}
        </select>
      </label>
      {options.length === 0 && <p className="muted small">Serve una sonda RouterOS o SNMP su uno dei due dispositivi.</p>}
      {error && <p className="error small">{error}</p>}
      <div className="row">
        <button onClick={save}>Salva</button>
        <button className="secondary" onClick={onClose}>Chiudi</button>
      </div>
    </div>
  )
}
