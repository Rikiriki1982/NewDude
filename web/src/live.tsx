// Collegamento WebSocket: stato dei dispositivi ed eventi in tempo reale.
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import type { NetEvent, Status } from './api'

interface Live {
  status: Record<number, Status>
  events: NetEvent[] // nuovi eventi ricevuti da quando la pagina è aperta
  connected: boolean
}

const LiveContext = createContext<Live>({ status: {}, events: [], connected: false })

export function LiveProvider({ children }: { children: ReactNode }) {
  const [live, setLive] = useState<Live>({ status: {}, events: [], connected: false })

  useEffect(() => {
    let ws: WebSocket | null = null
    let retry: number | undefined
    let closed = false
    const connect = () => {
      const proto = location.protocol === 'https:' ? 'wss' : 'ws'
      ws = new WebSocket(`${proto}://${location.host}/api/live`)
      ws.onopen = () => setLive(l => ({ ...l, connected: true }))
      ws.onmessage = msg => {
        const data = JSON.parse(msg.data) as { status: Record<string, Status>; events: NetEvent[] }
        setLive(l => ({
          connected: true,
          status: Object.fromEntries(Object.entries(data.status).map(([k, v]) => [Number(k), v])),
          events: [...data.events.slice().reverse(), ...l.events].slice(0, 200),
        }))
      }
      ws.onclose = () => {
        setLive(l => ({ ...l, connected: false }))
        if (!closed) retry = window.setTimeout(connect, 3000)
      }
    }
    connect()
    return () => { closed = true; window.clearTimeout(retry); ws?.close() }
  }, [])

  return <LiveContext.Provider value={live}>{children}</LiveContext.Provider>
}

export const useLive = () => useContext(LiveContext)
