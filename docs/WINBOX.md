# Entrare nei dispositivi dal tasto destro

Con il tasto destro su un dispositivo (nella mappa, nel percorso o nell'elenco
Dispositivi) NewDude propone i modi per entrarci, in base al tipo:

| Tipo | Voci |
|---|---|
| MikroTik | Entra con Winbox · WebFig in HTTPS · WebFig in HTTP |
| Ubiquiti (UISP) e altri | Interfaccia web HTTPS · Interfaccia web HTTP |

HTTPS e HTTP si aprono in una nuova scheda del browser. NewDude non si collega
al dispositivo al posto tuo e non cambia nulla sulla rete: apre solo il link.

## Attivare "Entra con Winbox" (una volta per PC)

Winbox è un programma, non una pagina web: il browser sa aprirlo solo se il
PC conosce i link `winbox://`. Su Windows:

1. Scarica `deploy/windows/attiva-winbox.ps1` (dalla cartella di NewDude o da GitHub).
2. Apri PowerShell nella cartella dove l'hai salvato e lancia:

   ```powershell
   powershell -ExecutionPolicy Bypass -File attiva-winbox.ps1
   ```

   Lo script cerca Winbox nei posti più comuni; se non lo trova chiede il
   percorso di `winbox64.exe`. Puoi anche indicarlo tu:
   `-Winbox "C:\percorso\winbox64.exe"`.
3. La prima volta che clicchi "Entra con Winbox", il browser chiede se aprire
   Winbox: conferma (e spunta "consenti sempre" per quel sito).

Winbox si apre con l'indirizzo del dispositivo già inserito; utente e password
li scrivi tu (NewDude non li passa a Winbox).

Lo script cambia solo il registro del tuo utente Windows, non serve essere
amministratori. Per toglierlo: `attiva-winbox.ps1 -Rimuovi`.
