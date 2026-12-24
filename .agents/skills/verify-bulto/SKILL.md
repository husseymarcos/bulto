---
name: verify-bulto
description: Launch a disposable Bulto instance (Laravel for Go + Inertia React) with seeded demo data and drive its web UI the way a buyer or admin does, through the preview_* browser tools plus a curl/Inertia helper, capturing screenshots, page JSON and DB rows as proof. Use when asked to verify, demo, or screenshot a Bulto change in the real app, not just in go test.
---

# Verify Bulto

Bulto is a private B2B wholesale catalog. Its surface is a **web UI** with three audiences:

- **Buyers** open a share link at `/c/{token}`. They can browse it, build a cart by packaging tier, and send a quote that opens WhatsApp. This side needs no login.
- **Admins and reps** sign in at `/login` and manage the workspace under `/admin/{workspace}`.
- **New accounts** register at `/register` and go through onboarding at `/bienvenida`.

The other surfaces are secondary. The JSON API has only `/api/version`, and the health check is `/up`. The console commands come from the binary itself (`bulto list`). This skill does not map them as features.

Everything runs through one helper, [`scripts/verify.sh`](scripts/verify.sh). Run it from anywhere inside the repo:

```sh
V=.agents/skills/verify-bulto/scripts/verify.sh
```

The feature map in [`features/README.md`](features/README.md) holds the recipes. Read the README, then the file for the feature you are proving.

## Launch

1. **Build once per code change.** Run `$V build`. It installs `node_modules` if missing and runs `npm run build`, which writes `public/build/.vite/manifest.json`; when no frontend file changed since the last build it keeps the existing one. It then runs `go build` into `~/.cache/verify-bulto/bin/<repo-hash>/bulto`. Each heavy step takes a slot in the machine-wide gate `~/.cache/bulto-heavy`, or a lock where that gate is not installed, because the host has 7.7 GB RAM. Don't wrap `$V build` in the gate yourself. Keep `GOFLAGS=-p=2` from `go env`. A cold Go build takes about 1 minute; the Vite build takes a few seconds.
2. **Start an instance.** Run `$V up` to pick a free port, or `$V up 8137` for a fixed one. Set `RUN_ID=<name>` beforehand to choose the id. The command:
   - creates `~/.cache/verify-bulto/runs/$RUN_ID/` with a fresh SQLite DB and an `env` file;
   - generates a throwaway `APP_KEY`;
   - runs `bulto migrate:fresh --seed -n`, which loads the `demo` seeder;
   - starts `bulto serve` in the background from the repo root, which it needs for `public/` and `resources/views`.

   The instance is ready when `/up` returns 200, `/login` returns 200, and the DB holds `admin@bulto.test` and link `demo-1-13a04e51`. It then prints:

   ```
   RUN_ID=20261218-163801-1234
   BASE=http://127.0.0.1:41237
   EVIDENCE=~/.cache/verify-bulto/evidence/20261218-163801-1234
   ```

   Export `RUN_ID` for every later `$V` call.
3. **Teardown** is `$V down`. See Cleanup.

Configuration comes only from the environment, written to the run's `env` file. The repo `.env` is ignored because the variables are set explicitly: `QUEUE_CONNECTION=sync`, `MAIL_MAILER=log`, `SMS_SENDER=log` and `INERTIA_SSR=false`. With the sync queue, queued jobs (catalog import, image optimize) run inline in the web process and no queue worker is needed. Mail goes to the server log (`$RUN_DIR/server.log`), including email-verification links for new registrations.

**Seed data** is deterministic (rng seed 7/42):

- workspace `Distribuidora Andina` at `/admin/1`, with WhatsApp `5491155550000`. Each member's `whatsapp_number` is a random faker phone that changes on every seed;
- users `admin@bulto.test` (admin), `vendedor@bulto.test` and `bruno@bulto.test` (reps), all with password `password`;
- price lists `Mayorista` (default) and `Revendedores`;
- 16 products in four categories (Ferretería, Limpieza, Bazar, Librería). Every product has the tiers `Unidad`, `Caja x12` and `Bulto x48`. `Esponja doble uso` and `Cuaderno tapa dura 84 hojas` are out of stock;
- 5 catalog links without a PIN: `demo-1-13a04e51` (`Catálogo general`), `demo-2-0c309318`, `demo-3-7bbcada9`, `demo-4-c718bb58` and `demo-5-590e2c48`;
- 126 quote requests and 60 days of catalog events.

**Isolation:** each run has its own port, DB, app key and cookie jar, so several runs can live side by side (`$V list` shows them). They still share the worktree's `public/build`, compiled binary and `storage/app/` (product image uploads and import files go there). Do not rebuild while another run is mid-proof, and delete uploads you created. Never drive a server you did not start. Developer `npm run dev` instances (`:8000` and Vite `:5173`) belong to the user.

## Doctor

Run `RUN_ID=… $V doctor`. It is read-only and prints one `ok` or `FAIL` per line, exiting non-zero on any FAIL. It checks:

- the pid is alive and owns the port (via `ss`);
- `/up` and `/login` return 200;
- the demo seed is present;
- the binary was built from the current `HEAD` and working-tree state, and the Vite build is newer than `resources/js` and `resources/css`. A mismatch prints `WARN`, which means you would be testing stale code: rerun `build`, then `up`.

Run doctor first whenever a page 404s, looks stale, or a step fails unexpectedly.

## Drive

**Primary: the `preview_*` browser tools** (the real user path, including React state and Inertia forms):

- Open the tab with `preview_open` using `url: "$BASE/..."` and `reuseExistingTab: false`, and keep the returned `tabId`.
- Locate elements with Playwright selectors on ARIA role and name, such as `role=button[name="Ingresar"]` and `role=textbox[name="Email"]`. The UI is in Spanish, so names are Spanish.
- When a name repeats, scope it: `[role=dialog] li:has-text("Caja x12") button`.
- For text inputs, use `preview_act` `type`, which fills without needing the element to be stable.
- Use `preview_wait_for` with `urlIncludes` or `text` after every navigation or submit, never a fixed sleep.
- Use `preview_evaluate` to read the DOM text of a region, for example `document.querySelector('[role=dialog]').innerText`. To read a page's Inertia props, fetch the same path with `$V http GET <path>`, which returns `{component, props, url}`.
- Sign in: go to `$BASE/login`, `type` into `#email`, `press` `Enter`, `type` into `#password`, and `press` `Enter` again (one question per screen). Wait for `urlIncludes: "/admin/"`.

**Secondary: HTTP through the helper**, for setup, cross-checks, or when no browser is available. It sends the same Inertia XHRs the React client sends, with a per-run cookie jar, the `X-XSRF-TOKEN` header and the current `X-Inertia-Version`:

```sh
$V login admin@bulto.test password           # prints "page: Admin/Dashboard url: /admin/1 user: admin@bulto.test"
$V http GET /admin/1/quotes > "$EVIDENCE/quotes.json"            # Inertia page JSON {component, props, url}; props.quotes.data, props.counts
$V http POST /c/demo-1-13a04e51/quotes '{"buyer_name":"X","buyer_phone":"11 5555-0000","items":[{"tier_id":1,"packs":1}]}'
$V db "select id,buyer_name,total_cents,status from quote_requests order by id desc limit 1"
```

`http` takes `METHOD PATH [json-body] [outfile]`, so pass an empty `''` body before an outfile on a GET. It prints `HTTP <status> <final-url> [redirect]` to stderr and the body to stdout. It follows redirects for GET and POST only. For PUT and DELETE it prints the 303 and its target without following them, because curl would replay the verb. `db` opens the run's SQLite read-only and prints one JSON object per row.

The HTTP path skips the React client, so it does not prove UI behavior. Use it to prove server behavior, or to read state a second way.

## Evidence

Write everything for a run to `$EVIDENCE` (`~/.cache/verify-bulto/evidence/$RUN_ID/`). Override the root with `VERIFY_EVIDENCE=<dir>` before `up`. Name files `<feature-id>-<step>.<ext>`.

- **Screenshots:** take them with `preview_snapshot` `save: true`, then copy the returned `screenshotPath` into `$EVIDENCE`. Take one for the action and one for the resulting state, not just the final screen.
- **Recordings:** use `preview_recording_start` / `preview_recording_stop` for multi-step journeys, and copy the returned path into `$EVIDENCE`.
- **State:** save page JSON from `preview_evaluate` or `$V http`, and side effects from `$V db` (rows in `quote_requests`, `catalog_links`, `products`, `catalog_events`).
- **Logs:** `$V down` copies `server.log` into `$EVIDENCE`.

Proof standards:

- Exercise the real user path: the buyer cart through the catalog UI, admin changes through the admin forms. Do not prove a feature by calling its endpoint directly when the feature is a UI.
- Verify side effects alongside what is visible. A quote is proven by a new `quote_requests` row with the right buyer, items and total, and by the admin `Pedidos` page listing it.
- The WhatsApp hand-off is real. After a successful quote, the tab navigates to `wa.me`, which redirects to `https://api.whatsapp.com/send/?phone=<rep phone>&text=...` on the public internet. Assert the `phone` value and the decoded `text`. You need nothing else from WhatsApp.
- No mocks. The external boundaries (mail, SMS) already log locally through `MAIL_MAILER=log` and `SMS_SENDER=log`.

## Cleanup

Run `RUN_ID=… $V down`. It kills the pid recorded by `up`, never by process name. It copies `server.log` into `$EVIDENCE` and deletes `~/.cache/verify-bulto/runs/$RUN_ID`, including the DB and cookies. Evidence is never deleted. Close any preview tab you opened with `t3_preview_close`. If a run created files under `storage/app/` (image uploads, imports), delete those files. The built binary in `~/.cache/verify-bulto/bin/` is reused across runs. Delete it only to force a clean build.

`$V list` shows leftover runs. Take down only the ones your session started.

## Helpers

`scripts/verify.sh <build|up [port]|doctor|login [email] [password]|http METHOD PATH [json] [outfile]|db SQL|down|list>`. Every command except `build`, `up` and `list` needs `RUN_ID` in the environment.

## Feature map

See [`features/README.md`](features/README.md). Keep it current with `/maintain-verification-skill` when routes or pages change.
