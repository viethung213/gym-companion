# FITAI HTTPS edge: deployment record

Observed 01/12/2026 UTC on the authorized VPS `180.93.42.156`. Only the new TLS edge and its certificate renewal scheduler were installed. Existing gateway/Core/AI containers, images and start times remained unchanged. No database, account, SSH, firewall or existing published-port changes were made.

## Installation

- Directory: `/opt/fitai-tls`; Compose project: `fitai-tls`.
- Tracked `compose.yml`, `http.conf`, `grpc.conf`, `renew.sh` and validation files were copied to this directory. Installed systemd units use `/opt/fitai-tls` instead of the template checkout path.
- `acme-http` owns port 80; `edge` owns port 443. Both ports were free before installation. HTTP serves ACME challenges only; other HTTP paths return 404.
- The edge forwards exclusively to public `fitai-gateway:8000` on `fitai-network`. It does not forward to the trusted internal ingress on 8002 or admin on 8001.
- Nginx image digest: `sha256:a8b39bd9cf0f83869a2162827a0caf6137ddf759d50a171451b335cecc87d236`.
- Certbot 5.4.0 image digest: `sha256:c23159d30afdd9c97960578aa4654f5901de6cae394958f894074dedd55e599d`.
- Staging issuance succeeded in separate `fitai-tls-staging_certificates` / `fitai-tls-staging_acme-state` volumes, sharing only the challenge webroot. Its container was limited to 512 MiB / 0.5 CPU. Staging certificates were never mounted by the edge.
- Production certificate uses the IP SAN and short-lived profile. Initial observed expiry: **08/12/2026 07:59:06 UTC**. Renewal will change the initial certificate fingerprint retained in the local validation report.
- ACME accounts were registered without an email address; no contact address was supplied. Private keys remain in server-side Docker volumes and were not copied to the repository, workstation or app.

## Checks performed

Local `sh infra/gateway/tls/validate.sh` passed with a scratch-only Windows path translation wrapper for Docker bind mounts. An initial WSL invocation could not find Docker; a second invocation without path translation failed to mount the file. The final invocation tested both actual Nginx configurations successfully.

On the VPS:

```sh
cd /opt/fitai-tls
docker compose -f compose.yml config --quiet
docker compose -f compose.yml run --rm --no-deps edge nginx -t
docker compose -f compose.yml --profile tools run --rm certbot renew \
  --dry-run --non-interactive --no-random-sleep-on-renew
systemctl show fitai-tls-renew.service -p Result -p ExecMainStatus
systemctl show fitai-tls-renew.timer -p ActiveState -p NextElapseUSecRealtime
```

All passed. The simulated renewal succeeded; the installed real renewal service returned `Result=success`, `ExecMainStatus=0` and validated/reloaded Nginx. The timer is active every six hours with up to 15 minutes jitter, persisted across downtime. It does not restart application containers.

An external Node HTTP/2 diagnostic verified the standard TLS trust chain, IP hostname and ALPN `h2`, with no custom CA or verification bypass:

| Read-only probe | Observed result |
| --- | --- |
| Native `AuthService/GetJWKS` | HTTP 200, `application/grpc`, trailer `grpc-status: 0` |
| Connect `AuthService/GetJWKS` | HTTP 200, `application/json` |
| Native `ProfileService/GetProfile` without bearer | HTTP 401, JSON error; denied |
| Public request with synthetic `X-Internal-Token` | HTTP 403, JSON error; denied |
| Existing gateway/admin loopback health | Both HTTP 200 after installation |

Public JWKS are public signing keys, not account credentials. Probes made no business writes. The retained workstation evidence is `scratch/fitai-mobile-start/https-probe.txt` alongside `probe-https.mjs` and `validation.txt`.

## Remaining gates

The deployed gateway is the existing image digest `sha256:55b63cc69992b1311042a2b6648fa9262e84f3017e64f4dfcb50e0a9b6a502db`. Its native error branches still return JSON/HTTP errors rather than native gRPC status framing. TLS deployment does not deploy the locally tested gateway fixes, workout versioned-write migration/RPC or workout ownership/start fix. Core startup executes migrations and seeds; a Core rollout requires reviewing schema compatibility, backups and rollback before starting a new binary against production data.

Authenticated login/refresh, versioned workout writes, real mobile bidi/cancellation, WebTransport behavior, physical-device acceptance, gRPC-Web browser CORS and web BFF migration have **not** been validated against this endpoint. Existing public plaintext ports 8000/8001 remain unchanged. Do not close them until dependent callers are migrated and reviewed. External renewal-failure/expiry alert delivery still needs configuration; systemd status/journal are currently the operational evidence, not proof of notification delivery.

## Routine operation and rollback

```sh
cd /opt/fitai-tls
docker compose -f compose.yml ps
systemctl list-timers --all fitai-tls-renew.timer
journalctl -u fitai-tls-renew.service --since '2 days ago'
```

If rollback is needed, stop only the newly installed edge and scheduler:

```sh
systemctl disable --now fitai-tls-renew.timer
systemctl stop fitai-tls-renew.service
cd /opt/fitai-tls
docker compose -f compose.yml stop edge acme-http
```

This removes HTTPS availability but leaves the original application stack running on its original ports. Preserve certificate/state volumes and deployment files for recovery. Do not use volume deletion, Docker pruning, database reset or the application's general deployment script to roll back this isolated edge.
