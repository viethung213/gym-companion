# Local native mobile fixture

This loopback-only server uses generated gRPC services behind the production HTTP/2 proxy. All accounts, notification messages, settings and achievements are synthetic UI/transport data. It is not a production store, and does not validate real business authorization, database persistence, rewards, push delivery or gateway rollout.

`TestFixtureNativeRPCsOverTLSProxy` covers auth, seeded profile, UTF-8, interactive bidi and early status/cancellation. `TestFixtureActivityOverNativeTLS` adds:

- Bearer rejection for inbox/wallet reads, followed by authenticated generated RPCs through TLS.
- A 23-message inbox split into pages of 20 and 3, individual read acknowledgment and mark-all across unloaded messages.
- Notification settings round trip, including explicit false flags and clearing both quiet-hour values.
- XP, streak, locked/unlocked badges, lossless int64 FitCoins above JavaScript's safe integer range and personal leaderboard standing outside the top list.

Run `go test ./internal/gateway/testsupport/mobilefixture`, `make test-module MODULE=gateway` and the repository's full checks before committing changes. Tests start their own isolated TLS servers. The manual UI server is started with `go run ./cmd/mobile-fixture -output <owned-directory> -listen 127.0.0.1:8443 -ready <owned-directory>/fixture.json`.

Each server start creates a new CA. Rebuild the isolated Android e2e UI variant against that public CA; do not disable verification, put fixture accounts into production or ship the fixture CA in a preview/production APK. Android artifact isolation checks remain mandatory after switching back to preview.
