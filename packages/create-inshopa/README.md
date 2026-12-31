# create-inshopa

Create a standalone [Inshopa Engine](https://inshopa.ir/engine) backend on Linux
amd64 with Node.js 22.18 or later and Docker Compose.

```sh
npx create-inshopa@latest my-store
cd my-store && docker compose pull
```

Review `engine.json`, then run `docker compose up -d`. Once the services
have started, check `http://127.0.0.1:8080/health`. The API listens on
loopback by default. Keep `engine.json` and `pg_password` private and
preserve both files across restarts.

See the [shop configuration guide](https://git.inshopa.ir/inshopa/engine/src/branch/main/README.md#user-content-configure-a-shop)
for shipping, sign-in and payment provider settings.

## Upgrade

**Local source after 0.4.0.** The server operator checks the upgrade path for the entire instance. The CLI checks release identity, compatibility and database status before replacing `.env` or stopping Engine. A missing release identity, a different baseline or a configuration generation change requires manual review. Do not run a direct upgrade from the earlier schema into this pre-launch baseline. All shops on the same instance share the interruption. After restart the owner can retest the dashboard connection to refresh the version.

From the existing Compose directory, run `npx create-inshopa upgrade` with
installer 0.3.1 or newer. Older installers create a directory named `upgrade`.
Use `npm view create-inshopa@latest version` to check before running
`npx create-inshopa@latest upgrade`.

**Breaking change for existing storefronts.** Before upgrading from 0.3.x
or earlier, prepare the site server with `@inshopa/api-client` 0.7.0 and move
buyer commerce to `/storefront` via `/server`. Generate a separate random
`storefrontKey` for each shop (32 random bytes encoded as hex) in the private
`engine.json`. Configure the matching key on the site server. Switch the site
with Engine. The upgrade preserves existing configuration and does not
generate missing keys. New 0.4.0 projects generate both keys automatically.
Keep the management key for `/backend` only. Never expose either key to browsers.

Installer 0.4.0 targets Engine 0.4.0. Keep PostgreSQL and storage running.
The CLI pulls the official image and sets `INSHOPA_ENGINE_IMAGE` in the
project's `.env`. It briefly stops all shops on this instance, runs migrations,
starts Engine and checks health. Store settings, keys and volumes stay in
place. On migration failure the API stays stopped. Check
`docker compose logs --tail 50 migrate engine`, fix the cause and retry.
For custom deployments and separate workers, follow the
[manual upgrade guide](https://git.inshopa.ir/inshopa/engine/src/branch/main/README.md#user-content-database-upgrades).
