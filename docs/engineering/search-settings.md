# Search and settings

## Quick access

`internal/app/palette_search.go` uses `paletteProviders` for both parsing and
the `?` list. Each row supplies a prefix, scope and two translation functions.
Resolve translations when building help. Trim whitespace, strip one leading
prefix and score only the rest. Without a prefix, an empty query shows commands
and a nonempty query mixes commands and resources.

| Prefix | Scope |
| --- | --- |
| `>` | Commands |
| `#` | Saved requests |
| `$` | Environment and variable names, never variable values |
| `?` | Prefix help, initially in registration order, then recently used first |

Choosing help keeps the palette open and replaces the query with that prefix.
The scope participates in the resource cache key. A miss has no selectable row
or overflow, even if the same text matched in the previous scope.

## Settings use stable IDs

Add a `settingSpec` in `internal/app/settings_spec.go` with a unique ID, the
owning section, localized title and description, getter, default and reset
setter. The ID prefix need not name the section: `general.localControl` opens
AI Agents. Selecting a result clears search and opens the section. It does
not scroll to a specific control.

Search scores IDs and titles fuzzily and descriptions as contiguous text.
`@modified` compares live values with defaults, treating nil and empty lists
alike. No value enters the search text, even for settings without `secret`.
Tool results use names only. An unnamed rule contributes no match pattern.

Reset through the control's save path and check both persistence and live
effects. Certificate resets start from saved rows. Resetting the SOCKS port
preserves authentication. Clearing authentication or either credential clears
the pair and stops SOCKS rather than leaving an unauthenticated listener.

## Diagnostics use a separate allowlist

Registration never opts a value into export. `diagnosticSettings` explicitly
selects build information, known UI choices, numeric limits, ports, flags and
counts. For every `secret` spec, give the bundle test a non-default fixture.
Check the extracted files, not the compressed bytes.

The report includes the target scheme and host, client type, check states
and explicit report summaries. UI results and details may contain local paths
or error text. The archive also carries startup marks and up to 256 KiB each
from the current app log and its `.1` rotation. Log bytes are copied verbatim:
keep request contents and credentials out of logs at the source.

Run `go test ./internal/app -run 'QuickAccess|Palette|Settings|Reset|DiagnosticsBundle'`.
