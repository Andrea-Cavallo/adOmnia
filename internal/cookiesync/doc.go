// Package cookiesync pairs a local MV3 browser extension with adOmnia and
// reconciles allowlisted browser cookies into a workspace cookie store.
//
// The bridge listens only on loopback. Pairing requires an explicit approval,
// and cookie values never appear in status logs or error responses.
package cookiesync
