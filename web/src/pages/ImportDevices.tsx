import { useState, type ChangeEvent } from 'react'
import { api, kindLabel, type ImportReply } from '../api'

const resultLabel: Record<string, string> = {
  nuovo: 'Da importare', creato: 'Importato', duplicato: 'Saltato', errore: 'Errore',
}

const example = `nome;ip;sede
Router Milano;10.0.10.1;Milano
AP Roma;192.168.1.2;Roma`

// Importazione di più dispositivi da un file CSV o da un elenco incollato.
export default function ImportDevices({ onDone }: { onDone: () => void }) {
  const [csv, setCsv] = useState('')
  const [fileName, setFileName] = useState('')
  const [f, setF] = useState({ kind: 'mikrotik', api_user: '', api_pass: '', api_scheme: 'https', snmp_community: '' })
  const [preview, setPreview] = useState<ImportReply | null>(null)
  const [result, setResult] = useState<ImportReply | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => { setF({ ...f, [k]: e.target.value }); setPreview(null) }

  const readFile = async (e: ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    setError('')
    if (/\.xlsx?$/i.test(file.name)) {
      setError('I file Excel vanno prima salvati come CSV: in Excel, File → Salva con nome → "CSV (delimitato dal separatore di elenco)".')
      return
    }
    setFileName(file.name)
    setCsv(await file.text())
    setPreview(null)
    setResult(null)
  }

  const send = async (dry: boolean) => {
    setBusy(true)
    setError('')
    try {
      const r = await api.importDevices({ csv, ...f, dry_run: dry })
      if (dry) setPreview(r)
      else { setResult(r); setPreview(null); onDone() }
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const shown = result ?? preview
  const toCreate = preview?.counts.nuovo ?? 0

  return (
    <div className="card import">
      <h2>Importa dispositivi da CSV</h2>
      <p className="muted small">
        Una riga per dispositivo. Servono almeno nome e indirizzo IP; con l'intestazione puoi aggiungere anche
        le colonne <span className="mono">tipo</span>, <span className="mono">utente</span>, <span className="mono">password</span>,
        {' '}<span className="mono">community</span> e <span className="mono">porta</span>. Le altre colonne (es. sede) vengono ignorate.
        Va bene sia la virgola sia il punto e virgola di Excel. Gli indirizzi già presenti vengono saltati.
      </p>

      <div className="form-grid">
        <label className="span">File CSV
          <input type="file" accept=".csv,.txt,.xls,.xlsx,text/csv,text/plain" onChange={readFile} />
        </label>
        <label className="span">…oppure incolla l'elenco{fileName && <span className="muted small"> (caricato: {fileName})</span>}
          <textarea rows={6} className="mono" value={csv} placeholder={example}
            onChange={e => { setCsv(e.target.value); setFileName(''); setPreview(null); setResult(null) }} />
        </label>

        <p className="muted small span">Valori comuni, usati per le righe che non li indicano:</p>
        <label>Tipo
          <select value={f.kind} onChange={set('kind')}>
            <option value="mikrotik">MikroTik</option>
            <option value="generic">Altro (SNMP)</option>
          </select>
        </label>
        {f.kind === 'mikrotik' && <>
          <label>Utente API<input value={f.api_user} onChange={set('api_user')} autoComplete="off" placeholder="es. newdude" /></label>
          <label>Password API<input type="password" value={f.api_pass} onChange={set('api_pass')} autoComplete="new-password" /></label>
          <label>Protocollo
            <select value={f.api_scheme} onChange={set('api_scheme')}>
              <option value="https">HTTPS</option>
              <option value="http">HTTP (solo per test)</option>
            </select>
          </label>
        </>}
        <label>Community SNMP<input type="password" value={f.snmp_community} onChange={set('snmp_community')} autoComplete="off" placeholder="vuoto = niente SNMP" /></label>
      </div>

      {error && <p className="error">{error}</p>}

      <div className="row" style={{ marginTop: 14 }}>
        <button type="button" disabled={busy || !csv.trim()} onClick={() => send(true)}>Anteprima</button>
        {preview && toCreate > 0 &&
          <button type="button" disabled={busy} onClick={() => send(false)}>
            Importa {toCreate} {toCreate === 1 ? 'dispositivo' : 'dispositivi'}
          </button>}
        {result && <span>Fatto: {result.counts.creato ?? 0} importati
          {result.counts.duplicato ? `, ${result.counts.duplicato} saltati` : ''}
          {result.counts.errore ? `, ${result.counts.errore} con errori` : ''}.</span>}
        {preview && toCreate === 0 && <span className="muted">Nessun dispositivo nuovo da importare.</span>}
      </div>

      {shown && (
        <table style={{ marginTop: 14 }}>
          <thead><tr><th>Riga</th><th>Nome</th><th>Indirizzo</th><th>Tipo</th><th>Accesso</th><th>Esito</th></tr></thead>
          <tbody>
            {shown.rows.map(r => (
              <tr key={r.line}>
                <td className="muted">{r.line}</td>
                <td>{r.name}</td>
                <td className="mono">{r.address}</td>
                <td>{kindLabel[r.kind] ?? r.kind}</td>
                <td className="small">
                  {[r.api_user && `API ${r.api_user}${r.has_pass ? '' : ' (senza password)'}`, r.has_snmp && 'SNMP'].filter(Boolean).join(' + ') || 'solo ping'}
                </td>
                <td className={r.result === 'errore' ? 'error' : r.result === 'duplicato' ? 'muted' : ''}>
                  {resultLabel[r.result]}{r.error ? `: ${r.error}` : ''}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
