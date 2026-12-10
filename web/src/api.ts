// Client minimo per l'API del server Go.

export type Status = 'up' | 'down' | 'unreachable' | 'unknown'

export interface User { id: number; email: string; role: 'admin' | 'viewer' }

export interface Device {
  id: number; name: string; address: string; kind: string
  mac: string | null; model: string | null; os_version: string | null
  api_user: string | null; api_scheme: string; api_port: number | null
  has_api_pass: boolean; has_snmp: boolean; status: Status; muted_until: string | null
  down_since: string | null; archived_at: string | null; maps?: MapRef[] | null
  uisp?: UispInfo | null
}
// Riepilogo letto da UISP a ogni sincronizzazione (solo lettura).
export interface UispInfo {
  status: string; label: string; pending: boolean; type?: string; role?: string; mode?: string
  site?: string; ap?: string; ssid?: string; uptime_s?: number; signal_dbm?: number; synced_at: string
}
export interface MapSummary {
  id: number; name: string; nodes: number; devices: number; up: number; down: number
  origin: 'manual' | 'dude' | 'uisp'
}
export interface DismissedMap { integration_id: number; integration_name: string; key: string; name: string; at: string }

export interface Channel {
  id: number; kind: 'email' | 'telegram'; name: string; enabled: boolean
  config: Record<string, string>; secrets_set: string[]
}
export interface NotifySettings { delay_s: number; recovery: boolean }
export interface Integration {
  id: number; kind: 'uisp'; name: string; url: string; insecure_tls: boolean; has_token: boolean
  enabled: boolean; last_sync: string | null; last_error: string | null; devices: number
}
export interface SyncReply { id?: number; sync: { total: number; added: number; updated: number; maps?: number; links?: number; linked?: number; pending?: number; offline?: number }; error?: string }
export interface ImportRow {
  line: number; name: string; address: string; kind: string; api_user: string
  has_pass: boolean; has_snmp: boolean; result: 'nuovo' | 'creato' | 'duplicato' | 'errore'; error?: string; id?: number
}
export interface ImportReply { rows: ImportRow[]; counts: Record<string, number>; dry_run: boolean }
export interface UserRow extends User { created_at: string }

export interface Probe {
  id: number; kind: string; port: number | null; interval_s: number; timeout_ms: number
  enabled: boolean; status: Status; message: string | null
  checked_at: string | null; changed_at: string | null
}

export type NodeKind = 'device' | 'submap' | 'cloud' | 'label' | 'point'
export interface MapNode {
  id: number; kind: NodeKind; device_id: number | null; target_map_id: number | null
  name: string; label: string | null; address: string; device_kind: string; model?: string; role?: string; status: Status
  up: number; down: number; total: number; x: number; y: number
  info?: string; metrics?: Metrics; maps?: MapRef[]; health?: Health; down_since?: string | null
}
export interface LinkType { id: number; key: string | null; name: string; color: string; style: 'solid' | 'dashed' | 'dotted'; width: number; links: number }
export interface MapLink {
  id: number; node_a: number; node_b: number; kind: string | null; type_id: number | null; label: string | null
  probe_id: number | null; iface: string | null; rx_bps: number | null; tx_bps: number | null
  cap_bps: number | null; traffic_of: string | null
}

export interface DudeDevRow { name: string; address: string; kind: string; result: string; existing?: string; map?: string }
export interface DudeMapRow { name: string; imported: boolean; devices: number; submaps: number; clouds: number; labels: number; links: number }
export interface DudePlan {
  token: string; devices: DudeDevRow[]; maps: DudeMapRow[]
  counts: Record<string, number>; skipped: Record<string, number>
}
export interface NetMap { id: number; name: string; nodes: MapNode[]; links: MapLink[]; parents: MapRef[]; trail: MapRef[] }

export interface MapRef { id: number; name: string }
export type Metrics = Partial<Record<'cpu.load_pct' | 'mem.used_pct' | 'uptime_s' | 'temperature_c' | 'wireless.signal_dbm'
  | 'wireless.clients' | 'ppp.active' | 'dhcp.leases' | 'wireless.ccq_pct' | 'wireless.tx_rate_bps' | 'wireless.rx_rate_bps'
  | 'wireless.capacity_down_bps' | 'wireless.capacity_up_bps', number>>
export interface Health {
  total: number; up: number; down: number; unreachable: number; aps: number; clients: number
  max_cpu: number | null; max_cpu_name?: string; max_mem: number | null
}
export interface Dependency {
  parent_id: number | null; parent_name: string | null; parent_manual: boolean
  below: number; below_down: number; path: string[] | null
}
export interface DiffLink { a: string; a_id: number; b: string; b_id: number; iface?: string }
export interface SpofItem { device_id: number; name: string; address: string; status: Status; devices: number; clients: number }
export interface TopologyDiff {
  devices_with_data: number; devices: number
  confirmed: DiffLink[]; unconfirmed: DiffLink[]; missing: DiffLink[]
  unknown: { seen_by: string; seen_by_id: number; iface: string; identity: string; address: string; mac: string; platform: string; board: string }[]
}
export interface DevicePreview {
  id: number; name: string; address: string; kind: string; status: Status
  info: string; metrics: Metrics; maps: MapRef[]; down_since?: string | null
  dependency: Dependency; series: Partial<Record<'cpu.load_pct' | 'mem.used_pct' | 'wireless.clients', [number, number][]>>
}
export interface TopoNode {
  id: string; kind: 'device' | 'site' | 'cloud' | 'junction'; device_id?: number; map_id?: number
  name: string; address?: string; device_kind?: string; model?: string; role?: string; status: Status; clients?: number | null
  metrics?: Metrics; health?: Health
}
export interface Topology { nodes: TopoNode[]; edges: { a: string; b: string; kind: string | null; hub?: boolean }[] }

export interface NetEvent {
  id: number; device_id: number; device_name: string; probe_kind: string
  old_status: Status; new_status: Status; message: string | null; at: string
}

export interface Discovered {
  mac: string; address: string | null; identity: string | null; platform: string | null
  version: string | null; board: string | null; interface: string | null
  source: string; last_seen: string; known: boolean
}

export interface Series { name: string; unit: string; step: number; points: { t: number; v: number | null }[] }

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message) }
}

async function call<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch('/api' + path, {
    method,
    credentials: 'same-origin',
    headers: body !== undefined ? { 'Content-Type': 'application/json' } : undefined,
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  if (res.status === 204) return undefined as T
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    if (res.status === 401 && path !== '/login') window.dispatchEvent(new Event('nd:logout'))
    throw new ApiError(res.status, data.error ?? `Errore ${res.status}`)
  }
  return data as T
}

export const api = {
  login: (email: string, password: string) => call<User>('POST', '/login', { email, password }),
  logout: () => call<void>('POST', '/logout'),
  me: () => call<User>('GET', '/me'),

  devices: () => call<Device[]>('GET', '/devices'),
  archivedDevices: () => call<Device[]>('GET', '/devices?archived=1'),
  bulkDevices: (ids: number[], action: 'archive' | 'restore' | 'delete') =>
    call<{ changed: number }>('POST', '/devices/bulk', { ids, action }),
  device: (id: number) => call<{ device: Device; probes: Probe[] }>('GET', `/devices/${id}`),
  devicePreview: (id: number) => call<DevicePreview>('GET', `/devices/${id}/preview`),
  topology: () => call<Topology>('GET', '/topology'),
  topologyDiff: () => call<TopologyDiff>('GET', '/topology/diff'),
  topologySpof: () => call<{ root: number; items: SpofItem[] }>('GET', '/topology/spof'),
  getRoot: () => call<{ device_id: number; name: string; with_parent: number }>('GET', '/topology/root'),
  setRoot: (device_id: number) => call<{ device_id: number; name: string; with_parent: number }>('PUT', '/topology/root', { device_id }),
  setParent: (id: number, parent_id: number | null, auto = false) => call<void>('PUT', `/devices/${id}/parent`, { parent_id, auto }),
  createDevice: (d: Record<string, unknown>) => call<{ id: number }>('POST', '/devices', d),
  importDevices: (d: Record<string, unknown>) => call<ImportReply>('POST', '/devices/import', d),
  updateDevice: (id: number, d: Record<string, unknown>) => call<void>('PUT', `/devices/${id}`, d),
  deleteDevice: (id: number) => call<void>('DELETE', `/devices/${id}`),
  createProbe: (deviceId: number, p: Record<string, unknown>) => call<{ id: number }>('POST', `/devices/${deviceId}/probes`, p),
  deleteProbe: (id: number) => call<void>('DELETE', `/probes/${id}`),

  events: (device?: number) => call<NetEvent[]>('GET', '/events' + (device ? `?device=${device}` : '')),
  metricNames: (probe: number) => call<string[]>('GET', `/probes/${probe}/metric-names`),
  metrics: (probe: number, name: string, range: number) =>
    call<Series>('GET', `/metrics?probe=${probe}&name=${encodeURIComponent(name)}&range=${range}`),

  discovered: () => call<Discovered[]>('GET', '/discovered'),
  adopt: (mac: string) => call<{ id: number }>('POST', `/discovered/${encodeURIComponent(mac)}/adopt`),

  muteDevice: (id: number, minutes: number) => call<void>('PUT', `/devices/${id}/mute`, { minutes }),

  channels: () => call<Channel[]>('GET', '/channels'),
  createChannel: (c: { kind: string; name: string; config: Record<string, string> }) => call<{ id: number }>('POST', '/channels', c),
  updateChannel: (id: number, c: { name: string; enabled: boolean; config: Record<string, string> }) => call<void>('PUT', `/channels/${id}`, c),
  deleteChannel: (id: number) => call<void>('DELETE', `/channels/${id}`),
  testChannel: (id: number) => call<{ ok: boolean; error?: string }>('POST', `/channels/${id}/test`),
  notifySettings: () => call<NotifySettings>('GET', '/settings/notify'),
  saveNotifySettings: (s: NotifySettings) => call<void>('PUT', '/settings/notify', s),

  integrations: () => call<Integration[]>('GET', '/integrations'),
  saveIntegration: (id: number | null, i: { name: string; url: string; token: string; insecure_tls: boolean; enabled: boolean }) =>
    call<SyncReply>(id ? 'PUT' : 'POST', id ? `/integrations/${id}` : '/integrations', i),
  syncIntegration: (id: number) => call<SyncReply>('POST', `/integrations/${id}/sync`),
  deleteIntegration: (id: number) => call<void>('DELETE', `/integrations/${id}`),

  users: () => call<UserRow[]>('GET', '/users'),
  createUser: (u: { email: string; password: string; role: string }) => call<{ id: number }>('POST', '/users', u),
  updateUser: (id: number, u: { role: string; password?: string }) => call<void>('PUT', `/users/${id}`, u),
  deleteUser: (id: number) => call<void>('DELETE', `/users/${id}`),
  changePassword: (old_password: string, new_password: string) => call<void>('PUT', '/me/password', { old_password, new_password }),

  maps: () => call<MapSummary[]>('GET', '/maps'),
  deleteMaps: (ids: number[]) => call<{ deleted: number }>('POST', '/maps/delete', { ids }),
  dismissedMaps: () => call<DismissedMap[]>('GET', '/maps/dismissed'),
  restoreDismissedMap: (integration_id: number, key: string) => call<void>('POST', '/maps/dismissed/restore', { integration_id, key }),
  map: (id: number) => call<NetMap>('GET', `/maps/${id}`),
  createMap: (name: string) => call<{ id: number }>('POST', '/maps', { name }),
  deleteMap: (id: number) => call<void>('DELETE', `/maps/${id}`),
  addNode: (map: number, device_id: number, x: number, y: number) => call<{ id: number }>('POST', `/maps/${map}/nodes`, { device_id, x, y }),
  addElement: (map: number, n: { kind: NodeKind; target_map_id?: number; label?: string; x: number; y: number }) =>
    call<{ id: number }>('POST', `/maps/${map}/nodes`, n),
  moveNode: (map: number, node: number, x: number, y: number, label?: string) =>
    call<void>('PUT', `/maps/${map}/nodes/${node}`, { x, y, ...(label !== undefined ? { label } : {}) }),
  deleteNode: (map: number, node: number) => call<void>('DELETE', `/maps/${map}/nodes/${node}`),
  addLink: (map: number, l: { node_a: number; node_b: number; probe_id?: number; iface?: string; type_id?: number | null; label?: string }) => call<{ id: number }>('POST', `/maps/${map}/links`, l),
  updateLink: (map: number, link: number, l: { type_id: number | null; label: string; probe_id: number | null; iface: string | null }) =>
    call<void>('PUT', `/maps/${map}/links/${link}`, l),
  linkTypes: () => call<LinkType[]>('GET', '/link-types'),
  saveLinkType: (id: number | null, t: { name: string; color: string; style: string; width: number }) =>
    call<{ id: number } | void>(id ? 'PUT' : 'POST', id ? `/link-types/${id}` : '/link-types', t),
  deleteLinkType: (id: number) => call<void>('DELETE', `/link-types/${id}`),
  deleteLink: (map: number, link: number) => call<void>('DELETE', `/maps/${map}/links/${link}`),

  // Importazione da The Dude: il file viaggia così com'è, senza JSON.
  uploadDude: async (file: File): Promise<DudePlan> => {
    const res = await fetch('/api/import/dude', {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/octet-stream' }, body: file,
    })
    const data = await res.json().catch(() => ({}))
    if (!res.ok) {
      if (res.status === 401) window.dispatchEvent(new Event('nd:logout'))
      throw new ApiError(res.status, data.error ?? `Errore ${res.status}`)
    }
    return data as DudePlan
  },
  applyDude: (token: string, o: { api_user: string; api_pass: string; api_scheme: string; snmp_community: string }) =>
    call<{ counts: Record<string, number> }>('POST', `/import/dude/${token}`, o),
  cancelDude: (token: string) => call<void>('DELETE', `/import/dude/${token}`),
}

export const kindLabel: Record<string, string> = { mikrotik: 'MikroTik', generic: 'Generico', uisp: 'Ubiquiti (UISP)' }

export const statusLabel: Record<Status, string> = { up: 'Attivo', down: 'Giù', unreachable: 'Irraggiungibile', unknown: 'Sconosciuto' }

export function formatBps(v: number | null | undefined): string {
  if (v == null) return '–'
  const u = ['bps', 'kbps', 'Mbps', 'Gbps']
  let i = 0
  while (v >= 1000 && i < u.length - 1) { v /= 1000; i++ }
  return `${v.toFixed(v < 10 && i > 0 ? 1 : 0)} ${u[i]}`
}

export function ago(iso: string | null): string {
  if (!iso) return 'mai'
  const s = Math.round((Date.now() - new Date(iso).getTime()) / 1000)
  if (s < 60) return `${s} s fa`
  if (s < 3600) return `${Math.round(s / 60)} min fa`
  if (s < 86400) return `${Math.round(s / 3600)} h fa`
  return new Date(iso).toLocaleString('it-IT')
}

// Da quanto tempo: "3 min", "5 h 20 min", "2 g 4 h".
export function since(iso: string | null | undefined): string | null {
  if (!iso) return null
  const s = Math.max(0, Math.round((Date.now() - new Date(iso).getTime()) / 1000))
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  if (d > 0) return `${d} g ${h} h`
  if (h > 0) return `${h} h ${m} min`
  if (m > 0) return `${m} min`
  return 'meno di un minuto'
}

export function fmtDate(iso: string | null | undefined): string {
  return iso ? new Date(iso).toLocaleString('it-IT', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' }) : '–'
}

export const originLabel: Record<string, string> = { manual: 'Creata a mano', dude: 'Importata da The Dude', uisp: 'Automatica UISP' }

export const lineStyleLabel: Record<string, string> = { solid: 'Linea continua', dashed: 'Tratteggiata', dotted: 'Puntinata' }

// Tratteggio SVG per lo stile di una tratta.
export function dashOf(style: string | undefined, width = 2): string | undefined {
  if (style === 'dashed') return `${width * 4} ${width * 2.5}`
  if (style === 'dotted') return `${Math.max(1, width / 2)} ${width * 2.5}`
  return undefined
}
