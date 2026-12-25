// Package terminal derives a source-mapped view of a CLI transcript.
// Cleaning is opt-in. It does not emulate a screen or decode a character set.
// Apply it before parsing command output, never to overwrite the raw archive.
package terminal
