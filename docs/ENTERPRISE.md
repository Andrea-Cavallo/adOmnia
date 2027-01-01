# SOAP, WS-Security and mTLS without the pain

Banks, insurers and public administration still run on SOAP services behind mutual TLS, with signed envelopes and Java keystores. adOmnia treats them as first-class: WSDL import, envelopes generated from the schema, WS-Security signing and client certificates, all local, with no account and nothing sent anywhere you did not point it at.

- [What you get](#what-you-get)
- [Tutorial: from WSDL to a signed call in 3 minutes](#tutorial-from-wsdl-to-a-signed-call-in-3-minutes)
- [mTLS for REST and SOAP](#mtls-for-rest-and-soap)
- [Honest comparison](#honest-comparison)
- [Limits](#limits)

## What you get

| Need | In adOmnia |
|---|---|
| Start from a WSDL | Import from file, URL or pasted text. Services, ports and operations in a tree; picking an operation generates the envelope from its schema. |
| SOAP 1.1 and 1.2 | Version switch that sets the right `Content-Type` and `SOAPAction`. |
| WS-Security | UsernameToken (PasswordText or PasswordDigest), Timestamp with TTL, X.509 BinarySecurityToken with an XML-DSig signature (RSA-SHA256, Exclusive C14N). `{{variables}}` are resolved before signing, so the signature covers the values actually sent. |
| Mutual TLS | Client certificate and key from a PEM file, encrypted keys opened with a passphrase. The same certificate is used by Send, load tests and flows. |
| Java keystores | The PEM / JKS Inspector (Utils) splits a `.jks` into the certificate and key PEM blocks that mTLS and signing need. |
| PSD2 / Berlin Group | QWAC as client certificate, QSEAL request signing, PKCS#12 support. See [PSD2.md](PSD2.md). |
| Share without leaking | Save the operation to a collection; the workspace export blanks passwords, tokens and `vault:` references. |
| Check the endpoint | **Test** probes the port's location before you send, and says why it failed (DNS, TLS, status). |
| Take it elsewhere | Copy as cURL, or generate a Python or Node.js client snippet. |

## Tutorial: from WSDL to a signed call in 3 minutes

You need adOmnia ([install](INSTALL.md)) and OpenSSL for a throwaway test certificate. Any public WSDL works; the steps use a small calculator service that is often used for SOAP demos. It does not check signatures, but you can watch adOmnia build and send a signed envelope.

**1. Create a test certificate (30 seconds).**

```bash
openssl req -x509 -newkey rsa:2048 -nodes -days 30 \
  -keyout key.pem -out cert.pem -subj "/CN=adomnia-test"
```

OpenSSL 3 writes the key as PKCS#8 (`-----BEGIN PRIVATE KEY-----`), the format the signer expects. With an older OpenSSL, convert it: `openssl pkcs8 -topk8 -nocrypt -in key.pem -out key.pk8.pem`.

**2. Import the WSDL (30 seconds).**

Open **SOAP Studio** from the sidebar (under **Tools** if your sidebar is in focused mode). Paste `http://www.dneonline.com/calculator.asmx?WSDL` into the URL field and press **Fetch**. The service, its ports and operations show up on the left.

**3. Pick an operation (15 seconds).**

Select `Add` under the SOAP 1.1 port. The envelope appears with the operation's fields. Replace the two numbers, for example `<intA>2</intA>` and `<intB>3</intB>`.

**4. Sign it (60 seconds).**

Open **Security**, choose **X.509 Signature (RSA-SHA256)**, and load `cert.pem` as **PEM Certificate** and `key.pem` as **PEM Private Key (PKCS#8)**. Leave **Include Timestamp** on. The Security button gets a dot: every send from now on is signed.

**5. Send (15 seconds).**

Press **Test** to check that the endpoint answers, then press **Send**. The response shows `<AddResult>5</AddResult>`, the status and the time. The request carries a `wsse:Security` header with the BinarySecurityToken, the Timestamp and the `ds:Signature` over body and timestamp.

**6. Keep it (15 seconds).**

**Save operation to collection**: it becomes a normal request, runnable from `adomnia run` in CI and from an agent over MCP, with `--reporter markdown` giving a report you can paste into a pull request.

For a real service, swap the WSDL, use the certificate your counterpart registered, and put passwords in the [Vault](VAULT.md) instead of plain fields.

## mTLS for REST and SOAP

1. Put the certificate and its private key in one PEM file (`cat cert.pem key.pem > client.pem`). Encrypted legacy PEM keys work with a passphrase.
2. **Settings → Requests → Client certificate (mTLS)**: the path to that file, and **Client certificate passphrase** if the key is encrypted.
3. Send. A file that cannot be read, a PEM without its key block or a wrong passphrase is reported before any byte goes out; a certificate the server refuses shows up as its TLS alert.

From a Java keystore: open **Utils → PEM / JKS Inspector**, drop the `.jks`, type its password (default `changeit`), download the `cert.pem` and `key.pem` it extracts, and join them into one PEM file. For PKCS#12 (`.p12`, `.pfx`): `openssl pkcs12 -in client.p12 -out client.pem -nodes`, or use the PSD2 module, which reads PKCS#12 directly.

Only for a test environment with a self-signed server: **Settings → Requests → Skip certificate verification**. Never leave it on against production.

## Honest comparison

What each tool offers out of the box for this kind of work, from their public documentation as of January 2027. Tools change; check their docs before quoting this table.

| | adOmnia | SoapUI (open source) | Postman | Bruno |
|---|---|---|---|---|
| WSDL import and envelope generation | Yes | Yes, the most complete | WSDL import to a collection | Raw XML bodies |
| WS-Security UsernameToken and Timestamp | Built in | Built in | Via scripts | Via scripts |
| WS-Security X.509 signature | Built in (RSA-SHA256) | Built in, more algorithms | Via scripts | Via scripts |
| WS-Security encryption, SAML tokens | No | Yes | No | No |
| Client certificate (mTLS) | PEM; JKS via the inspector | JKS and PKCS#12 keystores | PEM and PFX per domain | PEM and PFX per domain |
| Works without an account | Yes | Yes | Limited without sign-in | Yes |
| Collections as plain files in git | Yes | One XML project file | Export/import; cloud workspaces | Yes |
| REST, GraphQL, gRPC, WebSocket in the same tool | Yes | REST, partial | Yes | REST, GraphQL, gRPC |
| Breakpoint in the handler of a local service | Yes (Go, Debug Request) | No | No | No |
| License | MIT | EUPL | Proprietary, free tier | MIT, paid edition |

**Pick SoapUI** if you need WS-Security encryption, SAML, WS-Addressing or WS-ReliableMessaging: it has covered the WS-* stack longer and deeper than anyone. **Pick adOmnia** if most of your week is signed SOAP plus REST, behind mTLS, and you want one fast local tool, files in git, and a debugger on the service you are writing.

## Limits

Written down so you do not find them the hard way:

- WS-Security: no encryption, no SAML tokens, no WS-Addressing headers yet. Signing is RSA-SHA256 only, with a PKCS#8 PEM key.
- mTLS reads PEM. JKS and PKCS#12 go through the inspector or OpenSSL first (the PSD2 module is the exception).
- No MTOM/XOP attachments.
- One client certificate at a time for HTTP requests (it is a global setting, not per host).

Missing something your service needs? Open an issue with the WSDL or the spec section (no secrets): enterprise cases move up the queue.
