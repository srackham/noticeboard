# Noticeboard — Design

Noticeboard is a web application that displays world clocks on a public clocks page and lets an administrator manage the clocks and the page's appearance.

- **Language:** Go
- **HTTP:** standard library `net/http` (no web framework)
- **Database:** SQLite via `database/sql` and the pure-Go `modernc.org/sqlite` driver
- **Web UI:** HTMX with server-rendered HTML fragments
- **Executable:** `noticeboard`
- **Tooling:** mise (environment and tasks)
- **Deployment:** on a VPN (section 4.3)

Reference mock-up: [`docs/time-display.png`](time-display.png)

---

## 1. Goals and scope

**In scope**

- A public home page showing a fixed 3×3 grid of world clocks (at most nine enabled clocks), in 24-hour `HH:MM` format.
- The UTC clock is shown in red; all other clocks are shown in green.
- A public exchange rates page showing the base-currency value of each configured currency, using rates from Open Exchange Rates.
- An administration settings page, open to everyone to view, for the clock display settings (title, colours, refresh interval), the exchange-rate settings, the ship schedule, and the table page size. Administrator login is required to change any settings.
- The `clocks`, `xrates` and `ships` tables through a paginated explorer with their raw columns, Open and Delete per row, built on a generic table layer (section 5.3). This is where the clocks are managed (add, edit, enable/disable, reorder, delete).
- Scheduled exchange rate and ship schedule updates, and an Update Now action for each, on the settings page.
- Run as a web server, or as a desktop-style app window with `serve --launch`; `open [--addr ADDR]` opens an already-running clocks page without starting a server.

**Out of scope (for now)**

- Notices or messages other than clocks, exchange rates and the ship schedule. The project README mentions the original GSM_Display application; this version covers those displays.
- Localisation. The UI is English only.
- Functional (end-to-end) tests. The markup is made Playwright-friendly, but no Playwright tests are written in this phase.
- TLS, login throttling and multiple users. The app runs on a VPN (section 4.3).

## 2. Architecture

A single Go binary using only the standard library for HTTP and `database/sql` for storage. There is no web framework and no PocketBase.

- **Routing:** the standard `ServeMux` (Go 1.22 method patterns, such as `POST /tables/{table}/{id}`) serves all routes. Handlers render `html/template` fragments, and HTMX swaps them into the page.
- **SQLite:** `database/sql` with `modernc.org/sqlite`, a pure-Go translation of SQLite. The driver is imported blank and opened as `"sqlite"`. The data file is `./noticeboard.db` by default (`--db`), opened with the rollback journal (`journal_mode=DELETE`, not WAL) and a 5-second busy timeout so that `set admin` can run while the server is running.
- **No CGO:** no C compiler is needed. The binary builds with `CGO_ENABLED=0`, and cross-compiles with `GOOS`/`GOARCH` alone.
- **Schema migrations:** numbered SQL files in `migrations/`, embedded and applied in order, each in its own transaction. The applied version is stored in `PRAGMA user_version`. Migrations are forward-only: after a deployment, a schema change goes in a new numbered file. Before the first deployment, earlier migrations may be folded into `0001_init.sql`; that holds the initial schema, `0002_xrates.sql` adds the exchange-rate cache and settings, `0003_ships.sql` adds the ship schedule, `0004_timezone_sort_gaps.sql` spaces the clock sort values, `0005_rename_timezones_to_clocks.sql` renames the clocks table and its time zone column, and `0006_local_timezone.sql` adds the `local_timezone` setting. Startup refuses a database whose `user_version` is higher than the newest migration the binary knows.
- **Authentication:** one admin account in the database, passwords hashed with bcrypt, and server-side sessions (section 4).
- **Logging:** an audit log of logins, admin changes and table exports, in a text file (section 4.4).
- **Embedded assets:** templates, CSS, JavaScript, `htmx.min.js` and the DSEG7 font are embedded with `go:embed`, so the binary is self-contained.
- **Time zones:** the IANA database is embedded with `import _ "time/tzdata"`, so zone lookups work without a system zoneinfo (Windows has none).
- **Dependencies (runtime):** `modernc.org/sqlite`, `golang.org/x/crypto/bcrypt` and `golang.org/x/term` (no-echo password prompt). Tests may also use testify (section 11).

### 2.1 Layout

```
noticeboard/
├── main.go                 # subcommands: serve [--addr --db --log --launch], open [--addr], set admin/rates-key [--db]; --help
├── launch.go               # desktop mode: browser app-mode
├── assets.go               # go:embed for templates/ and static/
├── internal/
│   ├── db/                 # open SQLite (modernc.org/sqlite), run migrations
│   ├── clock/              # pure time logic: format time, colour class (no I/O)
│   ├── clocks/             # clocks table: repository and validation
│   ├── settings/           # settings singleton: read, validate, update
│   ├── xrates/             # Open Exchange Rates fetch, cache, page and scheduler
│   ├── ships/              # Port of Tauranga CSV fetch, cache, parser and scheduler
│   ├── paging/             # page arithmetic: Clamp, LastPage (no I/O)
│   ├── admintable/         # generic table pages: contract, registry, adapters
│   │   ├── table.go        # Table interface and its types
│   │   ├── errors.go       # ErrNotFound, FieldErrors, Refused
│   │   ├── region.go       # zone drop-down grouped by region
│   │   ├── registry.go     # All(db): the registered tables
│   │   ├── clocks.go       # the clocks adapter over internal/clocks
│   │   ├── xrates.go       # the xrates adapter over internal/xrates
│   │   └── ships.go        # the ships adapter over internal/ships
│   ├── auth/               # admin account, password hashing, sessions
│   ├── auditlog/           # text audit log, capped at 1000 lines
│   └── web/                # HTTP handlers and rendering
│       ├── clocks.go       # GET /apps/clocks (page or poll fragment), GET / (redirect)
│       ├── xrates.go       # GET /apps/xrates
│       ├── admin_auth.go   # login, logout, session middleware
│       ├── admin_table.go  # generic table pages: /tables/{table}
│       ├── admin_settings.go
│       └── middleware.go   # security headers, body size limit, audit logging
├── migrations/             # numbered schema migrations; migrations.go embeds them
├── templates/              # html/template files (embedded), including tables.html and xrates.html
├── static/
│   ├── fonts/              # DSEG7Classic-Bold.woff2, DSEG-LICENSE.txt
│   ├── css/app.css
│   └── js/
│       ├── htmx.min.js
│       └── app.js          # 422 swap rule, stale indicator
├── docs/
│   ├── DESIGN.md
│   └── time-display.png
├── .gitignore
├── mise.toml
└── README.md
```

### 2.2 Server behaviour

- **Startup:** open the database (creating and migrating it if absent) and the audit log, then listen. Once listening, delete every session, so an admin login from a previous run does not survive a restart. A listen failure (for example, port in use) exits with status 1 and leaves the running server's sessions alone.
- **Exchange rate and ship schedule updates:** after listening, a scheduler for each checks the configured local `HH:MM` times and refreshes its cache when due; the settings page's Update Now actions refresh them on demand. Both schedulers stop during graceful shutdown.
- **Shutdown:** on SIGINT or SIGTERM, stop accepting connections, let in-flight requests finish for up to 5 seconds, then exit with status 0.
- **Timeouts:** `http.Server` sets `ReadHeaderTimeout` to 10 seconds.
- **Body size:** request bodies are limited to 64 KiB with `http.MaxBytesReader`.
- **Response headers:** every response carries `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY` and `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'`. The inline style is needed only for the CSS custom properties (section 6.2). No inline scripts are used.
- **Clock:** the clocks page shows the host's time. The host clock must be kept accurate, for example with NTP.

## 3. Data model

SQLite tables, created by the embedded migrations (section 2.1). There is **no REST API**: all data is read and written by server-side handlers, so nothing is exposed to anonymous clients beyond the rendered clocks page.

Stored date/times (`xrates.updated_at` and the `ships` times) are wall times in the `local_timezone` setting, or the server's local zone when that setting is blank (section 3.2), `yyyy-mm-dd hh:mm`, to the minute. No zone is stored, so a wall time that falls in a daylight-saving overlap is ambiguous, and changing the server zone does not rewrite existing values. Values typed into the administration forms may use any of the accepted input forms (section 5.3); they are stored in this canonical form.

### 3.1 `clocks`

One record per clock.

| Field      | Type    | Constraints                                                                                                                                                                                                                                                                                                                                                                                                                                      |
| ---------- | ------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `id`       | INTEGER | primary key, autoincrement (used in routes)                                                                                                                                                                                                                                                                                                                                                                                                      |
| `label`    | TEXT    | required, trimmed, 1–60 characters, unique (`CHECK`, `UNIQUE`)                                                                                                                                                                                                                                                                                                                                                                                   |
| `timezone` | TEXT    | required, unique, IANA zone ID (e.g. `Australia/Sydney`); checked in Go with `time.LoadLocation`, which must not return an error. The empty string and `Local` are rejected. SQLite cannot validate zone names. The `clocks` form offers a drop-down of the zones in the embedded database (`internal/clocks/zonenames.txt`), grouped by region. Legacy aliases (the IANA `backward` links, such as `Asia/Calcutta`) are left out; `UTC` is kept |
| `enabled`  | INTEGER | `0` or `1`, default `1` (`CHECK`)                                                                                                                                                                                                                                                                                                                                                                                                                |
| `sort`     | INTEGER | required, unique; defines display order (ascending); new clocks take max + 1                                                                                                                                                                                                                                                                                                                                                                     |

- Disabled clocks are hidden on the public clocks page but remain in the `clocks` table.
- The table was renamed from `timezones` by `0005_rename_timezones_to_clocks.sql`, which also renamed its `zone` column to `timezone`.
- The clocks page is a fixed 3×3 grid, so at most nine clocks may be enabled. Creating a clock, or enabling a disabled one, is refused when nine are already enabled. SQLite cannot express this rule, so the application enforces it. Disabled clocks have no limit.
- Deleting a clock is a hard delete.

### 3.2 `settings`

A singleton: exactly one row, enforced by `CHECK (id = 1)` and created by the initial migration. The application reads and updates it. It is never created or deleted through the UI.

| Field                | Type    | Default               | Constraints                                                                               |
| -------------------- | ------- | --------------------- | ----------------------------------------------------------------------------------------- |
| `id`                 | INTEGER | `1`                   | always `1`                                                                                |
| `title`              | TEXT    | `World Clocks`        | trimmed, max 80 characters; blank hides the header                                        |
| `refresh_seconds`    | INTEGER | `5`                   | 1–60 (`CHECK`)                                                                            |
| `colour_background`  | TEXT    | `#d9d9d9`             | `#rrggbb` (`CHECK` with `GLOB`)                                                           |
| `colour_label`       | TEXT    | `#4169e1`             | `#rrggbb`; label bar background, and the title text colour                                |
| `colour_clock`       | TEXT    | `#228b22`             | `#rrggbb` (non-UTC clocks)                                                                |
| `colour_utc`         | TEXT    | `#b22222`             | `#rrggbb` (UTC clock)                                                                     |
| `table_page_size`    | INTEGER | `20`                  | 5–100 (`CHECK`); rows per page in the administration tables                               |
| `table_poll_seconds` | INTEGER | `5`                   | 1–59 (`CHECK`); how often the administration table pages poll for changes                 |
| `login_timeout`      | REAL    | `15`                  | 0.1–1440 (`CHECK`); minutes without user activity before a signed-in admin page signs out |
| `local_timezone`     | TEXT    | `''`                  | IANA zone of stored date/time timestamps; blank means the server's local zone             |
| `base_currency`      | TEXT    | `NZD`                 | ISO 4217 code the displayed amounts are calculated against                                |
| `currency_codes`     | TEXT    | `USD,AUD,CNY,EUR,JPY` | comma-separated codes; the public page lists them sorted by code                           |
| `xrates_schedule`    | TEXT    | `01:00`               | comma-separated `HH:MM` local times; empty disables automatic updates                     |
| `ships_schedule`     | TEXT    | `01:00`               | comma-separated `HH:MM` local times; empty disables automatic updates                     |
| `rates_key`          | TEXT    | `''`                  | Open Exchange Rates app ID; set only by `noticeboard set rates-key`                       |

- `table_page_size` applies to every administration table page (section 5.3). It is edited on the settings page, in the settings form's "Tables" fieldset.
- `login_timeout` is the idle log-out period of the signed-in admin pages (section 4.2). It is edited on the settings page, in the settings form's "General" fieldset, and may be fractional, such as `1.5` minutes. The pages receive it in whole seconds as `data-idle-timeout` while the visitor is signed in.
- `local_timezone` is edited on the settings page, in the settings form's "General" fieldset, and is the zone of the stored `xrates` and `ships` date/time timestamps. Blank, the default, means the server's local zone. "Local" is not accepted because it is not a fixed zone. Changing it does not rewrite timestamps already stored; the audit log always uses the server's own zone.
- `base_currency`, `currency_codes` and `xrates_schedule` are edited in the settings page's "Exchange Rates" fieldset. `rates_key` is never rendered and is changed only from the command line.
- `ships_schedule` is edited in the settings page's "Ships" fieldset.
- Colours are accepted in either case and stored in lowercase.
- Label text is fixed white. It is not a setting.
- The colour defaults are approximations taken by eye from the mock-up and must be checked on the real display.
- The `CHECK` constraints hold even if rows are edited with an external SQLite client. The application also validates input to give friendlier error messages.

### 3.3 `admins`

The single administrator account (section 4.1). `CHECK (id = 1)` limits the table to one row. It is created or replaced only by the `noticeboard set admin` command, never through the UI.

| Field           | Type    | Constraints                                                                                                                            |
| --------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `id`            | INTEGER | always `1`                                                                                                                             |
| `username`      | TEXT    | required; one or more printable characters with no white space; trimmed and lower-cased before storing and before lookup (section 4.1) |
| `password_hash` | TEXT    | bcrypt hash; plaintext passwords are never stored                                                                                      |

### 3.4 `sessions`

Server-side login sessions (section 4.2).

| Field        | Type | Constraints                                                                                   |
| ------------ | ---- | --------------------------------------------------------------------------------------------- |
| `token_hash` | TEXT | primary key; hex-encoded SHA-256 of the session token, so the database holds no usable tokens |

Sessions have no expiry column: a row exists only while the session is live (section 4.2).

### 3.5 Seed data

The initial migration (`0001_init.sql`) creates:

- the `settings` record with the defaults above;
- nine clocks matching the mock-up, all enabled:

| Order | Label            | Time zone           |
| ----- | ---------------- | ------------------- |
| 1     | UTC              | `UTC`               |
| 2     | New Zealand      | `Pacific/Auckland`  |
| 3     | India            | `Asia/Kolkata`      |
| 4     | Melbourne/Sydney | `Australia/Sydney`  |
| 5     | China            | `Asia/Shanghai`     |
| 6     | Canada           | `America/Vancouver` |
| 7     | Philippines      | `Asia/Manila`       |
| 8     | Russia           | `Europe/Moscow`     |
| 9     | Ukraine          | `Europe/Kyiv`       |

The mock-up labels the red clock "G.M.T.". This design uses "UTC" to match the requirement.

The mock-up is a single moment, not a specification. Zones are IANA IDs, so daylight saving applies automatically. The mock-up matches Vancouver only during PDT (UTC−7) and Kyiv only during summer time (UTC+3). New Zealand (+12) and Sydney (+10) are on standard time. The values therefore correspond to a date between about April and September. The Canada zone is an assumption.

### 3.6 `xrates`

A cache of the latest Open Exchange Rates data. The updater clears the table and inserts one row for each configured currency plus the base currency. The `id` column exists so the generic administration table layer can address a row; the rate logic uses `currency_code`.

| Field           | Type    | Constraints                                                            |
| --------------- | ------- | ---------------------------------------------------------------------- |
| `id`            | INTEGER | primary key, autoincrement (used by the administration table page)     |
| `updated_at`    | TEXT    | required; the fetch time as server-local wall time, `yyyy-mm-dd hh:mm` |
| `rate`          | REAL    | required, positive; units of `currency_code` per 1 USD                 |
| `currency_code` | TEXT    | required, unique; three uppercase letters                              |

- The public page lists the configured currencies sorted by currency code.
- Column 2 is `rate[currency] / rate[base]`; column 3 is `rate[base] / rate[currency]`.
- A configured currency with no stored row shows `—`.
- A failed fetch leaves the previous rows untouched. A successful fetch replaces every row.
- Manual edits through `/tables/xrates` are temporary: the next update clears them.
- The public page polls `/apps/xrates` every 60 seconds, so a scheduled update refreshes both the table and the `Updated at` status. The status is swapped out of band.

### 3.7 `ships`

A cache of the Port of Tauranga shipping CSV feed at <http://www.port-tauranga.co.nz/shippingcsv.php>. The updater clears the table and inserts every usable row from the feed. The `id` column exists so the generic administration table layer can address a row.

| Field        | Type    | Constraints                                                                                            |
| ------------ | ------- | ------------------------------------------------------------------------------------------------------ |
| `id`         | INTEGER | primary key, autoincrement (used by the administration table page)                                     |
| `updated_at` | TEXT    | required; the feed's generation time (its `Date` column) as server-local wall time, `yyyy-mm-dd hh:mm` |
| `ship_name`  | TEXT    | the feed's `Vessel Name`                                                                               |
| `imo`        | TEXT    | the feed's `IMO`                                                                                       |
| `arrives_at` | TEXT    | the feed's `Arrives`, server-local wall time, or empty                                                 |
| `departs_at` | TEXT    | the feed's `Departs`, server-local wall time, or empty                                                 |
| `berth`      | TEXT    | the feed's `Berth` (not always a number, such as `SEA`)                                                |
| `agent`      | TEXT    | the feed's `Agent`                                                                                     |
| `cargo`      | TEXT    | the feed's `Cargo` (the feed uses `-` for none)                                                        |
| `last_port`  | TEXT    | the feed's `Last Port`                                                                                 |
| `next_port`  | TEXT    | the feed's `Next Port`                                                                                 |

- The feed's date and time columns are local times at the port (Pacific/Auckland); they are converted to the server's local wall time, like `xrates.updated_at`.
- The feed has section titles (`In Port`, `Expected Arrivals`, `Departed Vessels`), repeated header rows and blank lines. Only lines whose first field is a feed time are data; the rest are ignored.
- The feed is not quoted CSV: it appends a trailing comma to every line and `Last Port`/`Next Port` can contain commas, such as `BINTULU, SARAWAK`. After stripping the trailing comma, the two ports are split at the first comma followed by a non-space character, so `BINTULU, SARAWAK,NAPIER` gives `BINTULU, SARAWAK` and `NAPIER`.
- A data line with fewer than eight fields, or with an unreadable `Date`, `Arrives` or `Departs`, is skipped and counted in the log. A blank `Arrives` or `Departs` is allowed.
- Rows are kept in feed order. Duplicate vessels in the feed are kept: they are different visits.
- A failed download, an empty feed, or a store failure leaves the previous rows untouched; a successful parse replaces every row in one transaction.
- Manual edits through `/tables/ships` are temporary: the next update clears them.

## 4. Administration and authentication

### 4.1 Admin account

- The application has one administrator account, stored in the `admins` table (section 3.3). No account is seeded.
- The operator creates or replaces it from the command line:

  ```
  noticeboard set admin USERNAME
  ```

  The username is the login identifier, and the operator chooses it. A valid username is a string of printable characters with no white space: one or more characters, each one printable, and none of them a space, tab, line break or other white-space character. Non-ASCII letters are allowed, and so is an email address such as `joe@example.com`. Surrounding white space is trimmed, and the username is lower-cased, before it is stored. The login form normalises input the same way, so usernames are not case-sensitive. `set admin` rejects an invalid username before it asks for the password.

- `set admin` creates the database file and runs migrations if the file does not exist (section 8).
- Replacing the account deletes all of its sessions, so existing logins end.
- The command prompts for the password. Input is not echoed (`golang.org/x/term`), and the password must be entered twice to confirm. If the two entries differ, the command exits with status 1 and changes nothing. The password is never a command-line argument, so it does not appear in shell history.
- The password must not be empty. It is hashed with bcrypt (`golang.org/x/crypto/bcrypt`) at `bcrypt.DefaultCost`. bcrypt uses only the first 72 bytes, so the command rejects passwords longer than 72 bytes (bytes, not characters).
- While no admin exists, the login page shows a hint with this command.

**Consequences:**

- There is no built-in database dashboard. The operator can inspect the SQLite file with any SQLite client.
- There are no other users or roles.

### 4.2 Login and session

1. `GET /login` renders the form (username and password) with a Cancel link beneath Log in that returns to the previously displayed page using browser history, falling back to `/apps/clocks` when there is no previous page. Like all admin forms, it is an HTMX form (see CSRF below). The form carries a hidden `next` field: the page the browser came from, taken from the request's `Referer` header and kept only when it is a path on this site (the scheme and host must match the request, the path must start with `/`, and `/login` is refused). Without one it holds `/settings`.
2. `POST /login` normalises the username (section 4.1), looks up the admin and checks the password with `bcrypt.CompareHashAndPassword`. If the username does not match, the server still runs the comparison against a dummy bcrypt hash, so the response time does not reveal which usernames exist. A failure returns HTTP 422 with the message "Username or password is incorrect.", for both a wrong username and a wrong password. A username that contains white space cannot match, so it gets the same message.
3. On success the server generates 32 random bytes (`crypto/rand`) and sends them base64url-encoded in a cookie named `noticeboard_session`. It stores the hex SHA-256 of the token in `sessions`. The cookie has no `Max-Age`, so the browser drops it when its session ends; it has `HttpOnly`, `SameSite=Strict` and `Path=/`, and `Secure` when the request arrived over TLS (`r.TLS != nil`). The response carries `HX-Redirect` to the form's `next` page, so the browser returns to the page the login was started from; when there is no previous page, or it is not a page on this site, that is `/settings`. A failed login re-renders the form with the same `next` value, so a retry still returns there. Several sessions may be active at once.
4. `POST /logout` deletes the session row, expires the cookie (`MaxAge=-1`) and responds `200` with the menu's `Log in` item. The form swaps its own list item (`hx-target="closest li"`, `hx-swap="outerHTML"`), so the menu changes to Log in and the page the visitor was on stays put: logging out does not redirect.
5. Sessions have no server-side expiry. A session ends on logout (point 4), when the admin account is replaced, and when the server starts, which deletes every session row so a restart requires a fresh login.
6. While signed in, the admin pages sign out a browser after a period without user activity. The period is the `login_timeout` setting in minutes (default 15, section 3.2), passed to both pages in whole seconds as the `data-idle-timeout` attribute on their `<body>`; `app.js` then sends `POST /logout` with `HX-Request` and opens `/login`. The pages omit the attribute when the visitor is not signed in, so reading a public page does not start an idle log-out. The server session is ended first because `/login` redirects a signed-in visitor to `/settings`, so a plain redirect would not log anyone out. An idle log-out does redirect; only the menu's Log out button keeps the page. A successful menu logout answers the `htmx:afterRequest` event, which clears the idle timer, so the page left on screen does not open `/login` later on.

**Public pages and protected actions:** the settings page (`GET /settings`), the grid page (`GET /tables/{table}`), its export, and the full record pages (`GET /tables/{table}/new` and `GET /tables/{table}/{id}`) are public. Reading them needs no session, and the sidebar shows a Log in link instead of Log out when the visitor is not signed in. A session is required for every change: the settings `POST`, and the table `POST` and `DELETE` requests. The old `GET /tables/{table}/{id}/edit` route redirects to `GET /tables/{table}/{id}` with its query string. The login and logout routes keep their own rules (the login page is public; logout needs a session).

**Middleware** wraps the protected routes. It reads the cookie, hashes the token, and accepts it only if a `sessions` row exists. Otherwise:

- an HTMX request receives `401` with `HX-Redirect: /login`, so pressing Save on a record page, Delete, Update Now or Save Settings while signed out sends the browser to the login page;
- any other request receives `303` to `/login`.

A request to `/login` with a valid session is redirected to `/settings`.

**CSRF:** Admin mutating requests (`POST`, `DELETE`) must include the `HX-Request` header. HTMX sends it automatically, and a cross-site form cannot set it. Every admin form is an HTMX form, including login and logout, so the rule applies uniformly. Combined with `SameSite=Strict`, this blocks cross-site form submission. The admin pages therefore require JavaScript.

### 4.3 Deployment and security scope

The application runs on a VPN, so the design relies on the network for protection:

- Plain HTTP only; there is no TLS. `--addr` should be set to an address reachable only over the VPN. The default is loopback.
- No login throttling or lockout.
- Hardening is limited to section 2.2.

### 4.4 Audit log

- `internal/auditlog` appends to the file given by `serve --log` (default `./noticeboard.log`).
- One line is written for each login attempt, successful or not; each `POST` or `DELETE` request under `/login`, `/logout`, `/settings` or `/tables/...`, including failed ones; and each `GET /tables/{table}/export` download. Other `GET` requests are not logged. Passwords are never logged.
- Each audit line has the form `<server-local time, yyyy-mm-dd hh:mm> <client IP> <METHOD> <path> <status> [detail]`. The client IP is the host part of `r.RemoteAddr`; proxy headers are not trusted.
- A completed action carries a detail: `login ok <username>` or `login failed <username>`, `logout ok`, `settings saved` (with `; rates updated` or `; ships updated` after a successful Update Now), `created <table>`, `updated <table> id=<id>`, `deleted <table> id=<id>`, or `exported <table>.<format> (<n> rows)`.
- Audit records are written with the same standard-library `log` mechanism as the application's own messages (`auditlog.Logger.SetOutput`), so both go to stderr and the file through one output.
- The application's own `log` messages (scheduler failures, unreadable CSV rows, request errors) carry Go's `yyyy/mm/dd hh:mm:ss` prefix instead of the audit fields, so the two kinds of line are easy to tell apart.
- The file holds at most 1000 lines, audit lines and application lines together. When a new line would exceed that, the oldest lines are removed.
- If the file cannot be written, the error is printed to stderr and the request is still handled.

## 5. Routes

### 5.1 Public

| Method | Path           | Purpose                                                                                                                            |
| ------ | -------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| GET    | `/`            | Redirects to `/apps/clocks`                                                                                                        |
| GET    | `/apps/clocks` | Full page: HTML shell, styles, font, HTMX, `app.js`; embeds the clock grid. An `HX-Request` poll gets just the clock grid fragment |
| GET    | `/apps/xrates` | Full page, or the live fragment with `HX-Request`; polls every 60 seconds and updates the table plus the `Updated at` status       |
| GET    | `/favicon.ico` | Empty `204 No Content`, so the browser's automatic icon request is not an error                                                    |
| GET    | `/static/`     | Embedded CSS, JavaScript and font files                                                                                            |
| POST   | `/api/scan`    | AllCodeRelay scanner webhook                                                                                                       |

### 5.2 Administration

| Method | Path        | Purpose                                                                  |
| ------ | ----------- | ------------------------------------------------------------------------ |
| GET    | `/login`    | Login form                                                               |
| POST   | `/login`    | Authenticate, set cookie, redirect to the previous page (or `/settings`) |
| POST   | `/logout`   | End session, clear cookie, swap in the Log in item (no redirect)         |
| GET    | `/settings` | Settings page (public)                                                   |
| POST   | `/settings` | Update settings (session required)                                       |

**Responses**

- **Success:** A settings update returns the settings form with the stored values and the outcome after the status line's "Status: " label, under the Save Settings button: a green "Settings saved" after a successful save, or a red "Failed to save settings" when the form comes back with 422. The Update Now buttons save the form and then fetch their data: the exchange-rate button gives "Rates updated at yyyy-mm-dd hh:mm" or "Rates update failed: …"; the ships button gives "Ships updated at yyyy-mm-dd hh:mm" or "Ships update failed: …". The server renders both the text and the colour class, so no script is involved. The message has no timeout: it stays until the form is next replaced.
- **Validation failure:** HTTP 422 with the form re-rendered, containing the error messages, in its own region. HTMX does not swap 4xx responses by default, so `app.js` enables the swap for 422 (section 6.5).
- **Unsaved changes:** `app.js` compares the settings form with its state after the last successful save. Leaving or reloading `/settings` with unsaved edits cancels `beforeunload` and sets the message "Discard unsaved changes?". A 200 response resets the saved state; a 422 does not. Modern browsers show their own generic wording with Leave and Cancel buttons.
- **Saving while logged out:** the settings page is public, so a visitor can edit it without a session. A save attempt is answered with 401 and `HX-Redirect`, so HTMX goes to the login page. Before it does, `app.js` keeps the typed values in `sessionStorage` and skips the unsaved-changes warning for that deliberate navigation. The login returns to `/settings` (from the referrer), where the values are restored and can then be saved; the status line says "Unsaved settings restored" only when they differ from the stored settings. The kept copy is forgotten once restored, and session storage is per tab and gone when the tab closes. If the browser's storage is unavailable, the login still works without the values.
- **Login and logout:** as section 4.2.

The settings page is a full page. Its region is `#settings`.

### 5.3 Administration table pages

The table pages are generic. `{table}` is a registered slug (`admintable.All`); `clocks`, `xrates`, `ships`, `scans`, `scanners` and `hints` are registered. An unknown slug gives 404. The slug is never used to build SQL.

| Method | Path                                      | Purpose                                                                                                                 |
| ------ | ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- |
| GET    | `/tables/{table}`                         | Grid page: full page, or grid fragment with `HX-Request` (public); the grid polls this route and unchanged content gives 204 |
| GET    | `/tables/{table}/new`                     | New-record page, full page (public)                                                                                     |
| POST   | `/tables/{table}`                         | Create (session required; `HX-Redirect` to the last grid page)                                                          |
| GET    | `/tables/{table}/{id}?page=N`             | Record page, full page (public)                                                                                         |
| GET    | `/tables/{table}/{id}/edit?page=N`        | Redirect to the record page, keeping the query string (public)                                                          |
| POST   | `/tables/{table}/{id}?page=N`             | Update every editable field (session required; `HX-Redirect` to the grid)                                               |
| DELETE | `/tables/{table}/{id}?page=N`             | Delete after `hx-confirm` (session required)                                                                            |
| GET    | `/tables/{table}/export?format=csv\|json` | Download every row matching the active search (public)                                                                  |

- **Grid:** a leading Actions column holding Open and Delete only, then the table's own columns, in schema order, with raw values. For `clocks` that is `id`, `label`, `timezone`, `enabled` (`1`/`0`), `sort`; for `xrates` it is `id`, `updated_at`, `rate`, `currency_code`; for `ships` it is its eleven columns. Without a `sort` value the adapter's `List` uses the table's default order; `clocks` uses `sort` ascending, `xrates` uses `currency_code` ascending, `ships` uses `arrives_at` ascending, `scans` uses `timestamp` descending, and `scanners` and `hints` use `id` ascending.
- **Sorting:** each column heading is a link (an `hx-get` swap of `#table-grid`) that orders the rows by that column, and clicking the sorted heading again reverses the order. `sort` names the column and `dir` is `asc` (the default) or `desc`; the page returns to 1 when the ordering changes. A `sort` that is not one of the table's columns, or a `dir` that is neither value, gives 400. The adapter applies the order in SQL, with the row ID breaking ties so paging is stable. A heading marks its column with `aria-sort` and a ▲ or ▼ triangle, including the default sort column when the page opens. The ordering is kept in the pager, heading, Open/Delete and export URLs, and after a save or delete.
- **Search:** a search box sits above the Add Record and export buttons and spans their width; pressing Enter applies the search. `q` keeps only the records with a value containing the text in any column (`LIKE`, so without case for ASCII; `%` and `_` are literal). The total, pages and clamping use the filtered set, and `q` is kept in the pager and Open/Delete URLs. The box is an `<input type="search">`, so the browser's own clear (x) removes the filter and reloads the grid unfiltered. No match shows "No records found.".
- **Export:** Add Record sits to the left of Export CSV, then Export JSON. Export CSV and Export JSON download every row matching the active `q` filter and `sort` order, not just the current page. CSV has a header row; JSON is an array of objects keyed by column name. Both use the raw cell values and are named after the table slug, such as `clocks.csv` and `clocks.json`. Each completed export writes an audit line (section 4.4). The export links are refreshed out of band with the grid, so they keep the current filter and ordering after a search or sort.
- **Record pages:** the New-record and existing-record pages are full admin pages with the sidebar. Their page heading and document title are `New <table> record` and `<table> record <id>`. The form has a leading read-only `Record ID` field with a static hint: for a new record it is blank with the placeholder `Assigned on save` and the hint `Assigned when the record is saved`; for an existing record it shows the numeric ID and the hint `Unique record identifier`. The ID has no `name` attribute, does not submit, and is never editable. The form has no `h3` heading. The submit button is captioned `Save`; the return link to the grid URL with its `page`, `q`, `sort` and `dir` state is captioned `Cancel` on the New-record page and `Close` on an existing record. The submit is an HTMX `POST` of the form itself: success answers `204` with `HX-Redirect` to the grid (the last page for a create), validation failures give `422` with the form swapped in place, and a stale record gives `404` with the message in the form region and a `Close` link. Record pages are public; Save needs a session. When an anonymous Save gets `401` and goes to `/login`, `app.js` keeps the typed values in `sessionStorage` keyed to the record page URL, restores them on return to the same page, and removes the stored copy.
- **Form:** every column except the ID, so `enabled` and `sort` are edited here as well as `label` and `timezone`. For `xrates` the fields are `updated_at`, `rate` (positive number) and `currency_code` (three uppercase letters, unique). For `ships` the fields are `updated_at`, `ship_name`, `imo`, `arrives_at`, `departs_at`, `berth`, `agent`, `cargo`, `last_port` and `next_port`; the arrival and departure times may be blank. The date/time fields accept `[<year>-]<month>-<day>[ <hour>:<minutes>]`, `<day>/<month>[/<year>][ <hour>:<minutes>]`, `<hour>:<minutes>`, or `now`. The year is four digits, or two digits in the current century; the other numbers are one or two digits (hours 0–23, minutes 0–59); a missing year is the current year, a missing time is `00:00`, and a time without a date is today. The value is stored in the canonical `yyyy-mm-dd hh:mm` form, in the local time zone set in the General fieldset (section 3.2). A new record is prefilled from the adapter's defaults; for `clocks` that is `enabled = 1` and `sort = max + 1`, for `xrates` it is the current local time and rate `1`, and for `ships` it is the current local time. `sort` must be unique, and enabling a tenth clock is refused, both with 422 messages.
- **Paging:** `page` is 1-based; missing means page 1; anything else that is not a positive whole number gives 400; a page past the end shows the last page. The count and rows are read in one transaction, and the clamping rule is `internal/paging.Clamp`. `List(ctx, pg, search, order)` applies the search before counting.
- **Regions:** the grid page has `#table-grid` and `#table-message`; a record page has `#table-form`. A successful delete refreshes the grid out of band and clears the message region; a stale delete refreshes the grid and shows the message there.
- **Live updates:** each grid polls itself at the Tables settings' Live updates polling interval (`table_poll_seconds`, 5 seconds by default). `#table-grid` carries `hx-get`, `hx-trigger="every <interval>s"`, `hx-swap="outerHTML"` and `hx-sync="this:drop"`; `outerHTML` is required because the swapped element carries the next poll URL. The poll URL is the grid's own URL plus `v=`, the version of the content it was rendered from. The handler fingerprints the grid it just loaded and answers `204 No Content` when the client's `v` matches, which HTMX does not swap, so an unchanged grid is left alone: no flicker, no lost text selection and no lost focus. A change returns the grid fragment with the new version. The fingerprint covers the visible content and the poll interval, so it also notices writes made outside the handlers (the rate and ship schedule refreshes) and a change to the interval itself, and it survives a server restart.
- **Poll races:** the search box, the column headings and the pager carry `hx-sync="#table-grid:replace"`, so a click aborts an in-flight poll rather than letting a stale response restore an older ordering or page. Add Record and Open are ordinary links to record pages; the grid and its poll are not on those pages.
- **Errors:** a refusal gives 422 with the message in the form region. A stale Save `{id}` gives 404 with "That record no longer exists." and a Close link in the form region; a stale Delete gives 404 with the refreshed grid and the message in `#table-message`.
- **Sidebar menu:** both admin pages (`/settings` and `/tables/{table}`) share a fixed vertical menu in a left sidebar, which does not scroll with the page: `Applications` (a heading, not a link) with the indented `Clocks` (`/apps/clocks`) and `Exchange Rates` (`/apps/xrates`), `Tables` (a heading, not a link) with the indented `clocks` (`/tables/clocks`), `xrates` (`/tables/xrates`) and `ships` (`/tables/ships`), and `Settings` (`/settings`). A signed-in visitor then sees `Log out` (the `POST /logout` form, which swaps its own menu item for the `Log in` link when it succeeds); everyone else sees a `Log in` link to `/login`. All items are bold dark grey and look the same; the current page's item also carries `aria-current="page"` for assistive technology.
- **Adding a table:** an adapter in `internal/admintable` plus one line in `All`. No handler, route or template changes.

## 6. Clock display

### 6.1 Live updates

The whole clock grid is one wrapper element containing the title, the grid, and the polling attributes:

```html
<div
  id="clocks"
  hx-get="/apps/clocks"
  hx-trigger="every {{.RefreshSeconds}}s"
  hx-swap="outerHTML"
>
  ...
</div>
```

Each poll replaces the entire wrapper. A change to the title, colours or refresh interval is therefore picked up within one interval, with no page reload.

**Known issue:** when a browser restores `/apps/clocks` as its selected tab at startup, the restored document can be painted without its subresources: no stylesheet and no scripts, so the page is unstyled and the clocks do not tick. DevTools shows `document.styleSheets.length` of 0 and no failed requests, and a reload fixes it. This is browser tab-restore/freeze behaviour rather than a server fault, and it is accepted as is: no client-side workaround is attempted (the page's own scripts never ran in that state). Opening the page with `serve --launch`, or reloading it, avoids the problem.

### 6.2 Styling

- Colour settings are passed to the template as CSS custom properties on the wrapper: `--colour-background`, `--colour-label`, `--colour-clock`, `--colour-utc`.
- The grid is fixed at three columns and three rows, with `grid-template-columns: repeat(3, 1fr)` and equal row heights. It fills the viewport.
- Values are validated before they reach the template. `html/template` escapes them for the style attribute.
- When no clocks are enabled, the grid area shows "No clocks are enabled."
- The `DSEG7 Classic` font is loaded with `@font-face` from `/static/fonts/DSEG7Classic-Bold.woff2`.

### 6.3 Clock tiles

- Each enabled clock renders as a label bar and a value.
- The value is `time.In(loc).Format("15:04")`, in 24-hour `HH:MM`.
- The UTC clock is the clock whose zone is exactly `UTC`. Its colour is the UTC colour. Labels are free text and are not used. Other zones, including `Etc/UTC`, `GMT` and `Europe/London`, get the clock colour. If more than one clock has zone `UTC`, all of them get the UTC colour.
- The colour class is decided in `internal/clock`, which is pure Go and easy to test.

### 6.4 Playwright-friendly markup

- `data-testid="clocks"` on the wrapper.
- `data-testid="clock"` on each tile, with `data-zone="<IANA ID>"` and `data-utc="true|false"`.
- `<time datetime="HH:MM">` around each value, so the time is machine-readable.
- `data-testid="stale"` on the stale indicator (section 6.5).
- Labelled form fields and stable element IDs, so tests can select elements without relying on layout.

### 6.5 Stale indicator

- If a poll fails (an HTTP error status, or a network failure), HTMX keeps the last good clocks display on screen.
- `app.js` then shows a small "STALE" indicator in a fixed corner. The indicator sits outside `#clocks`, so the polling replacement does not remove it.
- The indicator is hidden again after the next successful swap of `#clocks`.
- `app.js` also sets `shouldSwap = true` for `htmx:beforeSwap` responses with status 422 or 404 whose `Content-Type` is `text/html`. That is the HTMX 2 pattern for validation fragments and for the table pages' stale-record fragment. Plain-text 404s, such as `http.NotFound`, are not swapped.

## 7. Font

- **Font:** DSEG7 Classic, Bold weight.
- **Source:** the official DSEG release, using the WOFF2 file rather than a converted TTF.
- **Files:** `static/fonts/DSEG7Classic-Bold.woff2` and `static/fonts/DSEG-LICENSE.txt`.
- **Licence:** SIL Open Font License 1.1. The font is unmodified, so the reserved name "DSEG" is not affected. The OFL text ships with the font. The font is not sold by itself.
- **Usage:** upright, rendered directly from the `HH:MM` string. No unlit ("ghost") segments, to match the mock-up.
- The weight will be confirmed by a side-by-side render against the mock-up during implementation.

## 8. Configuration

The clock display, exchange rates, ship schedule and table settings are configured from the admin settings page; the clocks themselves are managed on the `clocks` table page. There are no environment variables or config files. The command-line options are:

| Command / flag            | Default             | Purpose                                                                                                 |
| ------------------------- | ------------------- | ------------------------------------------------------------------------------------------------------- |
| `serve --addr`            | `127.0.0.1:8080`    | HTTP listen address. Set it to a VPN address to reach the clocks page from other machines (section 4.3) |
| `serve --db`              | `./noticeboard.db`  | SQLite file; created and migrated on start                                                              |
| `serve --log`             | `./noticeboard.log` | Audit and application log file (section 4.4)                                                            |
| `serve --launch`          | off                 | Open the board in an app-mode window (section 9)                                                        |
| `open --addr ADDR`        | `127.0.0.1:8080`    | Open an already-running board in an app-mode window; does not start a server (section 9)                |
| `set admin USERNAME`      | —                   | Create or replace the admin account; prompts for password (section 4.1)                                 |
| `set admin --db`          | `./noticeboard.db`  | Same file as `serve --db`; created and migrated if absent                                               |
| `set rates-key RATES_KEY` | —                   | Set the Open Exchange Rates app ID; an empty value clears it                                            |
| `set rates-key --db`      | `./noticeboard.db`  | Same file as `serve --db`                                                                               |

**Usage and exit codes**

- `--help` at the top level or on any subcommand prints usage and exits with status 0.
- No subcommand, an unknown subcommand, a missing argument (such as the username or the `open` address), or an unknown or invalid flag prints usage to stderr and exits with status 2.
- Runtime failures (such as a port in use, a database error, or mismatched passwords) print a message to stderr and exit with status 1.
- A normal `serve` shutdown exits with status 0 (section 2.2).

- **Clocks:** the `clocks` table.
- **Clock display settings:** the `settings` singleton (section 3.2).
- **Exchange rates:** the `xrates` cache, refreshed from Open Exchange Rates at the configured local times or with Update Now (section 3.6).
- **Ship schedule:** the `ships` cache, refreshed from the Port of Tauranga feed at the configured local times or with Update Now (section 3.7).

## 9. Desktop mode

- `noticeboard serve --launch` starts the HTTP server, and once it is listening, opens `/apps/clocks` (the clocks page) in a browser app-mode window.
- `noticeboard open [--addr ADDR]` opens an already-running clocks page in a browser app-mode window. It does not start a server. The address is optional and defaults to `127.0.0.1:8080`; it is a host and port, or a full URL.
- The launcher tries, in order, Edge or Chrome in app mode on Windows; Chrome, Chromium, Brave or `xdg-open` on Linux; and Chrome or `open` on macOS.
- It requires no webview library. The launcher is plain Go, and the binary needs no CGO (section 2).

**Behaviour**

- The server runs until Ctrl-C or SIGTERM. Closing the window does not stop it, because the launcher does not track the browser process.
- On Linux, `xdg-open` cannot guarantee app mode. A normal browser tab is acceptable there.
- Chromium-family browsers are given a dedicated profile directory under the OS temporary directory, so app mode opens even when that browser is already running.
- If no browser is found, the URL is printed to stdout; `serve` keeps running. On Windows the search is for Edge or Chrome, on PATH or at their standard install locations, and there is no fallback to the default browser.
- The window opens only after the server is listening. A listen failure other than an address already in use exits with status 1 and no window opens.
- An unspecified server address defaults to `127.0.0.1`.
- If the listen address is in use, `serve` exits with status 1 and no window opens, unless `--launch` is given. With `--launch`, a message is printed and the clocks page is opened in a browser window, and the command exits with status 0. The address is assumed to be a running noticeboard. The command does not check this.

## 10. Build, run and tasks

Tools are managed by [mise](https://mise.jdx.dev/) (`mise.toml`).

| Task      | Purpose                                                                                                                       |
| --------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `run`     | Development server with reload on `.go` and `templates/` changes (wgo)                                                        |
| `run-gui` | As `run`, launching the GUI window. Each reload opens a new window; this is accepted for development                          |
| `build`   | `CGO_ENABLED=0 go build -o noticeboard .`                                                                                     |
| `test`    | `go test ./...`                                                                                                               |
| `fmt`     | `go fmt ./...`                                                                                                                |
| `tidy`    | `go mod verify && go mod tidy`                                                                                                |
| `release` | Build the Linux and Windows binaries (`dist`) and publish a GitHub release for an existing local tag with `gh release create` |

The Go version is pinned in the `[tools]` section of `mise.toml`.

**Repository housekeeping:** `.gitignore` ignores the built binary (`noticeboard`), the database and its rollback journal (`noticeboard.db`, `noticeboard.db-*`), the audit log (`noticeboard.log`), and the `sessions/` directory of pi session exports (also `pi-session-*`), plus `SCRATCH.md`.

## 11. Testing

Per the project guidelines. Every test builds its own database and server, so the non-browser tests call `t.Parallel()` and run concurrently; the browser tests run one at a time, because each launches its own Chrome.

- **Unit tests** use Go's built-in `testing` package with table-driven tests.
  - `internal/clock`: time formatting, and colour-class selection (exact zone `UTC` only), using an injected `now`.
  - `internal/settings`: validation rules (title trimming and length, colour format, refresh range, table page size, exchange-rate fields), currency-code and schedule parsing, and setting or clearing the app ID.
  - `internal/clocks`: label and time zone trimming, uniqueness, rejection of `""` and `Local`, the nine-enabled limit, `ListEnabled`, and `ListPage` paging, clamping, ordering and totals.
  - `internal/xrates`: cache create/get/update/delete, bulk replacement and rollback on failure, paging and search, display calculations, the updater against a fake Open Exchange Rates server, and the scheduler's due-time check.
  - `internal/ships`: parsing the feed (section titles, header rows, trailing commas, ports with commas, blank times, unreadable rows, conversion to the server-local time), cache create/get/update/delete, replacement and rollback on failure, paging and search, the updater against a fake feed server, and the scheduler's due-time check.
  - `internal/paging`: `Clamp` at the ends, beyond the last page, the `LastPage` sentinel and an empty table.
  - `internal/admintable`: region grouping, and the clocks, xrates and ships adapters' columns, defaults, raw cells, `Load`, create/update values and error mapping.
  - `internal/db`: migrations apply in order, once, and are idempotent; a newer `user_version` is refused.
  - `internal/auth`: password hashing, username validation and normalisation, and session storage.
  - `internal/auditlog`: the 1000-line cap removes the oldest lines.
- **Integration tests** use `httptest` against the routes, with a temporary SQLite file (`t.TempDir()`) and the real migrations applied.
  - Login (including the generic 422), the return to the previous page and its `/settings` fallback (which also rejects a `next` page on another site), logout (the session ends and the response is the Log in menu item, with no redirect), the session middleware, and the HTMX `401` + `HX-Redirect` path.
  - The settings page form, including the 422 validation responses and the unsaved-changes state.
  - Table pages: page parsing, the page size setting, the full page and fragment (`Vary: HX-Request`), the raw columns and Open/Delete actions, the public New-record and record pages (heading and title, read-only Record ID first, hints, no `h3`, submit and return-link captions, old `/edit` redirect, missing-record 404), the prefilled new-record form, create/update `HX-Redirect`s, delete, validation and refusal, search (filtering, totals, literal wildcards, filter kept in pager and record URLs, no-match message), stale-record 404s for Save and Delete, unknown slug, middleware, auditing, and a test-only second adapter proving the layer is generic.
  - Clocks page rendering with the current settings, including the empty message.
  - Exchange rates: `/apps/xrates` rendering, missing rates and the empty cache, Update Now success, API failure and a missing app ID, and the xrates administration table's create, edit and delete.
  - Ship schedule: Update Now success and failure, the stored feed rows, and the ships administration table's grid and sidebar link.
- **CLI tests:** `set rates-key` stores and clears the key, and rejects missing, extra or whitespace-containing arguments.
- **Browser tests** use `github.com/chromedp/chromedp` to drive headless Chrome against an `httptest` server. They skip when Chrome or Chromium is not installed (or with `-short`). They check `/apps/clocks` (document title, the nine tiles, the clock colours that come from the stylesheet, and that the HTMX poll picks up a settings change without a reload); logging in with the login page's Log in button, and that pressing Log in on a table page returns to that table page rather than `/settings`, and logging out with the admin menu's Log out button (the page stays and the Log out item becomes a Log in link, after which `/settings` is the public page); the settings page's status line (green `Settings saved`, red `Failed to save settings` with the field error, including the computed colours); the Exchange Rates Update Now button fetching from a fake Open Exchange Rates server and `/apps/xrates` showing the result; the Ships Update Now button fetching from a fake feed and `/tables/ships` showing the result; the sidebar links to the table page and back; Open and Add Record page navigation, Close returning to the grid state, and Save returning to the grid; an anonymous Save going to login and restoring the typed record values; a saved title appearing on `/apps/clocks`; and the idle log-out, which uses the shortest login timeout twice and so takes about ten seconds. The markup in section 6.4 supports adding more later.
- **testify** is a test-only dependency, used only where it clearly simplifies an assertion.

## 12. Implementation plan

1. **Skeleton:** `go mod init`, `mise.toml`, `.gitignore`, `main.go` with `serve` and `set` flags, `--help` and usage errors, embedded assets, placeholder `/`, `build` task.
2. **Database:** `internal/db` (open SQLite with the rollback journal, not WAL, apply migrations by `user_version`); `0001_init.sql` creating the four tables with `CHECK`, `UNIQUE` and `PRIMARY KEY` constraints, plus the settings and clock seeds.
3. **`internal/clock`:** time formatting and colour-class logic, test-first.
4. **`internal/settings`:** read, validate and update the singleton, with tests.
5. **Clocks page:** layout, clock grid fragment for polls, polling wrapper, CSS variables, font embedding, `app.js` (422 swap and stale indicator), `httptest` rendering tests.
6. **Admin authentication:** `set admin` command with bcrypt and username validation and normalisation; login against `admins` with the dummy-hash comparison; `sessions` rows and cookie handling; HTMX forms and `HX-Redirect`; middleware; logout; `HX-Request` check; login hint when no admin exists; `internal/auditlog` and request logging; tests against a temporary database.
7. **Clock management:** `internal/clocks` repository and validation, and the `clocks` table adapter; add, edit, enable/disable, reorder and delete through the generic table page, with `hx-confirm` on delete; uniqueness, the nine-enabled limit, and validation messages.
8. **Settings UI:** form with colour pickers, number inputs and validation messages.
9. **Desktop mode:** `serve --launch` and `open [--addr ADDR]`.
10. **Polish:** test IDs, README run instructions (including the PocketBase reference, which is now wrong), mise tasks, the DSEG7 side-by-side check.
11. **Exchange rates:** `internal/xrates` fetch, cache and scheduler; `settings` exchange-rate fields; `set rates-key`; the settings page fieldset and Update Now; the public `/apps/xrates` page; and the `/tables/xrates` adapter.
12. **Ship schedule:** `internal/ships` feed parser, cache and scheduler; `settings.ships_schedule`; the settings page "Ships" fieldset and Update Now; and the `/tables/ships` adapter.

## 13. Decisions and assumptions

| Topic                      | Decision                                                                                                                                                                                    |
| -------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Web framework              | None: standard library `net/http` `ServeMux`                                                                                                                                                |
| Database                   | SQLite via `database/sql` and `modernc.org/sqlite` (pure Go, no CGO); file `./noticeboard.db`, rollback journal (WAL disabled), 5 s busy timeout                                            |
| Schema migrations          | Embedded SQL files, each in a transaction, applied in order; version in `PRAGMA user_version`; forward-only; newer database refused                                                         |
| Time zone data             | Embedded with `time/tzdata`                                                                                                                                                                 |
| Admin account              | Single row in `admins`; no seeded account; created with `noticeboard set admin USERNAME`, which creates the database if absent and deletes all sessions                                     |
| Login identifier           | Admin username: one or more printable characters with no white space; trimmed and lower-cased; not case-sensitive                                                                           |
| Password storage           | bcrypt, `DefaultCost` (`golang.org/x/crypto/bcrypt`); non-empty, at most 72 bytes                                                                                                           |
| Admin password entry       | Interactive no-echo prompt, entered twice (`golang.org/x/term`); never a command-line argument                                                                                              |
| Login failure              | Dummy-hash comparison when the username is unknown; generic 422 message                                                                                                                     |
| Session                    | Random 32-byte token (base64url in cookie); hex SHA-256 stored in `sessions`; no expiry, ends on logout, admin replacement, restart, or idle (the `login_timeout` setting); several allowed |
| CSRF                       | `HX-Request` required on admin `POST`/`DELETE`; all admin forms are HTMX forms, including login and logout                                                                                  |
| Lost session               | HTMX requests get `401` + `HX-Redirect`; others get `303` to login                                                                                                                          |
| Deployment                 | VPN; plain HTTP; no TLS; no login throttling                                                                                                                                                |
| Security headers           | `nosniff`, `X-Frame-Options: DENY`, CSP `default-src 'self'`; 64 KiB body limit; 10 s header timeout; graceful shutdown                                                                     |
| Audit log                  | `noticeboard.log` (`serve --log`); logins, admin changes, table exports and the application's `log` messages; capped at 1000 lines                                                          |
| Clock limit                | Fixed 3×3 grid; at most nine enabled clocks; disabled clocks unlimited                                                                                                                      |
| Clock uniqueness           | Labels (trimmed) and time zones are unique; `""` and `Local` rejected                                                                                                                       |
| Clock ordering             | Manual, via the unique `sort` field, edited on the `clocks` table page                                                                                                                      |
| UTC clock                  | Exactly zone `UTC`; labels are not used                                                                                                                                                     |
| Configurable clock display | Title, refresh interval, and four colours (background, label, clock, UTC); label text fixed white; title uses the label colour                                                              |
| Colour format              | `#rrggbb`, case-insensitive on input, stored lowercase                                                                                                                                      |
| Empty clocks page          | "No clocks are enabled."                                                                                                                                                                    |
| Live updates               | HTMX polling of the whole clock grid wrapper                                                                                                                                                |
| Poll errors                | Last good clocks display kept; "STALE" indicator outside `#clocks`, hidden on next successful swap                                                                                          |
| Validation responses       | HTTP 422 with fragment; swap enabled in `app.js`                                                                                                                                            |
| Admin settings response    | Success returns the settings form with stored values and an outcome status line                                                                                                             |
| Admin table pages          | Generic `/tables/{table}` routes over an `internal/admintable` adapter; unknown slug is 404 (section 5.3)                                                                                   |
| Table grid                 | The table's own columns with raw values, and Open and Delete per row                                                                                                                        |
| Table form                 | Every column except the ID; `enabled` and `sort` are edited here too; a new record uses the adapter's defaults                                                                              |
| Table search               | One `q` box filtering every column (contains, without case for ASCII, `%`/`_` literal), left of Add record; Enter applies it and the box's own clear (x) resets it                          |
| Table sorting              | A column heading click orders by that column and toggles asc/desc via `sort` and `dir`; the adapter applies it in SQL and the ordering survives paging, edits and exports                   |
| Table page size            | `settings.table_page_size`, 5–100, default 20, set on the settings page; the count and rows are read in one transaction (section 3.2)                                                       |
| Table live updates         | Each grid polls at `settings.table_poll_seconds` with a content version; an unchanged poll answers 204 and leaves the DOM alone; user clicks abort an in-flight poll (section 5.3)          |
| Local time zone            | `settings.local_timezone`, an IANA zone or blank; the zone of stored date/time timestamps; blank means the server's zone (section 3.2)                                                      |
| Stale table record         | 404 with the refreshed grid and a message; swapped because the response is `text/html`                                                                                                      |
| CLI                        | `--help` exits 0; usage errors exit 2; runtime errors exit 1                                                                                                                                |
| Desktop mode               | Browser app-mode via `serve --launch` or `open [--addr ADDR]`; no webview library; `serve` runs until Ctrl-C/SIGTERM                                                                        |
| Font                       | DSEG7 Classic Bold, self-hosted WOFF2, OFL                                                                                                                                                  |
| Exchange rates             | `xrates` cache from Open Exchange Rates `latest.json`; `updated_at` is the fetch time; rows are replaced only after a successful fetch                                                      |
| Exchange rate settings     | `settings.base_currency`, `currency_codes`, `xrates_schedule`; app ID in `settings.rates_key`, set with `set rates-key`                                                                     |
| Exchange rate schedule     | Local server time, default `01:00`, comma-separated `HH:MM`; empty disables automatic updates                                                                                               |
| Exchange rate display      | Public `/apps/xrates`, static page; column 3 is the base-currency value of one unit of column 1; missing rows show `—`                                                                      |
| xrates admin table         | Generic `/tables/xrates`; the table has an `id` for the generic layer; manual edits are overwritten by the next rate update                                                                 |
| Ship schedule              | `ships` cache from the Port of Tauranga CSV feed; `updated_at` is the feed's generation time; rows are replaced only after a successful download                                            |
| Ship schedule settings     | `settings.ships_schedule`, comma-separated local `HH:MM`, default `01:00`; empty disables automatic updates                                                                                 |
| Ship times                 | Feed times are Pacific/Auckland local; stored as server-local wall time (`yyyy-mm-dd hh:mm`)                                                                                                |
| Ship ports                 | The feed is unquoted, so the two ports are split at the first comma followed by a non-space character                                                                                       |
| ships admin table          | Generic `/tables/ships`; the table has an `id` for the generic layer; manual edits are overwritten by the next download                                                                     |
| Scope                      | Clocks, exchange rates and the ship schedule; English only                                                                                                                                  |
| UTC label                  | "UTC" (mock-up says "G.M.T.")                                                                                                                                                               |
| Canada zone                | `America/Vancouver` (matches the mock-up during PDT; an assumption)                                                                                                                         |
| Repository                 | `.gitignore` covers the binary, database and journal files, audit log, and `sessions/`                                                                                                      |
