import { createContext, useContext, useEffect, useState } from 'react'
import { NavLink, Navigate, Route, Routes } from 'react-router-dom'
import { api, type User } from './api'
import { LiveProvider, useLive } from './live'
import Login from './pages/Login'
import MapPage from './pages/MapPage'
import Maps from './pages/Maps'
import PathPage from './pages/PathPage'
import Devices from './pages/Devices'
import DeviceDetail from './pages/DeviceDetail'
import Events from './pages/Events'
import Discovery from './pages/Discovery'
import Settings from './pages/Settings'

const UserContext = createContext<User | null>(null)
export const useUser = () => useContext(UserContext)!
export const useIsAdmin = () => useUser().role === 'admin'

export default function App() {
  const [user, setUser] = useState<User | null | undefined>(undefined)

  useEffect(() => {
    api.me().then(setUser).catch(() => setUser(null))
    const onLogout = () => setUser(null)
    window.addEventListener('nd:logout', onLogout)
    return () => window.removeEventListener('nd:logout', onLogout)
  }, [])

  if (user === undefined) return null
  if (user === null) return <Login onLogin={setUser} />

  return (
    <UserContext.Provider value={user}>
      <LiveProvider>
        <div className="shell">
          <Sidebar onLogout={() => api.logout().finally(() => setUser(null))} />
          <main className="content">
            <Routes>
              <Route path="/" element={<Navigate to="/mappa" replace />} />
              <Route path="/mappa" element={<MapPage />} />
              <Route path="/mappa/:id" element={<MapPage />} />
              <Route path="/mappe" element={<Maps />} />
              <Route path="/percorso" element={<PathPage />} />
              <Route path="/dispositivi" element={<Devices />} />
              <Route path="/dispositivi/:id" element={<DeviceDetail />} />
              <Route path="/eventi" element={<Events />} />
              <Route path="/scoperta" element={<Discovery />} />
              <Route path="/impostazioni" element={<Settings />} />
              <Route path="*" element={<p className="muted">Pagina non trovata.</p>} />
            </Routes>
          </main>
        </div>
      </LiveProvider>
    </UserContext.Provider>
  )
}

function Sidebar({ onLogout }: { onLogout: () => void }) {
  const user = useUser()
  const { status, connected } = useLive()
  const down = Object.values(status).filter(s => s === 'down').length
  return (
    <nav className="sidebar">
      <div className="brand"><img src="/favicon.svg" alt="" width="22" height="22" />NewDude</div>
      <NavLink to="/mappa">Mappa</NavLink>
      <NavLink to="/mappe" end>Tutte le mappe</NavLink>
      <NavLink to="/percorso">Percorso</NavLink>
      <NavLink to="/dispositivi">
        Dispositivi {down > 0 && <span className="badge down">{down} giù</span>}
      </NavLink>
      <NavLink to="/eventi">Eventi</NavLink>
      <NavLink to="/scoperta">Scoperta</NavLink>
      <NavLink to="/impostazioni">Impostazioni</NavLink>
      <div className="sidebar-foot">
        <span className={'dot ' + (connected ? 'up' : 'unknown')} title={connected ? 'Aggiornamenti in tempo reale attivi' : 'Riconnessione…'} />
        <span className="muted small">{user.email}</span>
        <button className="link" onClick={onLogout}>Esci</button>
      </div>
    </nav>
  )
}
