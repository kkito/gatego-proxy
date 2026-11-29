# SNI-based TCP/UDP passthrough on port 443

## Intent

Let one public entry point serve both existing HTTP/HTTPS sites and three
proxy protocols: Trojan, Hysteria2, and VLESS Reality. Clients should keep
using the standard HTTPS port (443). Different domains select different
backends; the proxy must not terminate TLS for passthrough domains because
those protocols own their own TLS/QUIC handshakes.

## Goals

- On `TLSListen` (default `:443`), inspect the first TLS ClientHello and read
  its SNI before deciding where a connection goes.
- If SNI matches an enabled passthrough rule, relay the raw bytes to its
  backend:
  - Trojan and VLESS Reality: TCP stream relay.
  - Hysteria2: UDP datagram relay with per-client session mapping.
- If SNI does not match a passthrough rule, hand the connection to the existing
  `http.Server` TLS stack unchanged, preserving ACME HTTP-01/TLS-ALPN-01,
  certificates, gzip, WebSocket/SSE, Basic Auth, and host routing behavior.
- Manage passthrough rules through the existing config manager, admin API, and
  Web UI, with changes taking effect without restarting the process.

## Non-goals

- Terminating or inspecting TLS for Trojan/Reality/Hy2 traffic.
- Protocol-level validation of Trojan/Reality/Hy2 payloads.
- Changing the public port (clients still connect to `:443`).
- Supporting the same domain for both an HTTPS site and a passthrough rule.
- IP whitelist, traffic statistics, load balancing, or health checks.

## Constraints

- The first ClientHello is still available at the listener boundary; once
  `http.Server` calls `tls.Server`, it consumes the TLS handshake. The design
  must therefore read and buffer the ClientHello before handing the connection
  to `http.Server`.
- `httputil.ReverseProxy` only handles HTTP. Passthrough needs a separate
  stream path built on `net.Conn`/`net.PacketConn`.
- Existing certificates remain managed by `internal/cert` and selected by SNI
  through `cert.Manager.TLSConfig().GetCertificate`.
- Hysteria2 uses UDP/QUIC. A TLS ClientHello cannot be read from a UDP flow by
  the same TCP path, so UDP needs its own listener on the same numeric port.
- To avoid circular imports, stream handling lives in a new low-level package
  (`internal/stream`) that depends only on config/util; `internal/server`
  depends on it, mirroring `server -> proxy -> router -> config`.

## Approaches considered

### A. Separate TCP/UDP ports (rejected by partner)

Simpler SNI/UDP demux on dedicated ports, but clients would not use 443 and the
public entry would not match the requested single-domain front door.

### B. Shared 443 with SNI demux (chosen)

Wrap the HTTPS listener, peek the TLS ClientHello, and dispatch:

- passthrough domain -> raw TCP relay
- other SNI / non-TLS / ACME ALPN -> buffered connection returned to
  `http.Server`

UDP Hysteria2 is handled by a second listener bound to the same port number.
This keeps client configuration unchanged and limits the impact on existing
HTTPS behavior. The cost is a custom sniffing listener and careful handoff of
the pre-read bytes.

### C. Per-protocol ports without SNI (rejected)

No demux complexity, but it gives up domain-based routing and does not match
the goal.

## Design

### 1. Configuration model

Add a new top-level slice in `internal/config.Config`:

```go
type StreamRule struct {
    ID        string `json:"id"`
    Name      string `json:"name"`
    Domain    string `json:"domain"`
    Protocol  string `json:"protocol"` // "trojan" | "hy2" | "vless-reality"
    Target    string `json:"target"`   // host:port
    Enabled   bool   `json:"enabled"`
    CreatedAt int64  `json:"createdAt"`
    UpdatedAt int64  `json:"updatedAt"`
}
```

Default configs get an empty slice. `Clone` deep-copies the slice. Validation
adds:

- unique IDs
- normalized, non-empty `Domain`
- `Protocol` in the three supported values
- `Target` parseable by `net.SplitHostPort`
- no duplicate normalized domain across stream rules
- no normalized domain present in both stream rules and `Routes`
- no normalized domain present in both stream rules and any certificate domain
  (to avoid issuing/using a cert for a domain whose TLS is owned by a backend)

Route/certificate validation values are unchanged.

### 2. Live lookup

Add `internal/stream.Router` with `Replace([]*config.StreamRule)` and
`Lookup(rawSNI string) (*config.StreamRule, bool)`. Like `internal/router`, it
keeps an RWMutex-protected normalized-domain map and returns rule snapshots.
The config manager's `onChange` callback installs both the HTTP router and the
stream router, so edits in the admin UI take effect immediately.

### 3. TLS ClientHello demux on TCP 443

Create `internal/stream/sniff.go`:

- `PeekClientHello(conn net.Conn) (sni string, buffered net.Conn, err error)`
- Read only the TLS record header and ClientHello, with a read deadline and a
  bounded payload size.
- Parse SNI from the ClientHello extension list without terminating TLS.
- Return a `bufferedConn` that replays the already-read bytes on the first
  `Read`, and proxies `Write`, `Close`, `SetDeadline`, `LocalAddr`, `RemoteAddr`.
- If parsing fails, treat the connection as ordinary HTTPS and hand the
  buffered conn to `http.Server.Serve`; it will return the normal TLS error.
- Special case: ClientHello with ALPN `acme-tls/1` must always go to
  `http.Server`, even if SNI matches a passthrough rule, so TLS-ALPN-01
  issuance keeps working. (Passthrough domains are not supposed to have
  certificates, but this keeps existing ACME behavior deterministic.)

Implement a demux listener in `internal/stream`:

- `Listen(addr string, lookup func(string) (*config.StreamRule, bool))`
- Accept loop reads SNI, calls `lookup`, and:
  - match + TCP protocol (`trojan` or `vless-reality`): dial `rule.Target` with
    `net.Dialer{Timeout: ...}` and start bidirectional copy, with half-close
    support where possible.
  - no match: hand `bufferedConn` to the TLS `http.Server`.
- Relays must not hold router locks; all lookups return snapshots first.
- Log accept/dial/relay errors through the existing logger style, but do not
  log payload contents.

Integration with `internal/server.RunWithTLS`:

- Replace `http.Server` for `tlsAddr` with a custom `serveTLSWithSniff` path:
  create a `net.Listener` via `net.Listen("tcp", tlsAddr)`, wrap it in the
  demux handler, and call `srv.Serve(listener)` with the existing TLS config.
- Keep the HTTP `:80` server unchanged. ACME HTTP-01 challenge handling stays
  in the HTTP handler chain.
- Keep admin listener behavior unchanged.

### 4. Hysteria2 UDP relay

Because QUIC runs over UDP, add a UDP demux listener bound to the same port as
`TLSListen`:

- `ListenUDP(addr string, lookup func(string) (*config.StreamRule, bool))`
- On each incoming datagram, parse the initial QUIC/TLS ClientHello enough to
  extract SNI (QUIC long header + CRYPTO frame TLS ClientHello).
- If SNI matches a `hy2` stream rule, create or reuse a UDP session keyed by
  client address + rule ID, dial a UDP socket to `rule.Target`, and relay
  datagrams both ways. Sessions expire after an idle timeout (e.g. 30s).
- Unknown/unparseable UDP datagrams are dropped; they cannot be handed to the
  TCP `http.Server`. This is acceptable because the project has no other UDP
  service on 443.
- If no `hy2` rule exists, the UDP listener may still start; it simply drops
  packets. This avoids API/config-triggered listener restarts when rules
  change.

QUIC ClientHello parsing is intentionally minimal and version-tolerant for
QUIC v1; unsupported versions fall back to drop. Hysteria2 clients should be
configured to the standard QUIC version supported by their server.

### 5. Admin API

Add REST endpoints under `/api/streams`, using the same envelope and 404/405
translation as `/api/routes`:

- `GET /api/streams`
- `POST /api/streams`
- `GET /api/streams/{id}`
- `PUT /api/streams/{id}`
- `DELETE /api/streams/{id}`
- `POST /api/streams/{id}/enable`
- `POST /api/streams/{id}/disable`

Create/update inputs accept `name`, `domain`, `protocol`, `target`, `enabled`.
IDs and timestamps are generated by the server. Mutations go through
`ConfigManager.Mutate`, which validates and atomically persists the config,
then replaces both routers. Conflicting domains are rejected by validation and
return `400 INVALID_CONFIG`.

### 6. Web UI

Add a second navigation item, “Streams”, alongside “Routes”:

- Table: name, domain, protocol badge, target, enabled state.
- Create/edit form: name, domain, protocol select (`Trojan`, `Hysteria2`,
  `VLESS Reality`), target, enabled.
- Delete and enable/disable buttons.
- Show validation errors inline from the API response.

Keep the existing Lit + Vite structure and minimal styling. No new UI library.

### 7. Testing

Unit tests:

- config: stream validation, domain conflicts, clone behavior
- stream router: exact lookup, disabled rules, normalization, concurrency
- SNI parser: valid ClientHello, no SNI, malformed record, bufferedConn replay
- QUIC ClientHello SNI parser: valid v1, unsupported version
- API handlers: CRUD, enable/disable, conflict rejection

Integration tests (build tag `e2e`):

- Start gatego-proxy with a test TLS cert and one stream rule.
- TCP: connect with a crafted TLS ClientHello for a passthrough domain, verify
  raw bytes reach a fake TCP backend, not the HTTP handler.
- TCP: connect with a ClientHello for a normal HTTPS domain, verify the
  existing HTTPS route still serves an HTTP response.
- UDP: send a crafted QUIC initial for a hy2 domain, verify the datagram is
  relayed to a fake UDP backend.

## Risks and mitigations

- **ClientHello parsing bugs can break HTTPS.** Mitigation: fall back to
  `http.Server` on any parse failure; comprehensive parser tests; E2E for
  existing HTTPS.
- **Half-read ClientHello could block.** Mitigation: read deadlines and bounded
  buffer size.
- **QUIC version changes.** Mitigation: support QUIC v1 initially; unsupported
  versions are dropped, never misrouted. Document this limitation.
- **Config domain conflicts.** Mitigation: validation rejects duplicates
  across routes, certificates, and stream rules.

## Approval request

This design is ready for implementation after approval. The main tradeoff to
confirm is the UDP limitation: Hysteria2 support targets QUIC v1 ClientHello
parsing; unknown QUIC versions are dropped rather than guessed.
