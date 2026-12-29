# Inshopa Engine

The Go module `inshopa.ir/engine` provides the shared commerce packages under
`core/`. Both Inshopa and the independent server use the Go module.
The server lives in `cmd/engine`. It owns its PostgreSQL database and can
run without an Inshopa account. The installer only creates backend files.

## Start with Docker Compose

Use Linux on amd64 with Node.js 22.18 or later and Docker Compose.
The installer generates a project with its own shop key and database password.

```sh
npx create-inshopa@latest my-store
cd my-store && docker compose pull
# Review engine.json before starting the services.
docker compose up -d
docker compose run --rm engine shops
```

For direct image use, take `compose.yaml`, `engine.example.json` and `filer.toml`
from [the template](packages/create-inshopa). Copy the example to
`engine.json`, generate a unique random shop key and database password
(at least 32 random bytes each), and store the password in `pg_password`.
Keep the credentials outside source control. Use file mode 0600 and set
`ENGINE_UID` and `ENGINE_GID` to the file owner's numeric IDs. The installer
performs these steps on Linux. Keep both generated secrets across restarts.

The local 0.2.0 installer targets both the migration and API services to
`git.inshopa.ir/inshopa/engine:0.2.0`. Set `INSHOPA_ENGINE_IMAGE` to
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
- Local sign-in uses the shop's `smsKey` and numeric `smsTemplate` for SMS.ir.
  Google uses `google.clientID`, `clientSecret` and `redirectURI`. Bind the
  returned state to the initiating browser on the server. An unverified
  account needs a phone verification before checkout. The optional password
  remains valid across OTP sign-ins. Sessions expire after 24 hours.
- For custom or managed sign-in set `identityIssuer` to the trusted issuer
  used by your server. Only a trusted backend should hold the shop key.
  It can manage products, issue buyer sessions and record manual refunds.
  Keep Engine calls on the server. Check shop staff permissions before
  calling management functions. Never forward arbitrary browser JSON or paths.
- Buyer calls use JSON POSTs at `/v1/{action}` with the shop's Bearer key
  and `X-Session` where required. The server SDK keeps these calls separate
  from [seller operations](management/openapi.json).

## Seller management

This checkout targets Engine 0.2.0 and `@inshopa/api-client` 0.5.0.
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

Use `store.products()` for the public listing. Seller reads include drafts.
Use `buyer.requestRefund` to open a request. Seller approval records a decision.
Use `record_return` only for an externally completed transfer. Do not record
the same payment twice via `store.refund`. Both paths count against the charge.
Shipping defaults are imported once. The operator provisions gateway secrets.
Binding a replacement version requires a configured provider. Keep previous
credentials under `previousGateways[provider]` while earlier attempts are open.

## Database upgrades

The shared SQL source is [commercepg/migrations](commercepg/migrations).
Append numbered SQL there and regenerate the adapter with sqlc 1.31.1.
Host identity, jobs, credentials and object storage remain local.
Run these commands using the same database configuration as the service.

```sh
engine migrate status
engine migrate dry-run
engine migrate apply
engine migrate status
```

Status exits nonzero on pending or changed history. Dry-run executes the
conversion and rolls it back. Stop the previous API and worker before an
upgrade. The upgrade retains displaced tables in `engine_previous` and maps
old identifiers per shop. Missing historical information such as media
metadata, option definitions for multiple variants or incomplete order
snapshots blocks conversion. Review the reported shop and record, supply
verified data and rehearse the conversion on an isolated copy. Never edit
released SQL to bypass these checks. A failed transaction leaves the original
records authoritative. After commit use a reviewed repair or a verified restore.

## Payment configuration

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
