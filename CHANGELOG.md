# NewDude 0.1.1

## Novità
- Importazione di più dispositivi da file CSV o da elenco incollato (Dispositivi → Importa CSV), con anteprima, salto degli indirizzi già presenti e credenziali API/SNMP comuni. Accetta il CSV di Excel con punto e virgola.
- Mappe automatiche da UISP: una mappa per sito con ogni AP e i client agganciati in cerchio, collegati AP → client. Si aggiornano a ogni sincronizzazione (un client che cambia AP si sposta) senza toccare le posizioni spostate a mano.
- Importazione da The Dude (Impostazioni → Importa da The Dude): dispositivi, mappe con le posizioni, collegamenti con il tipo, sottomappe, nuvole ed etichette. Anteprima prima di confermare, nessun doppione con i dispositivi già presenti (es. da UISP), ripetibile. Le password salvate nel Dude non vengono importate.
- Nuovi tipi di nodo sulle mappe: sottomappa (con stato dei dispositivi dentro, doppio clic per aprirla), nuvola/rete ed etichetta.
- Mappe: menu col tasto destro (scheda, interfaccia web, copia IP, percorso, altre mappe), anteprima al passaggio del mouse con CPU, RAM, uptime, client collegati e grafici delle ultime 2 ore, percorso dei livelli sopra la mappa.
- Pagina Percorso: tutte le mappe unite in un albero a partire da un dispositivo, con la strada fra due punti evidenziata e la qualità dei ponti (segnale, CCQ, capacità).
- Dipendenze: dato un gateway principale, ogni dispositivo ha un padre. Se cade un collegamento, i dispositivi a valle risultano irraggiungibili e arriva un solo allarme.
- Salute per sede (su/giù/irraggiungibili, AP, client, CPU peggiore) e punti singoli di guasto ordinati per dispositivi e client che isolano.

## Correzioni
- Al primo avvio server e poller potevano applicare le migrazioni del database nello stesso momento e il poller si fermava con un errore. Ora le migrazioni sono protette da un lock.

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
