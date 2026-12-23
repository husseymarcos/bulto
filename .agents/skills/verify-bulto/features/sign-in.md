# Sign in and session

Admins and reps sign in with an email and password to reach their workspace dashboard. A wrong password shows an error and keeps them on the login page. Logging out returns them to `/login`.

## Sub-features

- `login-admin` takes `admin@bulto.test` to `/admin/1`, with the full admin nav.
- `login-rep` takes `vendedor@bulto.test` to `/admin/1` with the rep's view.
- `login-invalid` keeps a wrong password on `/login` with an error under the password.
- `logout` makes the `Cerrar sesión` button end the session.

## How to get to it (user POV)

- Open `$BASE/login`, or follow any redirect from an `/admin` URL when signed out.
- The `Cerrar sesión` button sits at the bottom of the admin sidebar. Below 1024px wide there is no sidebar: open the bottom bar (`Abrir menú`), tap `Más` if it shows, tap the `Cerrar sesión` icon and confirm in the sheet that opens.

## Driving it with preview + verify.sh

Preconditions:

- A fresh `$V up` with `$V doctor` all `ok`.

Steps:

- **Open login.** Call `preview_open` with `url: "$BASE/login"` and `reuseExistingTab: false`. The page asks one question at a time and starts with `¿Con qué email ingresás?`.
- **Admin login.** `type` `admin@bulto.test` into `#email` and `press` `Enter`, then `type` `password` into `#password` and `press` `Enter`. Call `preview_wait_for` with `urlIncludes: "/admin/1"`. The heading `Dashboard` and the nav links `Productos`, `Links`, `Pedidos`, `Analítica`, `Miembros` and `Importar` are present.
- **Logout.** Click `role=button[name="Cerrar sesión"]`. The URL returns to `/login`.
- **Rep login.** Repeat the login with `vendedor@bulto.test`. Compare the nav links with the admin's and record the difference.
- **Bad password.** Log in with `admin@bulto.test` and `wrong`. The URL stays `/login` and `El email o la contraseña no coinciden.` appears under the password field.
- **HTTP cross-check.** Run `$V login admin@bulto.test password`. It prints `page: Admin/Dashboard url: /admin/1 user: admin@bulto.test`.
- **Proof.** Save a screenshot of the dashboard after login (`sign-in-admin.png`) and of the error state (`sign-in-invalid.png`) in `$EVIDENCE`.

## Gotchas

- On `/login`, `preview_act` `click` on the `Ingresar` button or on the inputs times out with "element is not stable": the auth layout keeps animating. Use `type` for the fields and `press` `Enter` to submit.
- `/login` is throttled to 20 POSTs per minute per client.
- The rep's nav and the actions a rep may take have not been mapped yet. Record what you observe the first time you run `login-rep`, and update this file.
