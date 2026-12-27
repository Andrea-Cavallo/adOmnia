// Package agentmode stores local agent history, evaluates approval policy, and
// runs serialized cancellable turns through narrow provider and read-only tool interfaces.
// HTTPProvider reuses adOmnia's AI wire codecs with injected connection and destination
// resolution. ScopedToolBridge limits tools to credential-free collection inspection
// and safe-method HTTP calls inside the thread's workspace and host allowlist.
// Service owns asynchronous workers, events, scoped approvals and adapter shutdown.
//
// History uses the storage owner's agentchats bucket with meta:<threadID> and turn:<threadID>:<turnID> keys.
// It looks up the database for each operation and starts no goroutines, so storage retains its lifecycle ownership.
// TurnRuntime likewise starts no goroutines; adapters and Service own and cancel their workers.
// External Codex drivers, compaction, memory, attachments, write operations and git branches
// remain outside this slice. The root AgentMode service is wired by the composition root.
package agentmode
