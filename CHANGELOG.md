# NewDude 0.1.2 (in preparazione)

## Novità
- Eliminare le mappe: pulsante "Elimina mappa" nella mappa aperta e nuova pagina "Tutte le mappe" con ricerca, filtri (origine, stato, mappe vuote) ed eliminazione di più mappe insieme. Vale anche per le mappe importate dal Dude e per quelle automatiche UISP, che non vengono più ricreate dalla sincronizzazione (si possono ripristinare). I dispositivi restano.
- Tasto destro su un dispositivo (mappa, percorso, elenco dispositivi, scheda): "Entra con Winbox", "WebFig in HTTPS/HTTP" per i MikroTik, "Interfaccia web HTTPS/HTTP" per gli altri. Per Winbox serve attivare una volta i link sul PC (docs/WINBOX.md, deploy/windows/attiva-winbox.ps1).
- Collegamenti sulle mappe: quando su un lato di un dispositivo arrivano più collegamenti, i punti di attacco si distribuiscono lungo il lato invece di partire tutti dal centro.
- Da quanto tempo un dispositivo è giù: sulla mappa, nell'anteprima, nella scheda e in una colonna dell'elenco (con filtro "giù da più di…").
- Archivio dei dispositivi non più usati (Dispositivi › Archivio): non vengono più controllati, spariscono da mappe, allarmi e dipendenze, ma restano con il loro storico e si possono ripristinare o eliminare per sempre. Azioni anche su più dispositivi insieme.
- Filtri nell'elenco dispositivi: ricerca per nome, IP, modello o MAC, stato, tipo, mappa (anche "in nessuna mappa") e tempo di guasto; colonna con le mappe in cui compare. Nella mappa aperta, "Trova nella mappa" centra un dispositivo.
- Un dispositivo UISP eliminato non viene ricreato dalla sincronizzazione successiva.
- Correzione UISP: i dispositivi adottati ma offline (in UISP "disconnected", a volte con authorized=false) non vengono più mostrati come "in attesa di adozione" con lo stato dato dal ping: risultano giù secondo UISP e il ping aggiunto per errore viene tolto alla sincronizzazione successiva.
- UISP: i dispositivi nell'elenco "Pending Adoption" di UISP (authorized=false) tornano a essere segnati "in attesa di adozione" e risultano giù come in UISP, senza ping aggiunto; quelli adottati e offline restano "disconnesso". Filtro e conteggi distinguono i due casi.
- Poller: una sonda cancellata mentre veniva controllata non fa più perdere gli stati delle altre sonde salvati nello stesso momento.
- Logo di NewDude: icona nella scheda del browser (favicon SVG/ICO, icona per la schermata Home) e accanto al nome nella barra laterale.
- Sincronizzazione UISP più completa (sempre in sola lettura): per ogni dispositivo NewDude salva stato UISP, tipo, sito, AP a cui è agganciato, SSID, segnale e uptime, visibili nella scheda del dispositivo. I dispositivi "in attesa di adozione" in UISP non risultano più giù: la sonda UISP si mette in pausa e lo stato lo dà un ping aggiunto in automatico, finché non vengono adottati. Un dispositivo UISP con lo stesso MAC o IP di uno già presente (es. importato dal Dude) viene collegato a quello invece di creare un doppione, e tiene il suo nome. Nuovo filtro UISP nell'elenco dispositivi (in attesa di adozione, disconnessi, non in UISP).
- Tipi di collegamento (tratte): Fibra, Ponte radio PtP, Ethernet/rame, Wireless AP-client, VPN/tunnel, ognuno con colore, tratto (continuo, tratteggiato, puntinato) e spessore; si modificano e se ne aggiungono altri in Tutte le mappe. Si sceglie cliccando o col tasto destro su un collegamento, oppure in anticipo per i collegamenti nuovi. Se un'estremità è giù il collegamento diventa rosso. I collegamenti già importati dal Dude prendono il tipo dal loro nome (fiber, point to point, ethernet, ...), quelli UISP AP-client sono "Wireless".
- Nota scritta su un collegamento (es. "5 GHz", "24 fibre"), mostrata sulla mappa.
- Legenda sulla mappa con i tipi usati e gli stati.
- Selezione a rettangolo sulla mappa: trascinando sullo sfondo si selezionano più elementi (Ctrl/Shift per aggiungerne), si spostano tutti insieme e si salvano le posizioni di tutti. Barra con il numero di selezionati, tipo dei collegamenti tra loro e "Togli dalla mappa" (con conferma). La vista si sposta col tasto destro o centrale.
- Punti fissi sulla mappa: pallini con nome facoltativo (pali, armadi, giunzioni) da collegare come gli altri elementi.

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
