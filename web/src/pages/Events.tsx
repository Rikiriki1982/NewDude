import { useEffect, useState } from 'react'
import { api, type NetEvent } from '../api'
import { useLive } from '../live'
import { EventList } from './DeviceDetail'

export default function Events() {
  const [events, setEvents] = useState<NetEvent[] | null>(null)
  const live = useLive()
  useEffect(() => { api.events().then(setEvents).catch(() => setEvents([])) }, [])

  // Unisce gli eventi arrivati in tempo reale a quelli caricati.
  const seen = new Set(events?.map(e => e.id))
  const all = [...live.events.filter(e => !seen.has(e.id)), ...(events ?? [])]

  return (
    <div className="page">
      <div className="page-head"><h1>Eventi</h1><span className="muted small">Ultimi 200 cambi di stato, aggiornati in tempo reale</span></div>
      {events === null ? <p className="muted">Caricamento…</p> : <EventList events={all} showDevice />}
    </div>
  )
}
