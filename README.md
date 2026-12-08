# Nuovo Dude (nome provvisorio)

Monitoraggio e mappa di reti MikroTik, come web app self-hosted. Questo repository contiene per ora il **motore di monitoraggio** (passo 2 del piano): il poller che interroga i dispositivi e salva metriche, stati ed eventi in PostgreSQL/TimescaleDB. L'interfaccia web arriva nel passo 3.

## Cosa fa il poller

| Sonda | Cosa misura |
| --- | --- |
| `ping` | latenza e perdita (3 pacchetti ICMP) |
| `tcp` | porta aperta e tempo di connessione |
| `routeros` | CPU, RAM, uptime, byte e stato delle interfacce via API REST di RouterOS 7 |
| `snmp` | uptime e contatori IF-MIB via SNMP v2c, per apparati non MikroTik |

- Esegue le sonde con un pool di worker (`POLLER_WORKERS`, predefinito 64), distribuite nel tempo.
- Scrive le metriche a lotti con `COPY` e registra ogni cambio di stato nella tabella `events`.
- Ascolta gli annunci MNDP (UDP 5678) e salva i dispositivi MikroTik trovati in `discovered`.
- Espone i contatori su `http://localhost:9101/healthz`.

## Avvio con Docker

```sh
docker compose up -d
```

Poi aggiungi un dispositivo e le sue sonde (l'interfaccia web lo farà al posto tuo):

```sql
INSERT INTO devices(name, address, api_user, api_pass) VALUES ('Sede', '192.168.88.1', 'monitor', 'password');
INSERT INTO probes(device_id, kind, interval_s) VALUES (1, 'ping', 30), (1, 'routeros', 60);
```

Sul router crea un utente in sola lettura e abilita il servizio `www-ssl` (API REST):

```
/user group add name=monitor policy=read,api,rest-api
/user add name=monitor group=monitor password=...
/ip service enable www-ssl
```

## Sviluppo e test di carico

```sh
go test ./...
# 1.000 router finti sulle porte 20000-20999, registrati nel database:
go run ./cmd/simulator -n 1000 -seed -interval 30
# in un altro terminale:
PING_PRIVILEGED=false go run ./cmd/poller
curl localhost:9101/healthz
```

Opzioni del simulatore: `-fail` percentuale di dispositivi guasti, `-latency` latenza massima in ms, `-hang` per guasti che non rispondono (timeout).

### Risultati (8 dicembre 2026, 1 processo, 64 worker)

| Scenario | Controlli ogni 30 s | Controlli saltati | Memoria | CPU |
| --- | --- | --- | --- | --- |
| 1.000 router, risposta immediata, 2% guasti | 2.000 | 0 | 53 MB | 1,6% |
| 1.000 router, latenza fino a 400 ms, 10% non risponde | 2.000 | 0 | 52 MB | 2,9% |

## Da fare

- Cifratura delle credenziali con una chiave fuori dal database.
- SNMP v3 e sonde HTTP e DNS.
- Lettura dei vicini via API e scansione di subnet.
- API e interfaccia web (passo 3).
