// Package socketio implements Socket.IO client sessions and their portable protocol core:
// Engine.IO and Socket.IO packets, handshake URLs, bounded binary reassembly, pending acks,
// and an owned runtime manager with reconnect and heartbeat support.
//
// The manager dials through adOmnia's network policy and route. It implements direct
// WebSocket sessions and the Engine.IO 3 polling handshake followed by WebSocket upgrade; a
// polling-only event transport is intentionally not included.
//
// Server wraps a Manager with the sidecar HTTP surface the frontend uses: connect, disconnect
// and emit endpoints plus a Server-Sent Events stream that delivers each session's events.
package socketio
