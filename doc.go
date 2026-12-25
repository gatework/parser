// Package parser preserves network CLI input as immutable source bytes,
// physical lines and source-mapped views. Each cursor tracks accepted lines.
// A separate coverage tracker acknowledges exact fragments of one view.
//
// Start with [New] or [Read]. Keep the original [Content] for auditing and
// use [Content.View] for direct parsing. The terminal subpackage can create
// a cleaned view. The config, field and table subpackages interpret a view
// using caller-supplied rules. They leave all marks to the caller.
//
// Lines are one-based, byte intervals are zero-based and half-open.
// Source strings and decoded values may contain credentials.
package parser
