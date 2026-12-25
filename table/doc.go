// Package table decodes device output into ordered tables, rows and cells.
// A Schema describes the layout and page boundaries. All rows and cells retain
// source fragments, including when a logical row spans several physical lines.
// Parsing never marks the source. Callers decide which rows they understood.
package table
