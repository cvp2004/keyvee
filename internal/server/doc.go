// Package server assembles a keyvee node from configuration: it wires storage,
// raft, the kv state machine, and transport together, and manages the node's
// lifecycle from startup to graceful shutdown.
package server
