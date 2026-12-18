# v0.2.1

- Add `App` to coordinate multiple `Server` lifecycles: starts servers concurrently, stops all when any exits, and runs graceful shutdown with optional signal handling via `Run`.
- Clarify router migration and Server/App design docs, and prune redundant comments.

# v0.2.0

- Requires Go 1.27.0 or newer.
- Remove deprecated Context.FormValue. Use Request.ParseForm or Context.MultipartForm and handle parse errors explicitly.
- Bind decodes via encoding/json/v2 with v1 defaults, keeping single JSON value and oversized body handling.
- Remove obsolete refactoring docs and clean up tests.

# v0.1.1

- Recovery re-panics http.ErrAbortHandler per the net/http contract instead of swallowing it.
- Replace CLAUDE.md with AGENTS.md and remove obsolete test files.

# v0.1.0

Ares is a zero-dependency Go HTTP framework. Requires Go 1.24.5 or newer.

- Routes use net/http.ServeMux. Replace the old Get and Route methods with MethodFunc and Group. GET serves HEAD by default. Validate regex constraints in middleware.
- Shutdown waits for active requests, reports deadline failures and closes remaining connections on timeout.
- JSON encoding completes before the response is committed. Bind accepts one JSON value and trailing whitespace. Return its error to send 400 for malformed input or 413 for oversized bodies.
- Default accepts options and shares one slog logger. Context, access logs and recovery share response tracking for status, bytes, flushing and hijacking.
- Default limits are 4 MiB for Bind, 64 MiB per multipart request, 32 MiB for in-memory multipart file data, 5 seconds for header reads and 1 MiB for headers.
- FormValue is deprecated. Use Request.ParseForm or Context.MultipartForm to handle parsing errors.
- CI checks builds, formatting, lint, race tests and benchmarks.
