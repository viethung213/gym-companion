# Social transport status tests

`go test ./internal/social/transport/grpc` covers wrapped authorization errors, missing posts/comments, invalid requests, unknown persistence outcomes and existing Connect statuses. It verifies that the original error cause survives mapping. Unknown write failures remain Internal so clients cannot treat them as a definite rejection and replay automatically.

Run `make test-module MODULE=social` for module unit/integration/e2e coverage and `make test-all` for cross-module coverage. Both use the repository Docker test services. The mobile local Core must be stopped first because it shares the test Kafka broker/consumer groups.

The frontend `tests/local/social.spec.ts` separately exercises generated Social/Auth clients through the public gateway and a disposable local PostgreSQL database: visibility, ownership, follow convergence, comments/replies, pagination, reaction convergence, search and deletion. These checks do not prove production or physical-device behavior.

Privacy regressions are covered in Domain `TestFeedItemVisibleTo`, query `TestProfileFeedFiltersHiddenPosts`, `TestProfileFeedFailsClosedWhenFollowReadFails`, `TestActivityFeedHidesFollowedAuthorsPrivatePosts`, and SQLite transport E2E `TestE2E_HiddenPostInteractionsAreDenied`. Profile and activity lists filter content while preserving the underlying cursor; a page can therefore contain fewer visible items. Comments/reactions (both reads and writes) apply the same existing single-post access check at the gRPC boundary. This adds authorization reads; no schema or migration changes.
