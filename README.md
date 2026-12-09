# Nuovo Dude (nome provvisorio)

Monitoraggio e mappa di reti MikroTik, come web app self-hosted. Due programmi Go condividono un database PostgreSQL/TimescaleDB:

- **poller** (`cmd/poller`): interroga i dispositivi e salva metriche, stati ed eventi.
- **server** (`cmd/server`): API REST e WebSocket più l'interfaccia web React (`web/`), incorporata nel binario.

## Interfaccia web

- **Mappa**: più mappe, dispositivi trascinabili, collegamenti colorati per stato con il traffico dell'interfaccia scelta. Doppio clic su un nodo apre il dispositivo.
- **Dispositivi**: elenco con stato in tempo reale, aggiunta con sonde predefinite, credenziali cifrate nel database (AES-GCM, chiave in `SECRET_KEY`).
- **Dettaglio**: sonde con ultimo esito, grafici di CPU, memoria, latenza e traffico (1 ora, 24 ore, 7 e 30 giorni), eventi del dispositivo.
- **Eventi**: cambi di stato aggiornati in tempo reale.
- **Scoperta**: MikroTik trovati via MNDP, da aggiungere con un clic.
- **Impostazioni**: canali di notifica email (SMTP) e Telegram con pulsante di prova, ritardo prima dell'avviso, avviso di ritorno alla normalità; utenti con ruolo amministratore o sola lettura; cambio della propria password.
- **Notifiche**: un messaggio per guasto, oppure un riepilogo se cadono più di 5 dispositivi insieme. Ogni dispositivo si può silenziare per 1 ora, 4 ore, 24 ore o 7 giorni.

## Cosa fa il poller

| Sonda | Cosa misura |
| --- | --- |
| `ping` | latenza e perdita (3 pacchetti ICMP) |
| `tcp` | porta aperta e tempo di connessione |
| `routeros` | CPU, RAM, uptime, byte e stato delle interfacce via API REST di RouterOS 7 |
| `snmp` | uptime e contatori IF-MIB via SNMP v2c, per apparati non MikroTik |
| `uisp` | stato, CPU, RAM, uptime, segnale e temperatura dei dispositivi Ubiquiti, letti dal controller UISP |

- Esegue le sonde con un pool di worker (`POLLER_WORKERS`, predefinito 64), distribuite nel tempo.
- Scrive le metriche a lotti con `COPY` e registra ogni cambio di stato nella tabella `events`.
- Ascolta gli annunci MNDP (UDP 5678) e salva i dispositivi MikroTik trovati in `discovered`.
- Espone i contatori su `http://localhost:9101/healthz`.

## Installazione

La guida passo passo è in [docs/INSTALLAZIONE.md](docs/INSTALLAZIONE.md). In breve:

### Avvio con Docker

```sh
cp .env.example .env   # poi cambia password e SECRET_KEY
docker compose up -d --build
```

Apri `http://server:8080` ed entra con `ADMIN_EMAIL` e `ADMIN_PASSWORD`. Per l'accesso da Internet metti davanti un proxy HTTPS (per esempio Caddy) e imposta `SECURE_COOKIES=true`.

Sul router crea un utente in sola lettura e abilita il servizio `www-ssl` (API REST):

```
/user group add name=monitor policy=read,api,rest-api
/user add name=monitor group=monitor password=...
/ip service enable www-ssl
```

## Sviluppo e test di carico

```sh
cd web && npm install && npm run build && cd ..   # interfaccia (oppure npm run dev con proxy su :8080)
ADMIN_EMAIL=admin@example.com ADMIN_PASSWORD=prova SECRET_KEY=dev go run ./cmd/server
go test ./...
# 1.000 router finti sulle porte 20000-20999, registrati nel database:
go run ./cmd/simulator -n 1000 -seed -interval 30
# in un altro terminale:
SECRET_KEY=dev PING_PRIVILEGED=false go run ./cmd/poller
curl localhost:9101/healthz
```

Opzioni del simulatore: `-fail` percentuale di dispositivi guasti, `-latency` latenza massima in ms, `-hang` per guasti che non rispondono (timeout).

### Risultati (8 dicembre 2026, 1 processo, 64 worker)

| Scenario | Controlli ogni 30 s | Controlli saltati | Memoria | CPU |
| --- | --- | --- | --- | --- |
| 1.000 router, risposta immediata, 2% guasti | 2.000 | 0 | 53 MB | 1,6% |
| 1.000 router, latenza fino a 400 ms, 10% non risponde | 2.000 | 0 | 52 MB | 2,9% |

## Da fare

- SNMP v3 e sonde HTTP e DNS.
- Lettura dei vicini via API e scansione di subnet.
