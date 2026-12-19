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
