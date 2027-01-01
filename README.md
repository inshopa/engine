# Inshopa Engine

The Go module `inshopa.ir/engine` provides the shared commerce packages under
`core/`. Both Inshopa and the independent server use the Go module.
The server lives in `cmd/engine`. It owns its PostgreSQL database and can
run without an Inshopa account. The installer only creates backend files.

## Start with Docker Compose

Use Linux on amd64 with Node.js 22.18 or later and Docker Compose.
The installer generates independent management and storefront keys and a database password.

```sh
npx create-inshopa@latest my-store
cd my-store && docker compose pull
# Review engine.json before starting the services.
docker compose up -d
docker compose run --rm engine shops
```

For direct image use, take `compose.yaml`, `engine.example.json` and `filer.toml`
from [the template](packages/create-inshopa). Copy the example to
`engine.json`, generate distinct random management and storefront keys and a database password
(at least 32 random bytes each), and store the password in `pg_password`.
Keep the credentials outside source control. Use file mode 0600 and set
`ENGINE_UID` and `ENGINE_GID` to the file owner's numeric IDs. The installer
performs these steps on Linux. Keep all generated secrets across restarts.

The 0.4.0 installer points both the migration and API services at
`git.inshopa.ir/inshopa/engine:0.4.0`. Set `INSHOPA_ENGINE_IMAGE` to
override this reference for both services.
A fresh installation runs `engine migrate` before `serve`. The two persistent
volumes contain the database and media. The local object network is private.
SeaweedFS uses LevelDB and has no exposed ports. To use an external bucket,
configure its server-side endpoint, region, bucket and credentials in JSON.
The server checks bucket access and tries to create a missing bucket.

## Configure a shop

The application binds to loopback port 8080 by default. `GET /health` checks
database access. `ENGINE_PORT` sets the published Compose port. Set
`publicURL` to the externally accessible Engine origin for real gateway returns.
On the host use `ENGINE_CONFIG` for the JSON path, `ENGINE_ADDR` for the listen
address and `ENGINE_DATABASE_URL` for PostgreSQL. The container uses its
password file and `PGDATABASE` instead. `serve` includes the Worker.
Use `worker` for a separate process with the same configuration.

- `shops.default` configures the first shop. Run `engine shops list` to see its persistent UUID. Set `shopId` in the SDK before creating another shop. For a second shop run
  `docker compose run --rm engine shops create --name "Second shop"`.
  Add an entry named with the returned UUID in `shops` with its own key. Restart Engine after editing
  JSON. When multiple shop records exist, requests must specify `X-Shop-ID`.
- Configure `cities` as a map from province ID to allowed city IDs. Set
  `shipping.OriginProvince` and `OriginCity` from that map. Use `local` for
  origin-only delivery or `iran` for configured cities. Fees and prices use IRR.
- For built-in OTP sign-in, set `smsKey` and a positive numeric `smsTemplate`
  under `shops.<id>` in the private `engine.json`. Each shop uses its own credentials.
  In source builds after 0.4.0, you can set `"smsProvider": "smsir"` alongside
  those fields. SMS.ir is the only supported provider and the default when
  the field is omitted. An unknown, empty or null value prevents startup.
  **Omit the field on Engine 0.4.0**, which rejects unknown settings. The
  0.4.0 installer template therefore leaves it out.
- Local Google sign-in uses `google.clientID`, `clientSecret` and `redirectURI`. Bind the
  returned state to the initiating browser on the server. An unverified
  account needs a phone verification before checkout. The optional password
  remains valid across OTP sign-ins. Sessions expire after 24 hours.
  For recovery, sign in with SMS and set a new password. Changing the password
  ends other sessions for this buyer in this shop. Password login allows ten
  attempts per phone and shop in a 15-minute window.
  The shared Go [auth rules](core/auth) use host-selected policies. Engine
  retains bcrypt credentials and its own per-shop identity records.
- For custom or managed sign-in set `identityIssuer` to the trusted issuer
  used by your server. Only a trusted backend should hold the shop key.
  It can manage products, issue buyer sessions and record manual refunds.
  Keep Engine calls on the server. Check shop staff permissions before
  calling management functions. Never forward arbitrary browser JSON or paths.

### Shop limits in the local source

Under `shops.<id>` in `engine.json`, for example, set

```json
{ "limits": { "products": null, "imagesPerProduct": 6, "storageBytes": 104857600 } }
```

Omit `products` for 500 or set a positive integer. Explicit `null` removes the shop-wide product ceiling. A single batch is still limited to 500. The default image count is 10 per product. The byte budget defaults to zero (unlimited). It counts catalog media and files accepted through `store.storage.upload` for this shop. Unrelated files written directly to the bucket are outside this calculation. The dashboard reads these values from Engine. Zero in its usage response denotes an unlimited product or storage allowance. Cloud plan limits are independent.

This configuration requires an image built from this source. Do not copy new fields into the published 0.4.0 config.

## Optional commerce events

Requires the current Engine source with the shared events table in `001_initial.sql`
and the matching server SDK. Engine 0.4.0 rejects the new setting. Apply
the database migrations before starting the updated server and worker.
Omit `events` for local operation with no webhook. To opt in, add this
fragment inside one shop in private `engine.json` and restart its workers.

```json
{
  "events": {
    "endpoint": "https://shop.example.com/api/commerce-events",
    "secret": "<replace with an independent random secret of at least 32 bytes>"
  }
}
```

Use a distinct secret per shop. Keep it on the servers. Pass the persistent
shop ID from `engine shops list` to the SDK even for `shops.default`.
Expose `store.handleEvent(request)` from `@inshopa/api-client/backend` on
the configured POST route. Use HTTPS (loopback HTTP for local tests).
The receiver verifies the signature and shop and calls your `events.applyOnce`.
In one database transaction, insert the receipt keyed by `(shop, id)` and
schedule the local effect only for a new receipt. Return normally on a duplicate.
Throw on failure so Engine retries.

Each event contains `id`, `shop`, `type`, `resource` and `created`. The resource
is the order ID for `order.paid` and `order.delivered` or the variant ID for
`inventory.low`. A restock can start a new low-stock episode with a fresh ID.
The worker signs `event.v1.<unix-seconds>.<raw-body>` with HMAC-SHA256
and sends the time and hex signature in `X-Engine-Time` and `X-Engine-Signature`.
Keep clocks within 60 seconds. Acknowledge with HTTP 200 and JSON `{"id":"<event-id>"}`.
A lost response can produce another delivery with the same ID. Delivery order
is not guaranteed. Checkout never waits on the endpoint. Removing the endpoint
pauses pending deliveries. Restoring the same URL resumes them. A different URL
does not receive the old backlog, and events created without a destination
stay local.

## Buyer storefront

Use the [storefront API](storefront/openapi.json) for catalog, cart, shipping,
checkout, payment attempts, orders, cancellation and refund requests.
Use Engine 0.4.0 and `@inshopa/api-client` 0.7.0 together.
No new database migration is needed for this change.

1. In the private `engine.json`, set `shops.<local-id>.storefrontKey` to an
   independently generated secret of at least 32 random bytes encoded as
   base64url. Restart the matching server. Omitting it disables storefront
   access for that shop. Never reuse `key` or send either key to a browser.
2. On the site server set `X-Shop-ID` to the configured local ID and
   `Authorization: Bearer <storefrontKey>`. Supply the buyer's local session in
   `X-Session-Token` for signed-in calls. Keep sign-in and logout on the
   trusted backend. Use one client per request.
3. Read the commerce UUID from `GET /v1/storefront`. Use that UUID in
   `/v1/me/carts/{shopId}`. Change one variant with
   `PUT /v1/me/carts/{shopId}/items/{variantId}` and `{"quantity":2}`.
   Use DELETE on that item to remove it. Only DELETE on the cart clears
   the whole cart. Reuse an Idempotency-Key only for the same purchase.

## Seller management

Engine 0.4.0 and `@inshopa/api-client` 0.7.0 support dashboard pairing.
Verify the release before using the public installer. The management API uses
`/v1/shops/{shopId}` and the selected shop's Bearer key. Keep the key and
upload tokens in server code. A conflicting `X-Shop-ID` is rejected.

```ts
import { createStore } from "@inshopa/api-client/backend";

const store = createStore({
  engine: { baseUrl: process.env.ENGINE_URL!, apiKey: process.env.ENGINE_API_KEY! },
  shopId: process.env.ENGINE_SHOP_ID!,
});
const admin = store.management;
const { product } = await admin.createProduct({
  title: "Notebook", status: "draft", price_irr: 1200000, stock_available: 10,
});
await admin.updateProduct(product.id, {
  title: "Lined notebook", expected: { title: product.title },
});
const detail = await admin.getProduct(product.id);
```

Use `storefront.listProducts()` from the matching Storefront SDK for the public listing. Seller reads include drafts.
Use `storefront.createRefundRequest` to open a request. Seller approval records a decision.
Use `record_return` only for an externally completed transfer. Do not record
the same payment twice via `store.refund`. Both paths count against the charge.
Shipping defaults are imported once. The operator provisions gateway secrets.
Binding a replacement version requires a configured provider. Keep previous
credentials under `previousGateways[provider]` while earlier attempts are open.

## Optional seller dashboard

This source adds a pairing protocol for a customer-hosted storefront and Engine. It requires a matching dashboard release and SDK with `verifyDashboard`. Engine 0.2.0 and SDK 0.5.0 predate this protocol. Unpaired shops make no dashboard calls. The operator keeps the database, object store, buyer sessions, API keys, gateway secrets and worker. Authorized management requests and responses including images pass through Inshopa's web server.

1. Use matching migration and API images. The standalone host baseline includes pairing, request receipts, upload ownership and audit attribution.
2. Serve Engine behind a public HTTPS origin on port 443. A fixed path prefix is allowed if the proxy strips it before forwarding `/v1`. Serve the verification route below on the shop's verified storefront hostname. Use the same Engine shop as checkout with its separate management credential. An internal Engine origin can differ from its public proxy base.
3. In the corresponding empty Inshopa shop, select an external storefront. Under **تنظیمات ← سایت اختصاصی**, enter the public Engine base without `/v1` and start pairing. A team member with API-key permission can initiate the request. The owner verifies the code and approves the destination.
4. Obtain the platform Ed25519 **public** key from the trusted platform operator (32 bytes, unpadded base64url). Export it as `INSHOPA_DASHBOARD_PUBLIC_KEY` in the operator shell. Use the local ID from the first command. Check the displayed platform shop, endpoint and local shop before typing `yes`. Pass the one-time code to the owner privately. Never put the code or challenge on the command line. The challenge expires in ten minutes, with at most five failed verification attempts.

```sh
docker compose run --rm engine shops list
docker compose run --rm -e INSHOPA_DASHBOARD_PUBLIC_KEY engine dashboard pair --shop "$SHOP_ID"
docker compose run --rm engine dashboard status --shop "$SHOP_ID"
```

For two shops on a single Engine, use one instance per site on the server. Select the instance from the trusted site configuration. Both sites can register the same public Engine base. Pair each local ID separately.

```ts
import { createStore } from "@inshopa/api-client/backend";

const shop = (shopId: string, apiKey: string) =>
  createStore({ shopId, engine: { baseUrl: process.env.ENGINE_URL!, apiKey } });

export const clothing = shop(process.env.CLOTHING_ID!, process.env.CLOTHING_KEY!);
export const digital = shop(process.env.DIGITAL_ID!, process.env.DIGITAL_KEY!);

// POST /.well-known/inshopa-dashboard on the clothing storefront.
// The digital site's handler uses digital.verifyDashboard instead.
export const POST = (request: Request) => clothing.verifyDashboard(request);
```

The owner checks the authenticated shop and capabilities, then confirms. Use the panel's connection check after changing gateway or storage configuration. A request that times out can have committed. Inspect the resource before retrying and keep the original idempotency key and payload for supported operations.

To revoke on the Engine, run `docker compose run --rm engine dashboard revoke --shop "$SHOP_ID"`. This invalidates local grants and pending codes. The panel owner can also revoke independently during an outage. Existing external commerce stays external. Reconnect by pairing the same shop again, including after rotating the platform issuer key or the Engine shop key. A move to another database with different identity requires a separate data transfer.

## Built-in storefront on Inshopa

The source after 0.4.0 adds `storefront-v1`. The host baseline includes the required link and session fields. Existing dashboard-only connections keep their scope.
Choose the built-in storefront in the seller panel and pair from the same
operator CLI described above. Check that the CLI reports built-in access.
There is no website proof file for this mode. The server verifies the
destination against a signed probe. Inshopa hosts the theme, blog, pages and
editorial assets. Buyer requests pass through Inshopa Next.js to this Engine.
Keep the Engine and its PostgreSQL and product storage online.

Choose `buyerAuth` inside the selected shop in `engine.json` before pairing.

- `managed` (default) accepts a verified Inshopa identity at exchange. The
  remaining requests use an Engine session for this link and hostname.
- `built-in` requires `smsKey` and `smsTemplate`. The optional `smsProvider` defaults to `smsir`. Enable Google only with
  credentials and an exact `https://<shop-host>/auth/engine/callback` redirect.
  A buyer must verify a mobile number before purchasing.
- `custom` requires a trusted HTTPS `buyerEndpoint` and a separate
  `buyerSecret` of at least 32 characters. Use the SDK's `createBuyerAuthHandler`
  in your server and allow exactly the paired callback. The provider must
  consume each code once. Changing the identity mode requires pairing again.

The [delegated operations](dashboard/storefront.openapi.json) extend the
[shared storefront](storefront/). A browser never gets the delegation or
Engine key. For delegated attempts, register the active shop host with each
gateway and allow `/payments/engine/{link}/{attemptId}` there. Engine owns
verification and reconciliation. Keep direct gateway receipts such as Bale
on Engine. Revoking disconnects both the dashboard and built-in commerce.
Restore the original instance and pair the same shop again. Do not start a
second managed catalog or change the destination during pending payments.

## Database upgrades

**Pre-launch source, 2026-12-31.** Use a fresh database for this baseline. The installer and image versions above describe published releases. Do not point an existing installation at this source if its schema history differs. The runner rejects incompatible history and never resets an operator database. The following upgrade procedure only applies between compatible images.

### Upgrade an existing Compose installation

**Local source after 0.4.0.** The server operator checks the upgrade path for the entire instance. The CLI checks release identity, compatibility and database status before replacing `.env` or stopping Engine. A missing release identity, a different baseline or a configuration generation change requires manual review. Do not run a direct upgrade from the earlier schema into this pre-launch baseline. All shops on the same instance share the interruption. After restart the owner can retest the dashboard connection to refresh the version.

Use the official Compose project with its local PostgreSQL, storage and
embedded worker. In the existing store directory, run `npx create-inshopa upgrade`
with installer 0.3.1 or later. Older installers interpret `upgrade` as a
directory name. Check that the npm version is at least 0.3.1 before using
the latest release.

```sh
npm view create-inshopa@latest version
npx create-inshopa@latest upgrade
```

**Breaking change for existing storefronts.** Before upgrading from 0.3.x
or earlier, prepare the site server with `@inshopa/api-client` 0.7.0 and move
buyer commerce to `/storefront` via `/server`. Generate a separate random
`storefrontKey` for each shop (32 random bytes encoded as hex) in the private
`engine.json`. Configure the matching key on the site server. Switch the site
with Engine. The upgrade preserves existing configuration and does not
generate missing keys. New 0.4.0 projects generate both keys automatically.
Keep the management key for `/backend` only. Never expose either key to browsers.

Installer 0.4.0 targets Engine 0.4.0. Leave PostgreSQL and storage running.
Unset shell overrides for `INSHOPA_ENGINE_IMAGE` and `COMPOSE_ENV_FILES`.
Allow a short interruption for all shops on this instance. The CLI pulls
the version pinned in its bundled template, persists the image for both
services in the project's `.env`, stops the API and embedded worker, runs
the migration, starts the API and checks the local `/health` endpoint.
It preserves the generated configuration, credentials and volumes. A
healthy installation already at the target version stays online.

A failed pull leaves the current service and pin intact. A failed migration
leaves the API stopped. Inspect `docker compose logs --tail 50 migrate engine`,
resolve the cause and retry the upgrade. A failed health check can occur
after commit. Do not downgrade the image to undo schema changes.
Upgrade the SDK separately. Use the manual procedure below for custom
images, separate workers or direct binary deployments.

### Manual migration

Edit the [shared baseline](commercepg/migrations/001_initial.sql) for commerce and the [host baseline](internal/database/migrations/001_initial.sql) for standalone identity, jobs, dashboard pairing and host bindings. The runner installs both in one transaction. Rebuild generated queries with sqlc 1.31.1 when affected.

Run these commands using the same database configuration as the service.

```sh
engine migrate status
engine migrate dry-run
engine migrate apply
engine migrate status
```

Status exits nonzero on pending or changed history. Dry-run rolls the installation back. Repeated apply against the same baseline preserves existing data. Stop on any mismatch. Keep the existing installation with its matching binary until a separate transition has been planned.

### Upgrade a Go application

In the directory containing `go.mod`, check `go list -m -versions inshopa.ir/engine`. Replace `vX.Y.Z` with a published, retrievable module tag whose requirements you reviewed. An image version does not prove a Go tag exists.

```sh
go get inshopa.ir/engine@vX.Y.Z
go mod tidy
go test ./...
```

Review dependency and schema changes, test the host adapters against a disposable database, then rebuild and deploy your own application. The dashboard can only read the connected runtime. It cannot inspect private module files or unpaired applications.

## Release identity

For a release image, pass `--build-arg ENGINE_VERSION=X.Y.Z` to the Docker build with the same numeric version as the image tag. Check the image with `docker run --rm --network=none IMAGE release`. For a running standard service, use `docker compose exec -T engine /engine release`. The signed dashboard manifest reports the same runtime. A development build without a release version cannot trigger an update notice.

Both schema inputs and the operator configuration generation determine compatibility. Bump that generation in `internal/database/database.go` when SDK, credentials or Compose changes require manual preparation. Use the same tested image in the installer template. The panel only advertises a verified image and installer pair. It never starts updates.

## Payment configuration

A custom endpoint has its own gateway identifier. Engine records `custom` for a live integration and `custom_sandbox` when `sandbox` is true. Keep the provider ID distinct from built-in gateway identifiers. A DigiPay ticket is for redirection. Verified tracking identifies the charge used by the delivery worker.

Configure each provider under `shops.<id>.gateways` using
[the Go fields](internal/host/gateway.go). Omitted providers are disabled.

| Provider key | Settings and result |
| --- | --- |
| `zibal`, `zarinpal`, `payping`, `parsian` | `Merchant` holds the merchant ID, token or PIN. Sandbox applies to Zibal and Zarinpal. |
| `sadad`, `pasargad`, `irankish`, `behpardakht` | Set the corresponding `Sadad`, `Dorsa`, `IranKish`, `Mellat` credential object. Post the returned form fields when present. |
| `snapppay`, `digipay`, `torobpay` | Supply `Snapp` and its `BaseURL`, `Digi`, or `Torob` credentials. |
| `bale` | Set a distinct bot `Secret`. The authenticated bot posts an empty JSON object to `/bale/{shop}/{attempt}` for invoice data, then sends payload, receipt, currency and amount to the same endpoint. |
| `saman` | Local simulation only, with `Sandbox` true. |
| Custom key | Set `Endpoint` and `Secret` to match the SDK handler. Set `Inquiry`, `Cancel` and `Refund` true only for implemented operations. |

Set `Sandbox` explicitly for test connections. Only Zibal (merchant `zibal`), Zarinpal, SnappPay Stage, Bale test, Saman mock and separately named custom integrations accept it. Zibal rejects that test merchant in live mode. A custom endpoint cannot take a built-in identifier. Unsupported combinations fail during configuration validation before bootstrap.

For SnappPay Stage use `Sandbox: true` and the explicit HTTPS `BaseURL` supplied by the provider for testing. A production URL is not a Stage default. The operator must check that any alternative hostname belongs to the intended environment. API endpoint selection and validation of the returned payment page are separate checks. Test fixtures never establish provider availability.

Keep provider bindings stable for outstanding attempts. A callback goes to
`/return/{shop}/{attempt}`. Confirmation depends on provider evidence.
An ambiguous initiation is never automatically repeated. Inspect unresolved
attempts in the seller order list. A Zibal callback can recover a lost
track ID by inquiry. Staff can also call `store.recoverZibal(attempt, trackID)`
for an already verified payment. The merchant, order, track ID and amount must match.
When an adapter has no inquiry path,
manual investigation is required. Manual refund confirmation records an
external outcome and does not transfer money. The private platform's
dashboard, billing, data transfer and Sync are separate from this host.

## Core library

- Import `inshopa.ir/engine/core` for transaction and settlement coordination.
- Use `core/catalog`, `core/inventory`, `core/orders` and `core/payments`
  for commerce operations. The caller implements the storage and policy interfaces.
- Keep the calling application's access checks and transactional effects
  bound to each attempt. Contact external services outside retryable transactions.

## Checks

From this repository run `go test -race ./...`, `go vet ./...` and
`go list -deps -test ./...`. The contract tests use only the public Go
packages and the standard library. They require no database or application server.
