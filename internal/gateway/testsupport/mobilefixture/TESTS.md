# Native mobile transport fixture

The fixture uses a temporary CA, real TLS/HTTP2, the production gateway proxy and generated gRPC services. Synthetic login/search/stream responses test the Android bridge; they do not prove production authentication, database behavior or model quality.

Profile RPCs provide a seeded synthetic profile and retain edits for mobile onboarding UI checks. This fixture is not a replacement for production profile validation or persistence tests.

- `TestFixtureNativeRPCsOverTLSProxy`: native Go gRPC verifies the temporary CA, sends bearer metadata, decodes UTF-8, receives bidi replies before closing input and rejects unauthenticated logout.
- `TestFixtureRejectsExternalListener`: the fixture cannot bind a non-loopback address.

Run `go test -race ./internal/gateway/testsupport/mobilefixture` or `make test-module MODULE=gateway`.

Manual Android use: `go run ./cmd/mobile-fixture -output <temporary-parent> -listen 127.0.0.1:8443 -ready <ready.json>`. The readiness file contains the public CA path and local URL. Keys stay in memory. Keep this process running during the e2e app build/run; a new process generates a new CA. The Android emulator reaches this listener at `https://10.0.2.2:8443`.
