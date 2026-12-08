import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { ago, api, type Discovered } from '../api'
import { useIsAdmin } from '../App'

export default function Discovery() {
  const [items, setItems] = useState<Discovered[] | null>(null)
  const [error, setError] = useState('')
  const isAdmin = useIsAdmin()
  const navigate = useNavigate()

  const load = () => api.discovered().then(setItems).catch(e => setError(e.message))
  useEffect(() => {
    load()
    const t = window.setInterval(load, 15000)
    return () => window.clearInterval(t)
  }, [])

  const adopt = (mac: string) => api.adopt(mac).then(r => navigate(`/dispositivi/${r.id}`)).catch(e => setError(e.message))

  return (
    <div className="page">
      <div className="page-head">
        <h1>Scoperta</h1>
        <span className="muted small">Dispositivi MikroTik che si annunciano in rete (MNDP). Il poller deve stare nella stessa rete.</span>
      </div>
      {error && <p className="error">{error}</p>}
      {items === null ? <p className="muted">Caricamento…</p> : (
        <table>
          <thead><tr><th>Identità</th><th>Indirizzo</th><th>MAC</th><th>Modello</th><th>Versione</th><th>Interfaccia</th><th>Visto</th><th /></tr></thead>
          <tbody>
            {items.map(d => (
              <tr key={d.mac}>
                <td>{d.identity ?? '–'}</td>
                <td className="mono">{d.address ?? '–'}</td>
                <td className="mono">{d.mac}</td>
                <td>{d.board ?? '–'}</td>
                <td>{d.version ?? '–'}</td>
                <td>{d.interface ?? '–'}</td>
                <td>{ago(d.last_seen)}</td>
                <td>{d.known ? <span className="muted small">già monitorato</span>
                  : isAdmin && d.address && <button className="secondary" onClick={() => adopt(d.mac)}>Monitora</button>}</td>
              </tr>
            ))}
            {items.length === 0 && <tr><td colSpan={8} className="muted">Nessun dispositivo trovato finora.</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  )
}
