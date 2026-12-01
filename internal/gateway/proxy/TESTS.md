# Proxy tests

- Native gRPC exchanges bidi messages over TLS/HTTP2 before the request is half-closed.
- The gateway forwards to h2c Connect handlers without changing the protocol.
- UTF-8 payloads, terminal trailers and upstream gRPC status survive the proxy.
- Trailers-only native responses retain status, binary details and repeated metadata; Connect and gRPC-Web responses are unchanged.

Run: `go test ./internal/gateway/proxy`.
