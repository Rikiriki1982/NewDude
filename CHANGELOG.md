# NewDude 0.1.0

Prima versione: monitoraggio e mappa di reti MikroTik e Ubiquiti, come web app self-hosted in Docker.

## Monitoraggio
- Sonde ping, porta TCP, API REST di RouterOS 7, SNMP v2c e UISP.
- Un solo poller regge oltre 1.000 dispositivi ogni 30 secondi con circa 50 MB di RAM (prova con dispositivi simulati).
- Scoperta automatica dei MikroTik in rete (MNDP).
- Import dei dispositivi da Ubiquiti UISP, aggiornato ogni 5 minuti.

## Interfaccia web
- Mappe con dispositivi trascinabili e collegamenti con il traffico in tempo reale.
- Scheda del dispositivo con grafici di CPU, memoria, latenza, traffico, segnale e temperatura.
- Eventi e stato aggiornati in tempo reale.

## Allarmi e utenti
- Notifiche email e Telegram, con ritardo, avviso di ritorno e riepilogo se cadono molti dispositivi.
- Silenziamento temporaneo per dispositivo.
- Utenti amministratore e sola lettura.

## Sicurezza
- Password dei router, token e segreti dei canali cifrati nel database (AES-256-GCM).
- HTTPS automatico con Caddy e Let's Encrypt (profilo `https`).

## Limiti noti
- RouterOS 6 (API classica) e SNMP v3 non sono ancora supportati.
- Le integrazioni con altre marche oltre a UISP arriveranno nelle prossime versioni.
