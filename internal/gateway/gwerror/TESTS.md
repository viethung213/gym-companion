# Gateway error tests

- Native gRPC over TLS/HTTP2 receives the intended status and UTF-8 error message.
- Gateway failures map to gRPC trailers, including auth, quota and upstream errors.
- JSON and gRPC-Web requests keep the existing HTTP/JSON response contract.

Run: `go test ./internal/gateway/gwerror`.
