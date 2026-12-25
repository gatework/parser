// Package config groups CLI statements into an immutable, source-ordered tree.
//
// A Grammar describes boundaries and nesting. Command meanings and the
// decision to mark a statement as parsed belong to callers. Every statement
// retains its view and the spans that contributed its bytes. Use the
// statement fragment for a single command and the node fragment for an
// entire subtree. Both may contain sensitive text.
package config
