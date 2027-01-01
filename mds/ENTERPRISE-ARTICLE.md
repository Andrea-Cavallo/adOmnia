# Bozza articolo (Medium / LinkedIn)

Da pubblicare a mano. Pubblico: chi integra servizi SOAP in banche, assicurazioni e PA. Lunghezza: circa 4 minuti di lettura. Per LinkedIn basta il primo paragrafo più il link alla guida.

---

## SOAP nel 2027: firmare una busta non dovrebbe richiedere un pomeriggio

Se lavori in banca, in un'assicurazione o con la pubblica amministrazione, lo sai: i servizi che contano parlano ancora SOAP. Dietro c'è un WSDL di tremila righe, un certificato client in un keystore Java e una controparte che vuole la busta firmata con WS-Security. Ogni volta che qualcosa si rompe, il primo problema è capire se la chiamata che stai facendo è quella giusta.

Gli strumenti che conosci coprono metà del lavoro. SoapUI fa tutto sul fronte WS-*, ma è un mondo a parte rispetto ai client REST che usi il resto della settimana. Postman e Bruno sono ottimi per REST; per SOAP mandi XML grezzo e la firma te la scrivi negli script.

### Cosa ho costruito

adOmnia è un'app desktop open source (MIT) che tiene SOAP e REST nello stesso posto, tutto in locale, senza account:

- importi il WSDL da file o URL e scegli l'operazione: la busta viene generata dallo schema;
- WS-Security integrato: UsernameToken (testo o digest), Timestamp, firma X.509 RSA-SHA256;
- mTLS con certificato PEM; i keystore JKS si aprono con l'ispettore incluso;
- le variabili `{{...}}` vengono risolte prima della firma, quindi firmi quello che mandi davvero;
- l'operazione salvata diventa una richiesta normale, che gira anche in CI con `adomnia run`.

### Tre minuti, dal WSDL alla firma

1. Un certificato di prova: `openssl req -x509 -newkey rsa:2048 -nodes -keyout key.pem -out cert.pem -subj "/CN=test"`.
2. SOAP Studio → incolli l'URL del WSDL → **Fetch**.
3. Scegli l'operazione, compili i campi.
4. **Security** → **X.509 Signature**, carichi certificato e chiave.
5. **Send**: nella richiesta c'è l'header `wsse:Security` con token, timestamp e firma.

La guida completa: https://github.com/Andrea-Cavallo/adOmnia/blob/main/docs/ENTERPRISE.md

### Cosa non fa (ancora)

Niente cifratura WS-Security, niente token SAML, niente WS-Addressing o MTOM. Se ti servono, SoapUI resta la scelta giusta, e nella guida c'è un confronto onesto. Se invece la tua settimana è fatta di SOAP firmato più REST, dietro mTLS, provalo e dimmi cosa manca: i casi enterprise passano avanti nella coda.

Download: https://github.com/Andrea-Cavallo/adOmnia/releases/latest (anche `winget install AndreaCavallo.adOmnia` e `brew install --cask andrea-cavallo/tap/adomnia`).
