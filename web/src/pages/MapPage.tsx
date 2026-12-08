import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import {
  Background, ConnectionMode, Controls, Handle, MiniMap, Position, ReactFlow, ReactFlowProvider,
  useEdgesState, useNodesState, useReactFlow,
  type Connection, type Edge, type Node, type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { api, formatBps, statusLabel, type Device, type MapLink, type NetMap, type Status } from '../api'
import { useLive } from '../live'
import { useIsAdmin } from '../App'

type DeviceNodeData = { name: string; address: string; status: Status; deviceId: number }
type DeviceNode = Node<DeviceNodeData, 'device'>

function DeviceNodeView({ data, selected }: NodeProps<DeviceNode>) {
  return (
    <div className={`map-node ${data.status} ${selected ? 'selected' : ''}`} title={statusLabel[data.status]}>
      <Handle type="source" id="t" position={Position.Top} />
      <span className={`dot ${data.status}`} />
      <div>
        <div className="map-node-name">{data.name}</div>
        <div className="map-node-addr">{data.address}</div>
      </div>
      <Handle type="source" id="b" position={Position.Bottom} />
      <Handle type="source" id="l" position={Position.Left} />
      <Handle type="source" id="r" position={Position.Right} />
    </div>
  )
}

const nodeTypes = { device: DeviceNodeView }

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

  const [maps, setMaps] = useState<{ id: number; name: string; nodes: number }[] | null>(null)
  const [map, setMap] = useState<NetMap | null>(null)
  const [devices, setDevices] = useState<Device[]>([])
  const [nodes, setNodes, onNodesChange] = useNodesState<DeviceNode>([])
  const [edges, setEdges, onEdgesChange] = useEdgesState<Edge>([])
  const [selectedLink, setSelectedLink] = useState<MapLink | null>(null)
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
  useEffect(() => {
    if (!map) return
    setNodes(prev => {
      const old = new Map(prev.map(n => [n.id, n]))
      return map.nodes.map(n => {
        const o = old.get(String(n.id))
        return {
          id: String(n.id), type: 'device',
          position: o ? o.position : { x: n.x, y: n.y },
          selected: o?.selected,
          data: { name: n.name, address: n.address, status: n.status, deviceId: n.device_id },
        }
      })
    })
  }, [map, setNodes])

  // Stato in tempo reale dal WebSocket.
  useEffect(() => {
    setNodes(ns => ns.map(n => {
      const s = status[n.data.deviceId]
      return s && s !== n.data.status ? { ...n, data: { ...n.data, status: s } } : n
    }))
  }, [status, setNodes])

  const nodeStatus = useMemo(() => new Map(nodes.map(n => [n.id, n.data.status])), [nodes])
  const nodePos = useMemo(() => new Map(nodes.map(n => [n.id, n.position])), [nodes])

  useEffect(() => {
    if (!map) return
    setEdges(map.links.map(l => {
      const a = nodeStatus.get(String(l.node_a)), b = nodeStatus.get(String(l.node_b))
      const st = a === 'down' || b === 'down' ? 'down' : a === 'up' && b === 'up' ? 'up' : 'unknown'
      const label = l.rx_bps != null || l.tx_bps != null ? `↓ ${formatBps(l.rx_bps)}  ↑ ${formatBps(l.tx_bps)}` : undefined
      // Collega i lati dei due nodi che si guardano.
      const pa = nodePos.get(String(l.node_a)), pb = nodePos.get(String(l.node_b))
      let sh = 'b', th = 't'
      if (pa && pb) {
        const dx = pb.x - pa.x, dy = pb.y - pa.y
        if (Math.abs(dy) >= Math.abs(dx) * 0.6) { sh = dy > 0 ? 'b' : 't'; th = dy > 0 ? 't' : 'b' }
        else { sh = dx > 0 ? 'r' : 'l'; th = dx > 0 ? 'l' : 'r' }
      }
      return {
        id: String(l.id), source: String(l.node_a), target: String(l.node_b), sourceHandle: sh, targetHandle: th,
        label, className: `link ${st}`, data: { link: l },
        labelBgPadding: [6, 3] as [number, number], labelBgBorderRadius: 4,
      }
    }))
  }, [map, nodeStatus, nodePos, setEdges])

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

  const onMapDevices = new Set(map?.nodes.map(n => n.device_id))
  const available = devices.filter(d => !onMapDevices.has(d.id))

  const addDevice = (deviceId: number) => {
    if (!mapId) return
    const el = document.querySelector('.map-canvas')!.getBoundingClientRect()
    const p = flow.screenToFlowPosition({ x: el.left + el.width / 2, y: el.top + el.height / 2 })
    api.addNode(mapId, deviceId, Math.round(p.x), Math.round(p.y)).then(load).catch(e => setError(e.message))
  }

  const createMap = () => {
    const name = window.prompt('Nome della nuova mappa', 'Rete principale')
    if (name) api.createMap(name).then(r => { setMaps(null); navigate(`/mappa/${r.id}`) }).catch(e => setError(e.message))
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
        {isAdmin && <button className="secondary" onClick={createMap}>Nuova mappa</button>}
        {isAdmin && available.length > 0 && (
          <select value="" onChange={e => e.target.value && addDevice(Number(e.target.value))} aria-label="Aggiungi dispositivo">
            <option value="">+ Aggiungi dispositivo…</option>
            {available.map(d => <option key={d.id} value={d.id}>{d.name} ({d.address})</option>)}
          </select>
        )}
        {isAdmin && <span className="muted small">Trascina per spostare, collega i punti per creare un collegamento, Canc per rimuovere.</span>}
        {error && <span className="error small" role="alert" onClick={() => setError('')}>{error}</span>}
      </div>
      <div className="map-canvas">
        <ReactFlow
          nodes={nodes} edges={edges} nodeTypes={nodeTypes}
          onNodesChange={onNodesChange} onEdgesChange={onEdgesChange}
          onConnect={onConnect} onNodeDragStop={onNodeDragStop}
          onNodesDelete={onNodesDelete} onEdgesDelete={onEdgesDelete}
          onNodeDoubleClick={(_, n) => navigate(`/dispositivi/${n.data.deviceId}`)}
          onEdgeClick={(_, e) => setSelectedLink((e.data as { link: MapLink }).link)}
          onPaneClick={() => setSelectedLink(null)}
          nodesDraggable={isAdmin} nodesConnectable={isAdmin}
          deleteKeyCode={isAdmin ? ['Delete', 'Backspace'] : null}
          connectionMode={ConnectionMode.Loose}
          forceColorMode="dark" fitView proOptions={{ hideAttribution: true }}
        >
          <Background />
          <Controls />
          <MiniMap pannable zoomable bgColor="#161c24" maskColor="rgba(15,20,25,0.6)" nodeColor={n => `var(--${(n.data as DeviceNodeData).status})`} />
        </ReactFlow>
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
    const devIds = map.nodes.filter(n => n.id === link.node_a || n.id === link.node_b).map(n => n.device_id)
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
      <h3>Collegamento</h3>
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
