# Versioned workout sets

- `domain/aggregate/set_version_test.go`: create at zero, update the observed version, reject stale/missing/negative versions without mutating the aggregate, keep set counters independent and advance the version for legacy writes.
- `application/command/log_set_version_test.go`: pass the expected version through the command transaction, return the committed version and preserve the legacy upsert path.
- `tests/e2e/set_version_test.go`: two concurrent native gRPC writes through the real module and PostgreSQL yield one success and one `ABORTED`; the detail API returns one versioned set. Updated rep values replace prior values, and removing reps removes persisted rows.
- `application/command/solo_tracking_persistence_test.go`: Arena completion and abort keep seconds in duration fields and repetitions in rep fields. An empty result completes without creating a set.

Run `make test-module MODULE=workout_execution` for the module. Contract/shared migration changes also require `make test-all` and `make lint`. Both Make test targets need Docker and the configured test infrastructure.

Apply `core/08-workout-set-version.sql` before serving this backend. It adds a non-null positive version with default 1, including existing rows. The new RPC is distinct from the legacy RPC so an older backend cannot silently ignore a version condition. The legacy RPC still accepts existing clients and increments versions on replacement.
