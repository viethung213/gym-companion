# Native gRPC HTTPS edge

Deployed to VPS `180.93.42.156` on 01/12/2026 as an isolated edge, installed at `/opt/gym-companion/tls` since 03/12/2026. The edge exposes TLS on 443, forwards native gRPC over HTTP/2, and forwards existing Connect/gRPC-Web requests and WebSocket upgrades (the solo-match referee fallback) over HTTP/1.1 to the gateway. Public native/Connect reads, TLS verification and renewal checks passed; authenticated mobile flows and backend rollout remain separate gates. See [operations and observed limits](OPERATIONS.md).

Before rollout, verify ownership/access to the VPS, free inbound ports 80/443, firewall rules, gateway container/network, backups and the exact gateway image digest. Do not expose the admin port through this edge.

## Certificate bootstrap

Run from the backend repository on the VPS after reviewing the deployment:

```sh
docker compose -f infra/gateway/tls/compose.yml up -d acme-http
docker compose -f infra/gateway/tls/compose.yml --profile tools run --rm certbot certonly \
  --non-interactive --agree-tos --email "$ACME_EMAIL" --cert-name fitai-gateway \
  --preferred-profile shortlived --webroot --webroot-path /var/www/certbot \
  --ip-address 180.93.42.156
docker compose -f infra/gateway/tls/compose.yml up -d edge
```

Use Let's Encrypt staging in a separate test deployment/volume first. A staging certificate is not trusted by Android. Do not disable TLS verification in the app.

IP certificates expire after roughly six days. Schedule `renew.sh` every six hours using the VPS scheduler and alert on renewal failures/certificate expiry. The script reloads Nginx only after successful renewal and configuration validation. Test renewal, native bidi and existing web RPCs before setting `EXPO_PUBLIC_RPC_URL=https://180.93.42.156` and migrating the web server's `FITAI_RPC_URL` to the TLS endpoint.

For a systemd VPS checked out at `/opt/gym-companion`, the service/timer files are ready for review. After certificate bootstrap, install them with:

```sh
sudo install -m 0644 infra/gateway/tls/fitai-tls-renew.service infra/gateway/tls/fitai-tls-renew.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now fitai-tls-renew.timer
sudo systemctl start fitai-tls-renew.service
sudo systemctl list-timers fitai-tls-renew.timer
```

Check `journalctl -u fitai-tls-renew.service` and connect failures/expiry to the VPS monitoring system. The VPS installation uses `/opt/fitai-tls` in both unit paths; the timer is enabled and its first service run succeeded. External alert delivery remains unconfigured. Change the unit paths if the checkout is elsewhere.

Local/CI syntax validation: `sh infra/gateway/tls/validate.sh`. This uses a disposable self-signed certificate, starts no public server and requests no ACME certificate. It requires Docker Compose, Python 3 and OpenSSL. The gateway image workflow runs it before Go tests and publishing.

After the web migration succeeds, bind gateway ports 8000/8001 to loopback or close public access with the VPS firewall. Keep gateway access from the edge on the Docker network. Do not claim the rollout complete while web authentication still traverses public plaintext HTTP.

Sources: [Let's Encrypt IP certificates](https://letsencrypt.org/2026/01/15/6day-and-ip-general-availability), [Certbot IP/webroot requirements](https://letsencrypt.org/2026/03/11/shorter-certs-certbot).

## Credentials

| Existing configuration | Mobile use |
| --- | --- |
| DB/JWT/internal secret/provider client secret | Server only; never copy into mobile/public env |
| Google/Firebase project | Reuse project; register each Android package and signing certificate |
| Google Web client ID | Can serve as the backend audience; Android OAuth registration is still required |
| Facebook App ID | Reuse after adding Android package/key hash configuration |
| Android keystore | Reuse only for the same existing app; otherwise create and retain its first signing key |

The repository's development example secrets are not production credentials. Signed EAS builds and real provider login remain unverified until the project, Android registrations and signing credentials are configured.
