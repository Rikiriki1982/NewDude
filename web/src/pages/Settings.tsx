import { useEffect, useState, type FormEvent } from 'react'
import { ago, api, type Channel, type Integration, type NotifySettings, type SyncReply, type UserRow } from '../api'
import { useIsAdmin, useUser } from '../App'
import ImportDude from './ImportDude'

export default function Settings() {
  const isAdmin = useIsAdmin()
  return (
    <div className="page">
      <div className="page-head"><h1>Impostazioni</h1></div>
      {isAdmin && <Notifications />}
      {isAdmin && <Integrations />}
      {isAdmin && <ImportDude />}
      {isAdmin && <Users />}
      <OwnPassword />
    </div>
  )
}

// ---------- Notifiche ----------

const delays = [
  { s: 0, l: 'subito' }, { s: 60, l: 'dopo 1 minuto' }, { s: 180, l: 'dopo 3 minuti' },
  { s: 300, l: 'dopo 5 minuti' }, { s: 900, l: 'dopo 15 minuti' },
]

function Notifications() {
  const [channels, setChannels] = useState<Channel[] | null>(null)
  const [settings, setSettings] = useState<NotifySettings | null>(null)
  const [editing, setEditing] = useState<Channel | 'new' | null>(null)
  const [results, setResults] = useState<Record<number, string>>({})
  const [error, setError] = useState('')

  const load = () => {
    api.channels().then(setChannels).catch(e => setError(e.message))
    api.notifySettings().then(setSettings).catch(e => setError(e.message))
  }
  useEffect(load, [])

  const saveSettings = (s: NotifySettings) => {
    setSettings(s)
    api.saveNotifySettings(s).catch(e => setError(e.message))
  }

  const test = async (c: Channel) => {
    setResults(r => ({ ...r, [c.id]: 'Invio in corso…' }))
    try {
      const r = await api.testChannel(c.id)
      setResults(x => ({ ...x, [c.id]: r.ok ? 'Messaggio di prova inviato' : `Errore: ${r.error}` }))
    } catch (e) {
      setResults(x => ({ ...x, [c.id]: `Errore: ${(e as Error).message}` }))
    }
  }

  const remove = async (c: Channel) => {
    if (!window.confirm(`Eliminare il canale ${c.name}?`)) return
    await api.deleteChannel(c.id).catch(e => setError(e.message))
    load()
  }

  return (
    <section className="card stack">
      <h2>Notifiche</h2>
      {settings && (
        <div className="row">
          <label className="inline">Avvisa quando un dispositivo va giù
            <select value={settings.delay_s} onChange={e => saveSettings({ ...settings, delay_s: Number(e.target.value) })}>
              {delays.map(d => <option key={d.s} value={d.s}>{d.l}</option>)}
            </select>
          </label>
          <label className="check">
            <input type="checkbox" checked={settings.recovery} onChange={e => saveSettings({ ...settings, recovery: e.target.checked })} />
            Avvisa anche quando torna su
          </label>
        </div>
      )}
      <p className="muted small">Il ritardo evita gli avvisi per brevi interruzioni. Se cadono più di 5 dispositivi insieme arriva un solo messaggio di riepilogo. Puoi silenziare un singolo dispositivo dalla sua scheda.</p>
      {error && <p className="error">{error}</p>}
      <table>
        <thead><tr><th>Canale</th><th>Tipo</th><th>Destinazione</th><th>Stato</th><th /></tr></thead>
        <tbody>
          {channels?.map(c => (
            <tr key={c.id}>
              <td>{c.name}</td>
              <td>{c.kind === 'email' ? 'Email' : 'Telegram'}</td>
              <td className="small">{c.kind === 'email' ? c.config.to : `chat ${c.config.chat_id ?? ''}`}</td>
              <td>{c.enabled ? 'Attivo' : <span className="muted">Disattivato</span>}</td>
              <td><div className="row">
                <button className="link" onClick={() => test(c)}>Prova</button>
                <button className="link" onClick={() => setEditing(c)}>Modifica</button>
                <button className="link" onClick={() => remove(c)}>Elimina</button>
                {results[c.id] && <span className={'small ' + (results[c.id].startsWith('Errore') ? 'error' : 'muted')}>{results[c.id]}</span>}
              </div></td>
            </tr>
          ))}
          {channels?.length === 0 && <tr><td colSpan={5} className="muted">Nessun canale: senza canali non parte nessun avviso.</td></tr>}
        </tbody>
      </table>
      {editing ? <ChannelForm channel={editing === 'new' ? undefined : editing} onDone={() => { setEditing(null); load() }} />
        : <div><button className="secondary" onClick={() => setEditing('new')}>Aggiungi canale</button></div>}
    </section>
  )
}

function ChannelForm({ channel, onDone }: { channel?: Channel; onDone: () => void }) {
  const [kind, setKind] = useState<'email' | 'telegram'>(channel?.kind ?? 'telegram')
  const [name, setName] = useState(channel?.name ?? '')
  const [enabled, setEnabled] = useState(channel?.enabled ?? true)
  const [cfg, setCfg] = useState<Record<string, string>>({ security: 'starttls', ...(channel?.config ?? {}) })
  const [error, setError] = useState('')
  const set = (k: string) => (e: { target: { value: string } }) => setCfg({ ...cfg, [k]: e.target.value })
  const secret = (k: string) => channel?.secrets_set.includes(k) ? 'invariato' : ''

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      if (channel) await api.updateChannel(channel.id, { name, enabled, config: cfg })
      else await api.createChannel({ kind, name, config: cfg })
      onDone()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <form className="form-grid sub-card" onSubmit={submit}>
      {!channel && <label>Tipo
        <select value={kind} onChange={e => setKind(e.target.value as 'email' | 'telegram')}>
          <option value="telegram">Telegram</option>
          <option value="email">Email</option>
        </select>
      </label>}
      <label>Nome<input value={name} onChange={e => setName(e.target.value)} placeholder="es. Reperibilità NOC" required /></label>
      {kind === 'telegram' ? <>
        <label>Token del bot<input type="password" value={cfg.bot_token ?? ''} onChange={set('bot_token')} placeholder={secret('bot_token')} autoComplete="off" required={!secret('bot_token')} /></label>
        <label>Chat ID<input value={cfg.chat_id ?? ''} onChange={set('chat_id')} placeholder="es. -1001234567890" required /></label>
        <p className="muted small span">Crea un bot con @BotFather, aggiungilo al gruppo, poi usa l'ID della chat del gruppo.</p>
      </> : <>
        <label>Server SMTP<input value={cfg.host ?? ''} onChange={set('host')} placeholder="smtp.esempio.it" required /></label>
        <label>Sicurezza
          <select value={cfg.security ?? 'starttls'} onChange={set('security')}>
            <option value="starttls">STARTTLS (porta 587)</option>
            <option value="tls">TLS (porta 465)</option>
            <option value="none">Nessuna (porta 25)</option>
          </select>
        </label>
        <label>Porta<input inputMode="numeric" value={cfg.port ?? ''} onChange={set('port')} placeholder="predefinita" /></label>
        <label>Utente<input value={cfg.username ?? ''} onChange={set('username')} autoComplete="off" /></label>
        <label>Password<input type="password" value={cfg.password ?? ''} onChange={set('password')} placeholder={secret('password')} autoComplete="new-password" /></label>
        <label>Mittente<input type="email" value={cfg.from ?? ''} onChange={set('from')} placeholder="newdude@esempio.it" required /></label>
        <label className="span">Destinatari, separati da virgola<input value={cfg.to ?? ''} onChange={set('to')} placeholder="noc@esempio.it, tecnico@esempio.it" required /></label>
      </>}
      {channel && <label className="check span"><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} /> Canale attivo</label>}
      {error && <p className="error span">{error}</p>}
      <div className="row span">
        <button type="submit">Salva</button>
        <button type="button" className="secondary" onClick={onDone}>Annulla</button>
      </div>
    </form>
  )
}

// ---------- Utenti ----------

function Users() {
  const me = useUser()
  const [users, setUsers] = useState<UserRow[] | null>(null)
  const [error, setError] = useState('')
  const [form, setForm] = useState({ email: '', password: '', role: 'viewer' })

  const load = () => api.users().then(setUsers).catch(e => setError(e.message))
  useEffect(() => { load() }, [])

  const add = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    try {
      await api.createUser(form)
      setForm({ email: '', password: '', role: 'viewer' })
      load()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  const act = (p: Promise<void>) => p.then(() => { setError(''); load() }).catch(e => setError(e.message))

  const resetPassword = (u: UserRow) => {
    const pw = window.prompt(`Nuova password per ${u.email} (almeno 8 caratteri)`)
    if (pw) act(api.updateUser(u.id, { role: u.role, password: pw }))
  }

  return (
    <section className="card stack">
      <h2>Utenti</h2>
      <p className="muted small">Gli amministratori possono modificare tutto. Gli utenti in sola lettura vedono mappa, dispositivi ed eventi.</p>
      <table>
        <thead><tr><th>Email</th><th>Ruolo</th><th>Creato</th><th /></tr></thead>
        <tbody>
          {users?.map(u => (
            <tr key={u.id}>
              <td>{u.email}{u.id === me.id && <span className="muted small"> (tu)</span>}</td>
              <td>
                <select value={u.role} onChange={e => act(api.updateUser(u.id, { role: e.target.value }))} aria-label={`Ruolo di ${u.email}`}>
                  <option value="admin">Amministratore</option>
                  <option value="viewer">Sola lettura</option>
                </select>
              </td>
              <td>{new Date(u.created_at).toLocaleDateString('it-IT')}</td>
              <td><div className="row">
                <button className="link" onClick={() => resetPassword(u)}>Reimposta password</button>
                {u.id !== me.id && <button className="link" onClick={() => window.confirm(`Eliminare ${u.email}?`) && act(api.deleteUser(u.id))}>Elimina</button>}
              </div></td>
            </tr>
          ))}
        </tbody>
      </table>
      {error && <p className="error">{error}</p>}
      <form className="row" onSubmit={add}>
        <input type="email" placeholder="Email" value={form.email} onChange={e => setForm({ ...form, email: e.target.value })} required aria-label="Email" />
        <input type="password" placeholder="Password (min. 8)" value={form.password} onChange={e => setForm({ ...form, password: e.target.value })} required minLength={8} autoComplete="new-password" aria-label="Password" />
        <select value={form.role} onChange={e => setForm({ ...form, role: e.target.value })} aria-label="Ruolo">
          <option value="viewer">Sola lettura</option>
          <option value="admin">Amministratore</option>
        </select>
        <button type="submit" className="secondary">Aggiungi utente</button>
      </form>
    </section>
  )
}

function OwnPassword() {
  const [old, setOld] = useState('')
  const [pw, setPw] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    try {
      await api.changePassword(old, pw)
      setOld(''); setPw('')
      setMsg({ ok: true, text: 'Password cambiata. Le altre sessioni sono state chiuse.' })
    } catch (err) {
      setMsg({ ok: false, text: (err as Error).message })
    }
  }
  return (
    <section className="card stack">
      <h2>La tua password</h2>
      <form className="row" onSubmit={submit}>
        <input type="password" placeholder="Password attuale" value={old} onChange={e => setOld(e.target.value)} required autoComplete="current-password" aria-label="Password attuale" />
        <input type="password" placeholder="Nuova password (min. 8)" value={pw} onChange={e => setPw(e.target.value)} required minLength={8} autoComplete="new-password" aria-label="Nuova password" />
        <button type="submit" className="secondary">Cambia password</button>
      </form>
      {msg && <p className={msg.ok ? 'muted' : 'error'}>{msg.text}</p>}
    </section>
  )
}

// ---------- Integrazioni ----------

function Integrations() {
  const [items, setItems] = useState<Integration[] | null>(null)
  const [editing, setEditing] = useState<Integration | 'new' | null>(null)
  const [results, setResults] = useState<Record<number, string>>({})
  const [error, setError] = useState('')

  const load = () => api.integrations().then(setItems).catch(e => setError(e.message))
  useEffect(() => { load() }, [])

  const describe = (r: Pick<SyncReply, 'sync' | 'error'>) =>
    r.error ? `Errore: ${r.error}` : `${r.sync.total} dispositivi in UISP, ${r.sync.added} nuovi importati` + (r.sync.linked ? `, ${r.sync.linked} già presenti collegati` : '')
      + (r.sync.pending ? `, ${r.sync.pending} in attesa di adozione` : '') + (r.sync.offline ? `, ${r.sync.offline} disconnessi` : '')
      + (r.sync.maps ? `; ${r.sync.maps} mappe AP → client con ${r.sync.links} collegamenti` : "")

  const sync = async (i: Integration) => {
    setResults(x => ({ ...x, [i.id]: 'Sincronizzazione…' }))
    try {
      const r = await api.syncIntegration(i.id)
      setResults(x => ({ ...x, [i.id]: describe(r) }))
      load()
    } catch (e) {
      setResults(x => ({ ...x, [i.id]: `Errore: ${(e as Error).message}` }))
    }
  }

  const remove = async (i: Integration) => {
    if (!window.confirm(`Eliminare ${i.name}? Verranno rimossi anche i ${i.devices} dispositivi importati e il loro storico.`)) return
    await api.deleteIntegration(i.id).catch(e => setError(e.message))
    load()
  }

  return (
    <section className="card stack">
      <h2>Ubiquiti UISP</h2>
      <p className="muted small">Importa i dispositivi dal tuo controller UISP e ne legge stato, CPU, memoria, segnale e temperatura. La sincronizzazione parte ogni 5 minuti e legge soltanto: NewDude non modifica nulla su UISP.</p>
      {error && <p className="error">{error}</p>}
      {items && items.length > 0 && (
        <table>
          <thead><tr><th>Nome</th><th>Indirizzo</th><th>Dispositivi</th><th>Ultima sincronizzazione</th><th /></tr></thead>
          <tbody>
            {items.map(i => (
              <tr key={i.id}>
                <td>{i.name}{!i.enabled && <span className="muted small"> (disattivata)</span>}</td>
                <td className="mono">{i.url}</td>
                <td>{i.devices}</td>
                <td>{ago(i.last_sync)}{i.last_error && <div className="error small">{i.last_error}</div>}</td>
                <td><div className="row">
                  <button className="link" onClick={() => sync(i)}>Sincronizza ora</button>
                  <button className="link" onClick={() => setEditing(i)}>Modifica</button>
                  <button className="link" onClick={() => remove(i)}>Elimina</button>
                  {results[i.id] && <span className={'small ' + (results[i.id].startsWith('Errore') ? 'error' : 'muted')}>{results[i.id]}</span>}
                </div></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {editing ? <IntegrationForm item={editing === 'new' ? undefined : editing} describe={describe}
        onDone={msg => { setEditing(null); load(); if (msg) setError(msg.startsWith('Errore') ? msg : '') }} />
        : <div><button className="secondary" onClick={() => setEditing('new')}>Collega UISP</button></div>}
    </section>
  )
}

function IntegrationForm({ item, describe, onDone }: {
  item?: Integration
  describe: (r: Pick<SyncReply, 'sync' | 'error'>) => string
  onDone: (msg?: string) => void
}) {
  const [f, setF] = useState({ name: item?.name ?? 'UISP', url: item?.url ?? 'https://', token: '', insecure_tls: item?.insecure_tls ?? false, enabled: item?.enabled ?? true })
  const [status, setStatus] = useState('')
  const [busy, setBusy] = useState(false)

  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setStatus('Collegamento e prima sincronizzazione…')
    try {
      const r = await api.saveIntegration(item?.id ?? null, f)
      if (r.error) {
        setStatus(describe(r) + '. La configurazione è salvata: correggi e salva di nuovo.')
        if (!item && r.id) onDone(describe(r))
      } else {
        onDone()
      }
    } catch (err) {
      setStatus(`Errore: ${(err as Error).message}`)
    } finally {
      setBusy(false)
    }
  }

  return (
    <form className="form-grid sub-card" onSubmit={submit}>
      <label>Nome<input value={f.name} onChange={e => setF({ ...f, name: e.target.value })} required /></label>
      <label>Indirizzo di UISP<input value={f.url} onChange={e => setF({ ...f, url: e.target.value })} placeholder="https://uisp.esempio.it" required /></label>
      <label>Token API<input type="password" value={f.token} onChange={e => setF({ ...f, token: e.target.value })}
        placeholder={item?.has_token ? 'invariato' : ''} required={!item} autoComplete="off" /></label>
      <label className="check"><input type="checkbox" checked={f.insecure_tls} onChange={e => setF({ ...f, insecure_tls: e.target.checked })} /> Accetta certificato autofirmato</label>
      {item && <label className="check"><input type="checkbox" checked={f.enabled} onChange={e => setF({ ...f, enabled: e.target.checked })} /> Attiva</label>}
      <p className="muted small span">In UISP: Impostazioni, Utenti, Token API. Basta un token in sola lettura.</p>
      {status && <p className={'span small ' + (status.startsWith('Errore') ? 'error' : 'muted')}>{status}</p>}
      <div className="row span">
        <button type="submit" disabled={busy}>{busy ? 'Attendi…' : 'Salva e sincronizza'}</button>
        <button type="button" className="secondary" onClick={() => onDone()}>Annulla</button>
      </div>
    </form>
  )
}
