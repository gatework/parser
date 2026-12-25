# Changelog

## v0.3.0

2026-12-25

### Added

- Source spans, projected views, fragment provenance, byte-level coverage,
  bounded diagnostics and per-stage strict parsing.
- Optional terminal cleanup, argument and labelled record parsing, configuration
  trees, and table assembly across continuation lines and repeated headers.
- Cross-package examples, fuzz targets for each parsing layer and benchmarks
  at 16 MiB / 200,000 lines and 64 MiB / 1,000,000 lines.

### Changed

- **Breaking.** `New` and `Read` take context first and return a `Content` value.
  `Cursor.Content` returns the same immutable handle. `Line` exposes methods.
  See the [migration guide](https://github.com/gatework/parser/blob/v0.3.0/docs/migration-v0.3.md).
- Bound index growth and fill owned blocks directly during ingestion. A
  checkpoint retains a cursor identity without retaining source storage.
- Hide raw line text and underlying reader messages in default formatting.
  Reader failures remain inspectable through the error chain.

### Removed

- `NewWithContext` and `ReadWithContext`. Use the context-first constructors.

## v0.2.2

2026-11-15

- Add the MIT license to source distributions and the published Go module.
- Public APIs and parsing behavior are unchanged.

## v0.2.1

2026-11-11

- Adopt the gatework Go engineering standard 1.0.2 and the shared `make check`
  gate, including package import boundaries, race tests and vulnerability checks.
- Pass construction contexts explicitly through content ingestion; public APIs,
  lossless source handling, limits and cancellation behavior are unchanged.

## v0.2.0

2026-11-09

Breaking release; no compatibility shims are provided.

- `Content.String()` is replaced by `Content.Text()`. `Content` now implements
  `fmt.Formatter` and `slog.LogValuer`, printing only line count, byte count and
  digest, so formatting or logging a Content never discloses the source.
- `ErrLine` is renamed `ErrLineRange`; it also reports invalid `Seek` positions.
- `LimitError.Resource` has type `Resource`, with `ResourceBytes` and `ResourceLines`.
- New `Cursor.Seek`, `Cursor.Content`, `Cursor.UnparsedCount` and `Content.Span`.
- Parsed flags are stored as a bitset: cursor memory is one bit per line, and
  scans skip fully parsed words. See [performance](docs/performance.md).

## v0.1.1

2026-11-08

Internal change only; exported API, errors, limits and cancellation behavior are unchanged.

- `New` and `Read` share one ingestion path for limits, line indexing, digest and
  cancellation, so both constructors apply the same rules by construction.

## v0.1.0

2026-11-07

Initial release of `github.com/gatework/parser`, a standard-library-only Go module
for lossless, line-oriented, multi-pass configuration parsing. Requires Go 1.26+.

- Immutable source text, physical line indexing, byte-offset lookup and SHA-256.
- Independent cursors with explicit parsed flags, checkpoints and validated range updates.
- Repeatable `All` and `Unparsed` iterators, plus line and text snapshots.
- Incremental reader processing with byte and line limits, including split CRLF endings.
- Cooperative context cancellation and structured, inspectable error chains.
- External-package tests, examples, fuzz coverage and recorded performance comparisons.

Syntax recognition, character decoding and device models belong to callers.
Context cancellation does not interrupt an already blocked Reader.
