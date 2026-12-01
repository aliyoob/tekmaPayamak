// Package ids generates identifiers.
//
// Primary keys are UUIDv7: time-ordered (good B-tree locality for the large
// messages table) and safe to expose in APIs.
package ids

import "github.com/google/uuid"

// New returns a new UUIDv7. It panics only if the system's random source
// fails, which is unrecoverable anyway.
func New() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// NewString returns New().String().
func NewString() string { return New().String() }

// Parse parses a UUID string.
func Parse(s string) (uuid.UUID, error) { return uuid.Parse(s) }
