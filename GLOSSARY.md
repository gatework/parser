# CLI parsing glossary

## Source and coordinates

| Term | Meaning |
|---|---|
| Content | Immutable handle to one indexed input. Equality is source identity. |
| Ingestion | All-or-nothing construction of Content with byte and physical line Limits. |
| Digest | SHA-256 of every original input byte, including line endings. |
| Line | One physical line, numbered from one. Raw includes the terminator. Text omits only the terminator. |
| Span | Half-open byte interval in the original Content. The Content.Span method selects an inclusive range of lines and returns its raw string. |
| View | Original text or a visible projection with an ordered list of Exclusions. |
| Exclusion | One nonempty Span omitted from a View with a stable reason. |
| Fragment | Half-open byte interval within one View. Its Spans reconstruct its exact visible bytes. |

## Processing

| Term | Meaning |
|---|---|
| Cursor | An independent position and a set of parsed flags, one per physical line. |
| Position | Zero-based index of the next line. The line count denotes EOF. |
| Checkpoint | A saved position bound to a single Cursor. Restoring it preserves current parsed flags. |
| Coverage | Independent set of acknowledged visible bytes for one View. |
| Diagnostic | Fixed Code and source Fragment describing one structural fault. |
| Report | Ordered structural diagnostics for one parsing stage. Business recognition is tracked separately. |
| Statement | One command with its syntax and header preserved. |
| Node | One statement and its relationships in a configuration Tree. |
| Token | One argument with its original spelling and decoded value. |
| Record | Ordered labelled entries including repeated names and continuation fragments. |
| Table | Logical rows grouped across compatible pages. Each row retains the layout of its own page. |
| Cell | One value assembled from one or more source parts in one column. |
