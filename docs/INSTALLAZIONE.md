# Installare NewDude

Questa guida porta da un server vuoto a NewDude funzionante, con HTTPS e i primi dispositivi monitorati. Servono circa 15 minuti.

## 1. Cosa serve

| Dispositivi | CPU | RAM | Disco (1 anno di storico) |
| --- | --- | --- | --- |
| fino a 100 | 2 core | 2 GB | 10 GB |
| fino a 1.000 | 4 core | 4 GB | 50 GB |

- Linux a 64 bit (amd64 o arm64), per esempio Debian 12 o Ubuntu 24.04. Va bene anche una VM.
- Docker con il plugin Compose: `curl -fsSL https://get.docker.com | sh`.
- Il server deve raggiungere i dispositivi (ping, API RouterOS su HTTPS, SNMP sulla porta 161).
- Per la scoperta automatica dei MikroTik il server deve stare nella stessa rete (broadcast MNDP, UDP 5678).

## 2. Scaricare e configurare

```sh
mkdir newdude && cd newdude
# dalla pagina della release scarica docker-compose.yml, .env.example e Caddyfile
mkdir deploy && mv Caddyfile deploy/
cp .env.example .env
nano .env
```

Nel file `.env` cambia almeno:

- `DB_PASSWORD`: password del database.
- `SECRET_KEY`: una frase lunga e casuale (`openssl rand -base64 32`). Cifra le password dei router e i token: **conservala**, senza non si possono più leggere.
- `ADMIN_EMAIL` e `ADMIN_PASSWORD`: il primo amministratore, creato al primo avvio.

L'immagine sta su GitHub Container Registry. Finché il repository è privato serve un accesso: crea un token GitHub con permesso `read:packages`, poi `docker login ghcr.io -u <utente GitHub>`.

## 3. Avviare

Solo in rete locale (HTTP sulla porta 8080):

```sh
docker compose up -d
```

Con HTTPS automatico: punta un dominio (per esempio `dude.esempio.it`) all'IP del server, apri le porte 80 e 443, poi in `.env` imposta `DOMAIN=dude.esempio.it` e `SECURE_COOKIES=true`:

```sh
docker compose --profile https up -d
```

Apri l'indirizzo nel browser ed entra con `ADMIN_EMAIL` e `ADMIN_PASSWORD`.

## 4. Preparare i router MikroTik

NewDude legge i router con un utente in sola lettura tramite l'API REST di RouterOS 7:

```
/user group add name=monitor policy=read,api,rest-api
/user add name=monitor group=monitor password=UNA-PASSWORD-LUNGA
/ip service set www-ssl address=IP-DEL-SERVER-NEWDUDE/32
```

`www-ssl` ha bisogno di un certificato. Se il router non ne ha uno, ne basta uno autofirmato (NewDude non lo verifica):

```
/certificate add name=api common-name=router
/certificate sign api
/ip service set www-ssl certificate=api disabled=no
```

Le policy `api` e `rest-api` servono entrambe ([manuale MikroTik, REST API](https://manual.mikrotik.com/docs/7.25/developer-guides/rest-api)).

Poi in NewDude: **Dispositivi**, **Aggiungi dispositivo**, inserisci indirizzo, utente e password. Vengono create le sonde ping e API RouterOS.

## 5. Collegare UISP (Ubiquiti)

1. In UISP crea un token API in sola lettura (Impostazioni, Utenti, Token API).
2. In NewDude: **Impostazioni**, **Ubiquiti UISP**, **Collega UISP**, inserisci indirizzo e token.
3. I dispositivi vengono importati subito e poi aggiornati ogni 5 minuti.
4. NewDude fa solo letture verso UISP (nessuna modifica). I dispositivi in attesa di adozione vengono controllati col ping; quelli già presenti con lo stesso MAC o IP vengono collegati, non duplicati.

## 6. Notifiche

In **Impostazioni**, **Notifiche** aggiungi un canale e premi **Prova**:

- **Telegram**: crea un bot con @BotFather, aggiungilo al gruppo del NOC e usa l'ID della chat del gruppo.
- **Email**: server SMTP del tuo provider (porta 587 con STARTTLS, oppure 465 con TLS).

## 7. Backup e aggiornamenti

Backup del database (dispositivi, mappe, storico):

```sh
docker compose exec db pg_dump -U dude -Fc dude > newdude-$(date +%F).dump
```

Ripristino:

```sh
docker compose exec -T db pg_restore -U dude -d dude --clean < newdude-AAAA-MM-GG.dump
```

Salva insieme al backup anche il file `.env` (contiene `SECRET_KEY`).

Aggiornamento a una nuova versione:

```sh
docker compose pull && docker compose up -d
```

Le modifiche al database vengono applicate da sole all'avvio.

## Problemi frequenti

| Sintomo | Causa probabile |
| --- | --- |
| Sonda ping sempre giù | Il container del poller non ha il permesso `NET_RAW` (è già nel compose) o un firewall blocca ICMP. |
| API RouterOS: HTTP 401 | Utente o password errati, o il gruppo non ha la policy `rest-api`. |
| API RouterOS: connessione rifiutata | Il servizio `www-ssl` è spento o limitato a un altro indirizzo. |
| Scoperta vuota | Il server non è nella stessa rete dei router, o il firewall blocca UDP 5678. |
| UISP: token rifiutato | Il token è scaduto o è stato creato per un altro utente. |

Stato del poller: `curl localhost:9101/healthz` sul server.
