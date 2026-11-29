# SNI Stream Passthrough Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add SNI-based demux on the shared HTTPS port so Trojan/VLESS Reality TCP streams and Hysteria2 UDP flows reach their own backends while existing HTTPS sites continue through `http.Server`.

**Architecture:** Add `StreamRule` config plus a low-level `internal/stream` package for SNI/QUIC parsing, buffered connection handoff, TCP relay, and UDP relay. `internal/server` wires the demux listener into `RunWithTLS` and exposes stream CRUD through the existing admin API and SPA.

**Tech Stack:** Go 1.27.4 standard library (`net`, `crypto/tls`, `net/http`), Lit/Vite/Vitest SPA, `golang.org/x/crypto` already present.

**Spec:** `docs/superpowers/specs/2026-11-30-sni-stream-passthrough-design.md`

## Global Constraints

- Go module: `github.com/kkito/gatego-proxy`; Go 1.27.4.
- No new third-party runtime dependency.
- Keep `server -> stream -> config` acyclic; `internal/stream` must not import `server`, `proxy`, `cert`, or `router`.
- HTTPS port remains `Config.TLSListen`; HTTP `:80` and admin `:81` behavior unchanged.
- Passthrough domains must not collide with HTTP route domains or certificate domains.
- Any parse failure on a TCP ClientHello must fall back to the existing `http.Server` TLS path.
- UDP demux supports QUIC v1 ClientHello only; unparseable/unknown UDP packets are dropped.
- Config changes take effect without process restart.
- Unit tests: `make test`; web tests: `make web-test`; web types: `make web-typecheck`; E2E: `make e2etest`.

## Review Focus

- Existing HTTPS SNI that does not match a stream rule must still serve the configured site, including TLS-ALPN-01 ACME ClientHello with ALPN `acme-tls/1`. Task 6 test: `TestServeTLSWithSNIFallbackToHTTPS` and `TestServeTLSWithSNIFallbackOnACMEALPN`.
- A malformed or truncated TLS ClientHello must not panic or hang the listener; Task 5 test: `TestParseClientHelloErrors`; Task 6 test: `TestServeTLSWithSNIFallbackOnMalformedClientHello`.
- A UDP datagram whose QUIC version is unsupported must be dropped, never forwarded to an arbitrary backend. Task 7 test: `TestParseQUICClientHelloUnsupportedVersion`.
- A stream rule whose domain duplicates an HTTP route or certificate domain must be rejected by config validation and by the admin API. Task 1 test: `TestValidateStreamRuleConflicts`; Task 8 test: `TestStreamAPIRejectsDuplicateDomain`.
- Enabling/disabling a stream rule must change live demux behavior without restart. Task 6 test: `TestStreamRouterLookupSnapshotAndDisable`; Task 8 test: `TestStreamAPICRUDAndLiveRouter` (enable/disable assertions).

---

### Task 1: Config model and validation for stream rules

**Files:**
- Modify: `internal/config/types.go`
- Modify: `internal/config/validate.go`
- Test: `internal/config/stream_test.go`

**Interfaces:**
- Consumes: `util.NormalizeHost`, existing `Validate(cfg *Config) error`, existing `Clone`.
- Produces: `config.StreamRule` with fields `ID, Name, Domain, Protocol, Target string` and `Enabled bool`, `CreatedAt, UpdatedAt int64`; `Config.StreamRules []*StreamRule`; JSON key `streamRules`; supported `Protocol` values `"trojan"`, `"hy2"`, `"vless-reality"`.

- [ ] **Step 1: Write failing tests**

Create `internal/config/stream_test.go` with tests:
- `TestDefaultConfigHasEmptyStreamRules`: `DefaultConfig().StreamRules` is non-nil and length 0.
- `TestValidateStreamRule`: table cases for valid protocols `trojan`, `hy2`, `vless-reality`; invalid protocol; empty domain; invalid target without port; duplicate stream IDs; duplicate normalized stream domains. Assert `Validate` error substring for each invalid case.
- `TestValidateStreamRuleConflicts`: one config with a stream rule domain equal to an HTTP route domain; one with a stream rule domain equal to a certificate domain. Assert `Validate` returns an error containing `conflicts`.
- `TestCloneDeepCopiesStreamRules`: mutate `copied.StreamRules[0].Domain` and append to `copied.StreamRules`; assert original unchanged.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/config -run 'TestDefaultConfigHasEmptyStreamRules|TestValidateStreamRule|TestValidateStreamRuleConflicts|TestCloneDeepCopiesStreamRules'`
Expected: compile failure because `StreamRule`/`StreamRules` do not exist.

- [ ] **Step 3: Implement the config model**

In `internal/config/types.go`, add `StreamRule` exactly as described in Interfaces and add `StreamRules []*StreamRule \`json:"streamRules"\`` to `Config`. Initialize the slice in `DefaultConfig`. Extend `Clone` to deep-copy each non-nil stream rule.

- [ ] **Step 4: Implement validation**

In `internal/config/validate.go`, after existing route validation, validate stream rules: unique IDs; normalized non-empty domain; protocol in the three allowed values; `net.SplitHostPort` target; unique normalized domain within stream rules; and no normalized stream domain found in `cfg.Routes` domains or certificate domains. Use error text `streamRules[i]: domain %q conflicts with routes or certificates` for conflicts so the API can map it.

- [ ] **Step 5: Run config tests**

Run: `go test ./internal/config`
Expected: PASS.

- [ ] **Step 6: Run full unit suite**

Run: `make test`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add internal/config/types.go internal/config/validate.go internal/config/stream_test.go
git commit -m "feat: add stream rule config model and validation"
```

---

### Task 2: Stream rule in-memory router

**Files:**
- Create: `internal/stream/router.go`
- Test: `internal/stream/router_test.go`

**Interfaces:**
- Consumes: `config.StreamRule`, `util.NormalizeHost`.
- Produces: `stream.NewRouter() *Router`, `(*Router).Replace([]*config.StreamRule)`, `(*Router).Lookup(rawSNI string) (*config.StreamRule, bool)`.

- [ ] **Step 1: Write failing tests**

Create `internal/stream/router_test.go`. Define tests:
- `TestRouterLookupExactAndNormalized`: add enabled rule domain `TROJAN.Example.COM.`; `Lookup("trojan.example.com")` returns pointer with Protocol `trojan`; `Lookup("other.example.com")` returns false.
- `TestRouterSkipsDisabledAndNilRules`: disabled rule is not returned; nil entries are skipped.
- `TestRouterReplaceIsAtomic`: install two rules, then replace with one; lookup for removed domain returns false.
- `TestRouterConcurrentLookup`: run 50 goroutines calling `Lookup` while calling `Replace` repeatedly; no race/panic under `go test -race` in a later task.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/stream -run 'TestRouter'`
Expected: compile failure (package not found).

- [ ] **Step 3: Implement `Router`**

Create `internal/stream/router.go` with an RWMutex and `map[string]*config.StreamRule`, mirroring `internal/router.Router`. `Replace` skips nil and disabled rules and stores normalized domains. `Lookup` normalizes input and returns the stored rule pointer without holding the lock after lookup.

- [ ] **Step 4: Run stream router tests**

Run: `go test ./internal/stream -run 'TestRouter'`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/stream/router.go internal/stream/router_test.go
git commit -m "feat: add stream rule lookup router"
```

---

### Task 3: TLS ClientHello SNI parsing and buffered connection

**Files:**
- Create: `internal/stream/tls_sniff.go`
- Create: `internal/stream/buffered_conn.go`
- Test: `internal/stream/tls_sniff_test.go`

**Interfaces:**
- Consumes: standard library `crypto/tls` constants are allowed, but parsing is manual over raw bytes.
- Produces: in `internal/stream`:
  - `type ClientHelloInfo struct { SNI string; ALPN []string }`
  - `func ParseClientHello(record []byte) (ClientHelloInfo, error)`
  - `func SniffClientHello(conn net.Conn) (ClientHelloInfo, net.Conn, error)`
  - `func NewBufferedConn(conn net.Conn, prefix []byte) net.Conn`
  - `SniffClientHello` reads with a 5-second deadline and at most 64 KiB, restores the deadline to zero, and returns a connection whose first reads replay all bytes consumed from `conn`.

- [ ] **Step 1: Write failing tests**

Create `internal/stream/tls_sniff_test.go`:
- `TestParseClientHelloSNIAndALPN`: build a raw TLS ClientHello record with SNI `trojan.example.com` and ALPN `h2`, `http/1.1`; assert values. Build with `crypto/tls.Client` over `net.Pipe` and capture the ClientHello bytes on the server side of the pipe, then pass the captured bytes to `ParseClientHello`.
- `TestParseClientHelloWithoutSNI`: TLS ClientHello with ServerName empty; assert `SNI == ""` and no error.
- `TestParseClientHelloErrors`: cases empty record, wrong content type, truncated record, malformed extension length. Assert error and no panic.
- `TestSniffClientHelloReplaysBytes`: `net.Pipe`; write a valid ClientHello followed by `[]byte("PAYLOAD")`; call `SniffClientHello`; then `io.ReadAll` on returned conn; assert full wire prefix equals what was written. Run reader in goroutine to avoid pipe deadlock.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/stream -run 'TestParseClientHello|TestSniffClientHello'`
Expected: compile failure (symbols missing).

- [ ] **Step 3: Implement parser and buffered conn**

Implement `ParseClientHello` to validate TLS record header type 22/version 0x0301..0x0304, parse handshake type 1, read the 3-byte handshake length, session ID, cipher suites, compression methods, and extensions; extract SNI extension 0 and ALPN extension 16. Return descriptive errors for every truncation. Keep parsing bounded by the supplied slice length. Implement `BufferedConn` with replay buffer, forwarding all `net.Conn` methods, and restoring deadlines on the underlying conn.

- [ ] **Step 4: Implement `SniffClientHello`**

Read exactly the TLS record header (5 bytes), parse the 2-byte length, reject lengths > 64 KiB, then read the remainder with `SetReadDeadline(time.Now().Add(5*time.Second))`, reset deadline to `time.Time{}`, and return `NewBufferedConn(conn, allReadBytes)`. On any error, close no connection and return the error so the caller can fall back.

- [ ] **Step 5: Run stream tests**

Run: `go test ./internal/stream -run 'TestParseClientHello|TestSniffClientHello'`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add internal/stream/tls_sniff.go internal/stream/buffered_conn.go internal/stream/tls_sniff_test.go
git commit -m "feat: sniff TLS ClientHello SNI with buffered handoff"
```

---

### Task 4: QUIC v1 ClientHello SNI parsing

**Files:**
- Create: `internal/stream/quic_sniff.go`
- Test: `internal/stream/quic_sniff_test.go`

**Interfaces:**
- Consumes: `ClientHelloInfo` and `ParseClientHello` from Task 3.
- Produces: `func ParseQUICClientHello(datagram []byte) (ClientHelloInfo, error)`.

- [ ] **Step 1: Write failing tests**

Create `internal/stream/quic_sniff_test.go`:
- `TestParseQUICClientHelloV1`: construct a QUIC v1 long-header Initial packet containing one CRYPTO frame whose payload is `0x01` (ClientHello) followed by a 3-byte length and a valid TLS ClientHello payload from Task 3. Assert SNI `hy2.example.com`.
- `TestParseQUICClientHelloUnsupportedVersion`: change version bytes to `0x00000002`; assert error containing `unsupported QUIC version`.
- `TestParseQUICClientHelloErrors`: short header, truncated packet, no CRYPTO frame, crypto payload not ClientHello. Assert errors.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/stream -run 'TestParseQUICClientHello'`
Expected: compile failure.

- [ ] **Step 3: Implement QUIC parser**

Implement minimal QUIC v1 parsing: require first byte long header with packet type Initial (`0xc0` mask), version bytes exactly `0x00000001`, parse DCID/SCID length-prefixed fields, token length varint, and packet length varint. Scan the unprotected payload for a CRYPTO frame (`0x06`) with offset 0 and length varint; feed the crypto payload (after `0x01` handshake type and 3-byte length) to `ParseClientHello`. Do not attempt decryption: tests use plaintext CRYPTO payloads and the implementation documents that limitation. Return errors for all truncation cases.

- [ ] **Step 4: Run QUIC tests**

Run: `go test ./internal/stream -run 'TestParseQUICClientHello'`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/stream/quic_sniff.go internal/stream/quic_sniff_test.go
git commit -m "feat: parse QUIC v1 ClientHello SNI for UDP demux"
```

---

### Task 5: TCP demux listener and stream relay

**Files:**
- Create: `internal/stream/tcp.go`
- Test: `internal/stream/tcp_test.go`

**Interfaces:**
- Consumes: `ClientHelloInfo`, `SniffClientHello`, `NewBufferedConn`, `Router.Lookup`, `logger`-style logging via standard `log/slog` is acceptable inside the package.
- Produces: `type TCPDemux struct { ... }` with exported field `Fallback func(net.Conn)`; `func NewTCPDemux(lookup func(string) (*config.StreamRule, bool), dialer *net.Dialer) *TCPDemux`; `func (d *TCPDemux) Serve(listener net.Listener) error`; `func RelayTCP(dst, src net.Conn) error` (bidirectional copy with half-close when both sides support `CloseWrite`); `func ServeOneConn(srv *http.Server, conn net.Conn) error` (serves one prepaid conn through `srv.Handler` with optional `srv.TLSConfig` via `tls.Server`).

- [ ] **Step 1: Write failing tests**

Create `internal/stream/tcp_test.go`:
- `TestTCPDemuxRoutesPassthrough`: start `net.Listen("tcp", "127.0.0.1:0")`; backend `net.Listen` captures raw bytes; create router with enabled `trojan` rule domain `trojan.test`; `go demux.Serve(ln)`; dial with a TLS ClientHello for `trojan.test` followed by `PAYLOAD`; assert backend receives all bytes and echoed reply reaches client.
- `TestTCPDemuxSkipsACMEALPN`: router rule for `site.test`; ClientHello for `site.test` with ALPN `acme-tls/1`; demux must call injected `fallback func(net.Conn)`; assert fallback invoked and backend not dialed.
- `TestRelayTCPHalfClose`: net.Pipe pairs; close write on one side; assert `RelayTCP` returns and the other side receives EOF while write direction still works until closed.

To make fallback testable, add field `Fallback func(net.Conn)` to `TCPDemux`; `Serve` calls it in a goroutine when the rule is absent or ALPN contains `acme-tls/1`. When `Fallback` is nil and no rule matches, close the connection.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/stream -run 'TestTCPDemux|TestRelayTCP'`
Expected: compile failure.

- [ ] **Step 3: Implement TCP demux and relay**

Implement `Serve` accept loop: sniff, lookup by `info.SNI`, bypass passthrough when ALPN contains `acme-tls/1` or `info.SNI == ""`; for a match, dial `rule.Target` using the provided dialer (default `&net.Dialer{Timeout: 5*time.Second}`), then run `RelayTCP` and close both conns. Log errors with `slog`. Implement `RelayTCP` using two goroutines and `sync.WaitGroup`, closing writes with `CloseWrite` when available.

- [ ] **Step 4: Run stream tests**

Run: `go test ./internal/stream`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/stream/tcp.go internal/stream/tcp_test.go
git commit -m "feat: route TCP streams by SNI to passthrough backends"
```

---

### Task 6: Wire TCP demux into `RunWithTLS`

**Files:**
- Modify: `internal/server/server.go`
- Test: `internal/server/sni_server_test.go`

**Interfaces:**
- Consumes: `stream.NewTCPDemux`, `stream.NewRouter`, `(*stream.Router).Replace`, `Server.NewWithCert` fields (`cfg`, `r`, `cm`).
- Produces: `Server.NewWithStreamRouter(sr *stream.Router) *Server` setter; changed `RunWithTLS` behavior: TLS listener uses demux with fallback to existing `http.Server` TLS stack.

- [ ] **Step 1: Write failing tests**

Create `internal/server/sni_server_test.go`:
- `TestServeTLSWithSNIFallbackToHTTPS`: build a self-signed cert in config/store using helpers from `internal/e2e/features_test.go` as reference (copy minimal helper into test), seed HTTP route `site.test`, seed stream rule `trojan.test`, start `srv.RunWithTLS(ctx, cfg, cm, "", "127.0.0.1:0", "")` with admin disabled, then:
  - HTTPS client with ServerName `site.test` and `InsecureSkipVerify` sends request with Host `site.test`; assert 200 and upstream body.
  - Raw TLS ClientHello for `site.test` followed by HTTP request reaches `http.Server` (covered by the HTTPS request itself).
- `TestServeTLSWithSNIFallbackOnACMEALPN`: use a raw ClientHello with ALPN `acme-tls/1` for `trojan.test`; assert the fake TCP backend does not receive bytes and the connection is handled by the TLS server (which returns a TLS alert, acceptable).
- `TestServeTLSWithSNIFallbackOnMalformedClientHello`: send garbage bytes to TLS port; assert no panic and server remains alive by following with a valid HTTPS request that succeeds.
- `TestStreamRouterLookupSnapshotAndDisable`: create stream router, add enabled rule, lookup true; `Replace` with disabled rule, lookup false.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server -run 'TestServeTLSWithSNI|TestStreamRouterLookupSnapshotAndDisable'`
Expected: compile failure or tests fail because demux is not wired.

- [ ] **Step 3: Add stream router to `Server`**

Add import `github.com/kkito/gatego-proxy/internal/stream`, field `sr *stream.Router`, and `func (s *Server) NewWithStreamRouter(sr *stream.Router) *Server { s.sr = sr; return s }`. If `sr` is nil, `RunWithTLS` creates an empty stream router.

- [ ] **Step 4: Replace TLS listener serving path**

In `RunWithTLS`, build the TLS `http.Server` exactly as today but do not call `ListenAndServeTLS`. Instead:
1. `net.Listen("tcp", tlsAddr)`.
2. `demux := stream.NewTCPDemux(func(sni string) (*config.StreamRule, bool) { if s.sr == nil { return nil, false }; return s.sr.Lookup(sni) }, nil)`.
3. `demux.Fallback = func(conn net.Conn) { _ = stream.ServeOneConn(tlsHTTPServer, conn) }`, using the `ServeOneConn` helper produced in Task 5.
4. Call `demux.Serve(listener)` in a goroutine and integrate its error into `runServers` error channel.

Keep `runServers` shutdown semantics: close the demux listener on context cancel; existing HTTP and admin servers continue to shut down gracefully.

- [ ] **Step 5: Run server tests**

Run: `go test ./internal/server -run 'TestServeTLSWithSNI|TestStreamRouterLookupSnapshotAndDisable'`
Expected: PASS.

- [ ] **Step 6: Run full unit suite**

Run: `make test`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add internal/server/server.go internal/server/sni_server_test.go internal/stream/tcp.go
git commit -m "feat: demux HTTPS port by SNI before TLS termination"
```

---

### Task 7: UDP Hysteria2 demux relay

**Files:**
- Create: `internal/stream/udp.go`
- Test: `internal/stream/udp_test.go`

**Interfaces:**
- Consumes: `ParseQUICClientHello`, `Router.Lookup` for `protocol == "hy2"`.
- Produces: `type UDPDemux struct { ... }`; `func NewUDPDemux(lookup func(string) (*config.StreamRule, bool)) *UDPDemux`; `func (d *UDPDemux) Serve(pc *net.UDPConn) error`; `func (d *UDPDemux) Close() error`.

- [ ] **Step 1: Write failing tests**

Create `internal/stream/udp_test.go`:
- `TestUDPDemuxForwardsHY2Datagram`: start UDP backend on `127.0.0.1:0`; start UDP demux on `127.0.0.1:0`; seed enabled `hy2` rule `hy2.test` targeting backend; send a crafted QUIC v1 datagram with SNI `hy2.test`; assert backend receives the datagram and client receives an echo from backend.
- `TestUDPDemuxDropsUnknownSNI`: same setup but datagram SNI `unknown.test`; assert backend receives nothing within 200 ms.
- `TestUDPDemuxDropsUnsupportedQUICVersion`: send version `0x00000002`; assert backend receives nothing.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/stream -run 'TestUDPDemux'`
Expected: compile failure.

- [ ] **Step 3: Implement UDP demux**

Maintain `map[string]*udpSession` keyed by `clientAddr.String() + "|" + rule.ID`. On each datagram: parse SNI; lookup rule; require `rule.Protocol == "hy2"`; resolve target with `net.ResolveUDPAddr`; create backend `net.UDPConn` and a goroutine relaying backend→client; store session with `lastSeen`; expire idle sessions after 30 seconds in a ticker goroutine. `Close` closes listener and all sessions. Unsupported parse results are dropped. Do not log raw payloads.

- [ ] **Step 4: Run UDP tests**

Run: `go test ./internal/stream -run 'TestUDPDemux'`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/stream/udp.go internal/stream/udp_test.go
git commit -m "feat: relay Hysteria2 UDP flows by QUIC SNI"
```

---

### Task 8: Wire UDP demux, config router updates, and stream admin API

**Files:**
- Modify: `cmd/gatego-proxy/main.go`
- Modify: `internal/server/server.go`
- Modify: `internal/server/newapi.go`
- Modify: `internal/server/api.go`
- Test: `internal/server/stream_api_test.go`
- Test: `internal/e2e/stream_passthrough_test.go`

**Interfaces:**
- Consumes: `stream.NewRouter`, `stream.UDPDemux`, `config.StreamRule`, existing `s.mutate`, `decodeBody`, `writeOK`, `writeAPIError`, `newID`.
- Produces: `/api/streams` endpoints listed in the spec; `Server` has `sr *stream.Router` and `udp *stream.UDPDemux` fields; `cmd/main.go` creates one shared `stream.Router`, installs it on `Server`, and updates it in the `ConfigManager` onChange callback.

- [ ] **Step 1: Write failing API tests**

Create `internal/server/stream_api_test.go`:
- `TestStreamAPICRUDAndLiveRouter`: create manager + stream router, `s := server.NewWithCert(...).NewWithStreamRouter(sr)`, mount `s.NewAdminHandler()` in `httptest.NewServer`; POST valid stream, GET list, GET by id, PUT update target, POST enable/disable, DELETE; assert envelope ok and that `sr.Lookup("trojan.test")` reflects enabled/disabled/deleted state.
- `TestStreamAPIRejectsDuplicateDomain`: seed an HTTP route for `site.test`, POST stream rule for `site.test`; assert 400 with code `DUPLICATE_DOMAIN` or `VALIDATION_FAILED` and stream not added.
- `TestStreamAPIRejectsInvalidProtocol`: POST protocol `vless` (not `vless-reality`); assert 400.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/server -run 'TestStreamAPI'`
Expected: compile failure (handlers missing).

- [ ] **Step 3: Implement stream API handlers**

In `internal/server/newapi.go`, register `GET/POST /api/streams`, `GET/PUT/DELETE /api/streams/{id}`, `POST /api/streams/{id}/enable|disable`. In `internal/server/api.go`, add handlers mirroring route handlers but operating on `s.cfg.GetConfig().StreamRules` and calling a new `s.mutateStream` that refreshes `s.sr.Replace(cfg.StreamRules)` after mutation. Map errors: `errStreamNotFound` → 404 `STREAM_NOT_FOUND`; conflict text from Task 1 → 400 `DUPLICATE_DOMAIN`; other validation errors → 400 `VALIDATION_FAILED`. Use `decodeBody` with a DTO that accepts only `name`, `domain`, `protocol`, `target`, `enabled`.

- [ ] **Step 4: Run API tests**

Run: `go test ./internal/server -run 'TestStreamAPI'`
Expected: PASS.

- [ ] **Step 5: Wire shared stream router and UDP listener in main**

In `cmd/gatego-proxy/main.go`, create `sr := stream.NewRouter()`. Change `loadManager` callback to accept both routers (or add a second callback parameter) and call `r.Replace(c.Routes)` plus `sr.Replace(c.StreamRules)`. Pass `srv.NewWithStreamRouter(sr)` before `RunWithTLS`. In `RunWithTLS`, when `TLSListen` is non-empty, create UDP listener with `net.ListenUDP("udp", addr)` on the same port and start `stream.NewUDPDemux(s.sr.Lookup)`; include it in shutdown by closing it when context is done. If UDP binding fails, log a warning and continue with TCP only.

- [ ] **Step 6: Add E2E test**

Create `internal/e2e/stream_passthrough_test.go` (build tag `e2e`) that starts a gatego-proxy-equivalent server via `server.NewWithCert(...).NewWithStreamRouter(sr)`, seeds one TCP passthrough rule and one HTTPS route, and verifies:
- crafted TLS ClientHello for passthrough domain reaches a fake TCP backend
- HTTPS request for the normal site still succeeds
- crafted QUIC v1 datagram for hy2 domain reaches a fake UDP backend

Use helper functions from Task 3/4 test files by copying minimal builders into the e2e file (do not import `_test.go` helpers across packages).

- [ ] **Step 7: Run targeted tests**

Run: `make test && make e2etest`
Expected: PASS.

- [ ] **Step 8: Commit**

```bash
git add cmd/gatego-proxy/main.go internal/server/server.go internal/server/newapi.go internal/server/api.go internal/server/stream_api_test.go internal/e2e/stream_passthrough_test.go
git commit -m "feat: expose stream rules through API and wire UDP demux"
```

---

### Task 9: Web UI streams page

**Files:**
- Modify: `web/src/api.ts`
- Modify: `web/src/router.ts`
- Modify: `web/src/components/app-shell.ts`
- Create: `web/src/components/streams-page.ts`
- Modify: `web/src/admin.ts`
- Test: `web/tests/streams-page.test.ts`
- Test: `web/tests/app-shell.test.ts`
- Test: `web/tests/router.test.ts`

**Interfaces:**
- Consumes: `/api/streams` endpoints from Task 8; existing `api`, `post`, `jsonRequest`, Lit component patterns from `routes-page.ts`.
- Produces: `StreamRule` and `StreamInput` types in `web/src/api.ts`; `fetchStreams`, `createStream`, `updateStream`, `deleteStream`, `setStreamEnabled`; `StreamsPage`; `currentPage()` returns `'streams'` for `/streams`; nav button “透传” in AppShell.

- [ ] **Step 1: Write failing web tests**

Update `web/tests/app-shell.test.ts` to assert nav contains `透传`. Update `web/tests/router.test.ts` to assert `currentPage()` returns `streams` when `location.pathname` is `/streams`. Create `web/tests/streams-page.test.ts` with a DOM test that mounts `gp-streams`, mocks `fetch` to return one stream rule, and asserts the table shows domain `trojan.example.com`, protocol badge `Trojan`, and target `127.0.0.1:443`; clicking edit fills the form.

- [ ] **Step 2: Run web tests to verify they fail**

Run: `make web-test`
Expected: FAIL because `streams` page/API/nav do not exist.

- [ ] **Step 3: Add API client types and functions**

In `web/src/api.ts`, add `StreamRule` interface matching Go fields (JSON camelCase: `streamRules` not needed for item), `StreamInput = Partial<StreamRule>`, and functions `fetchStreams`, `createStream`, `updateStream`, `deleteStream`, `setStreamEnabled` using `/api/streams` paths.

- [ ] **Step 4: Add streams page component**

Create `web/src/components/streams-page.ts` following `routes-page.ts` structure, with a table and form fields: name, domain, protocol `<select>` with values `trojan`, `hy2`, `vless-reality` and labels `Trojan`, `Hysteria2`, `VLESS Reality`, target, enabled checkbox. Show inline API errors. Register `gp-streams` in `web/src/admin.ts` and render it for `currentPage() === 'streams'`.

- [ ] **Step 5: Update router and app shell**

In `web/src/router.ts`, extend `currentPage()` union to include `'streams'` and check `/streams` before `/certificates`. In `web/src/components/app-shell.ts`, add nav button `透传` linking to `/streams` and update `page` type.

- [ ] **Step 6: Run web checks**

Run: `make web-test && make web-typecheck && make web-build`
Expected: PASS.

- [ ] **Step 7: Commit**

```bash
git add web/src/api.ts web/src/router.ts web/src/components/app-shell.ts web/src/components/streams-page.ts web/src/admin.ts web/tests/streams-page.test.ts web/tests/app-shell.test.ts web/tests/router.test.ts
git commit -m "feat: add streams management page to admin UI"
```

---

### Task 10: Documentation and full verification

**Files:**
- Modify: `docs/architecture.md`
- Modify: `README.md`
- Test: full suite

**Interfaces:**
- Consumes: shipped behavior from Tasks 1–9.
- Produces: updated operator documentation for stream rules, port behavior, and QUIC v1 limitation.

- [ ] **Step 1: Update docs**

In `docs/architecture.md`, add a “Stream passthrough” section describing TCP SNI demux on `TLSListen`, UDP demux on same port, fallback to `http.Server`, and no TLS termination for passthrough domains. In `README.md`, add a section with example `streamRules` JSON, API endpoints, and a note: “Hysteria2 UDP demux supports QUIC v1 ClientHello; unrecognized QUIC versions are dropped.”

- [ ] **Step 2: Run all verification**

Run: `make test && make web-test && make web-typecheck && make web-build && make e2etest && make build`
Expected: PASS; `dist/gatego-proxy` builds successfully.

- [ ] **Step 3: Commit**

```bash
git add docs/architecture.md README.md
git commit -m "docs: document SNI stream passthrough behavior"
```
