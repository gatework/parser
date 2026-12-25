// Package field splits CLI text into command arguments and labelled records.
// Explicit accessors expose decoded values. Tokens, labels and continuations keep
// their source fragments, including the mapping through a cleaned view. Parsing
// never changes the caller's cursor or coverage.
//
// Use Split for an argument list and Parse for a series of records. Both return
// reliable results with diagnostics by default. Strict parsing rejects an
// incomplete result. A failed operation never returns partially built data.
package field
