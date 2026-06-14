# signalstore wire format

Contract for any reader (test, debugger, sibling tool) that parses
session JSONL files written by `signalstore.Store.Append`.

## File layout

One UTF-8 file per session, one JSON object per `\n`-terminated line.

Line 1 is always the **Header**; lines 2..N are **SnapshotEntry**
records.

Example (3 content lines):

```jsonl
{"schema_version":"1","written_at":"2026-05-26T09:00:00Z","producer":"tonys-agent-telemetry v0.1.0"}
{"captured_at":"2026-05-26T09:00:01Z","signals":[{"id":"abc12345","type":"stalled_node","trace_id":"t1","span_ids":["s1"],"evidence":{"stall_duration_ms":14200},"confidence":0.71,"emitted_at":"2026-05-26T09:00:00Z","provider_tier":"full"}]}
{"captured_at":"2026-05-26T09:00:02Z","signals":[]}
```

### Header (line 1)

| Field | Type | Notes |
|---|---|---|
| `schema_version` | string | A reader MUST reject mismatched versions with `ErrSchemaMismatch`. |
| `written_at` | RFC 3339 timestamp | Sub-second precision. |
| `producer` | string | Binary identity (e.g. `"tonys-agent-telemetry v0.1.0"`). |

### SnapshotEntry (lines 2..N)

| Field | Type | Notes |
|---|---|---|
| `captured_at` | RFC 3339 timestamp | When `Append` was called. |
| `signals` | `[]signal.Signal` | May be empty; a clean run is still a valid snapshot. |

## File naming

`<sanitized-sessionID>.jsonl` under the store root. Sanitization:

- Empty sessionID is rejected (returns error).
- `/` → `_`.
- Leading `.` → `_` (prevents hidden-file confusion).
- Base name truncated to 200 characters before the `.jsonl` suffix.

## Rotation

When `Append` detects the active file ≥ `MaxFileBytes`, it rotates
before writing the new entry. The active file is renamed to
`<sanitized-sessionID>.<unix-nanosecond-timestamp>.jsonl` (the "archive"
name), then a fresh file with a new header receives the new entry.

Example after one rotation of session `my-session`:

```
my-session.1716710400000000000.jsonl   ← archived
my-session.jsonl                       ← active
```

`LoadSession` and `LoadRange` read every file matching the sessionID
prefix (active + archives) and merge entries in chronological order. No
data is lost across rotations.

## Concurrency

- **Writer:** `Append` acquires an EXCLUSIVE flock (`LOCK_EX`) on a
  companion `<session>.jsonl.lock` file. Serializes concurrent calls
  across goroutines and processes.
- **Reader:** `readSessionFileAtPath` (used by `LoadSession` and
  `LoadRange`) acquires a SHARED flock (`LOCK_SH`) via `TryRLock`.
  If the shared lock is unavailable (a writer holds exclusive), the
  reader falls back to lockless read and logs the contention —
  partial data is preferred over a stalled TUI.
- On platforms without flock (Windows), the caller MUST enforce
  single-writer-per-session-file.

## Schema versioning

`CurrentSchemaVersion = "1"`. Bump to `"2"` when any field in `Header`
or `SnapshotEntry` is renamed, removed, or has its semantics changed
in a backward-incompatible way. Adding optional fields is a minor
change and does NOT require a version bump. A reader that encounters
an unknown schema version MUST return `ErrSchemaMismatch` rather than
silently misparse.
