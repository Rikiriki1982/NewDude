import { useState } from 'react'
import { Link } from 'react-router-dom'
import { api, kindLabel, type DudePlan } from '../api'

const devResult: Record<string, string> = {
  nuovo: 'Da creare', esistente: 'Già presente', ripetuto: 'IP ripetuto nel file', 'senza indirizzo': 'Senza IP, saltato',
}

const resultOrder = ['dispositivi creati', 'dispositivi già presenti', 'mappe create', 'mappe già presenti', 'nodi creati',
  'collegamenti creati', 'nodi senza dispositivo', 'nodi senza mappa di destinazione', 'collegamenti scartati', 'dispositivi scartati']

// Importazione di dispositivi, mappe e collegamenti dal database di The Dude.
export default function ImportDude() {
  const [file, setFile] = useState<File | null>(null)
  const [plan, setPlan] = useState<DudePlan | null>(null)
  const [f, setF] = useState({ api_user: '', api_pass: '', api_scheme: 'https', snmp_community: '' })
  const [result, setResult] = useState<Record<string, number> | null>(null)
  const [showDevices, setShowDevices] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState('')
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value })

  const upload = async () => {
    if (!file) return
    setBusy('Lettura del database in corso…')
    setError('')
    setResult(null)
    try {
      setPlan(await api.uploadDude(file))
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy('')
    }
  }

  const apply = async () => {
    if (!plan) return
    setBusy('Importazione in corso…')
    setError('')
    try {
      const r = await api.applyDude(plan.token, f)
      setResult(r.counts)
      setPlan(null)
      setFile(null)
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy('')
    }
  }

  const cancel = () => {
    if (plan) api.cancelDude(plan.token).catch(() => {})
    setPlan(null)
  }

  const c = plan?.counts ?? {}
  const mikrotik = plan?.devices.filter(d => d.result === 'nuovo' && d.kind === 'mikrotik').length ?? 0
  const generic = (c['dispositivi nuovo'] ?? 0) - mikrotik
  const skipped = Object.entries(plan?.skipped ?? {})

  return (
    <section className="card stack">
      <h2>Importa da The Dude</h2>
      <p className="muted small">
        Carica il database del vecchio Dude (<span className="mono">dude.db</span>, dalla cartella dati del server Dude o
        da <span className="mono">/dude export-db</span>). NewDude ne legge dispositivi, mappe con le posizioni, sottomappe,
        nuvole, etichette e collegamenti, e ti mostra un'anteprima prima di scrivere qualcosa. Il file viene usato solo
        per la lettura e poi cancellato; il vecchio Dude non viene toccato. Puoi ripetere l'importazione: quello che c'è
        già non viene duplicato e le posizioni che hai sistemato restano.
      </p>

      {!plan && (
        <div className="row">
          <input type="file" accept=".db,.sqlite,application/octet-stream" onChange={e => { setFile(e.target.files?.[0] ?? null); setError('') }} />
          <button type="button" disabled={!file || !!busy} onClick={upload}>Leggi il file</button>
          {file && <span className="muted small">{(file.size / 1048576).toFixed(0)} MB</span>}
        </div>
      )}

      {busy && <p className="muted">{busy}</p>}
      {error && <p className="error">{error}</p>}

      {plan && (
        <div className="stack">
          <div className="sub-card stack">
            <h3>Cosa verrà importato</h3>
            <ul className="facts">
              <li><b>{c['dispositivi nuovo'] ?? 0}</b> dispositivi nuovi ({mikrotik} MikroTik, {generic} altri apparati, riconosciuti dal MAC)</li>
              <li><b>{c['dispositivi esistente'] ?? 0}</b> già presenti in NewDude con lo stesso IP (es. importati da UISP): vengono riusati, non duplicati</li>
              {(c['dispositivi ripetuto'] ?? 0) > 0 && <li><b>{c['dispositivi ripetuto']}</b> con un IP ripetuto nel Dude: diventano lo stesso dispositivo</li>}
              {(c['dispositivi senza indirizzo'] ?? 0) > 0 && <li><b>{c['dispositivi senza indirizzo']}</b> senza indirizzo IP: saltati</li>}
              <li><b>{c['mappe nuove'] ?? 0}</b> mappe nuove{(c['mappe già importate'] ?? 0) > 0 && <>, {c['mappe già importate']} già importate (si aggiunge solo ciò che manca)</>}</li>
              <li><b>{c.nodi ?? 0}</b> nodi e <b>{c.collegamenti ?? 0}</b> collegamenti</li>
              {skipped.map(([k, v]) => <li key={k} className="muted">{v} {k}: non importati</li>)}
              <li className="muted">Non vengono importati: password salvate nel Dude, sonde personalizzate, notifiche, sfondi, icone e storico dei grafici.</li>
            </ul>
          </div>

          <table>
            <thead><tr><th>Mappa</th><th>Dispositivi</th><th>Sottomappe</th><th>Nuvole</th><th>Etichette</th><th>Collegamenti</th><th></th></tr></thead>
            <tbody>
              {plan.maps.map(m => (
                <tr key={m.name}>
                  <td>{m.name}</td><td>{m.devices}</td><td>{m.submaps}</td><td>{m.clouds}</td><td>{m.labels}</td><td>{m.links}</td>
                  <td className="muted small">{m.imported ? 'già importata' : 'nuova'}</td>
                </tr>
              ))}
            </tbody>
          </table>

          <div>
            <button type="button" className="link" onClick={() => setShowDevices(s => !s)}>
              {showDevices ? 'Nascondi' : 'Mostra'} l'elenco dei {plan.devices.length} dispositivi
            </button>
            {showDevices && (
              <table style={{ marginTop: 10 }}>
                <thead><tr><th>Nome</th><th>Indirizzo</th><th>Tipo</th><th>Mappa</th><th>Esito</th></tr></thead>
                <tbody>
                  {plan.devices.map((d, i) => (
                    <tr key={i}>
                      <td>{d.name}</td><td className="mono">{d.address}</td><td>{kindLabel[d.kind] ?? d.kind}</td>
                      <td className="muted">{d.map}</td>
                      <td className={d.result === 'nuovo' ? '' : 'muted'}>{devResult[d.result] ?? d.result}{d.existing ? ` (${d.existing})` : ''}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>

          <div className="sub-card stack">
            <h3>Accesso ai dispositivi nuovi</h3>
            <p className="muted small">
              Facoltativo. Ai MikroTik viene aggiunta la sonda API RouterOS con questo utente (consigliato un utente di sola
              lettura, es. <span className="mono">newdude</span>); agli altri apparati la sonda SNMP con questa community.
              Senza, i dispositivi vengono controllati solo con il ping e le credenziali si possono aggiungere dopo.
            </p>
            <div className="form-grid">
              <label>Utente API MikroTik<input value={f.api_user} onChange={set('api_user')} autoComplete="off" placeholder="es. newdude" /></label>
              <label>Password API<input type="password" value={f.api_pass} onChange={set('api_pass')} autoComplete="new-password" /></label>
              <label>Protocollo
                <select value={f.api_scheme} onChange={set('api_scheme')}>
                  <option value="https">HTTPS</option>
                  <option value="http">HTTP (solo per test)</option>
                </select>
              </label>
              <label>Community SNMP (altri apparati)<input type="password" value={f.snmp_community} onChange={set('snmp_community')} autoComplete="off" placeholder="vuoto = niente SNMP" /></label>
            </div>
          </div>

          <div className="row">
            <button type="button" disabled={!!busy} onClick={apply}>Importa</button>
            <button type="button" className="secondary" disabled={!!busy} onClick={cancel}>Annulla</button>
          </div>
        </div>
      )}

      {result && (
        <div className="sub-card stack">
          <h3>Importazione completata</h3>
          <ul className="facts">
            {resultOrder.filter(k => result[k]).map(k => <li key={k}><b>{result[k]}</b> {k}</li>)}
          </ul>
          <p><Link to="/mappa">Apri le mappe</Link></p>
        </div>
      )}
    </section>
  )
}
