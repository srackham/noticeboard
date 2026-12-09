# Noticeboard Display

A Web application written in Go + HTMX + SQLite to mimic the functionality of the United Seafarers Mission World Clock application.

## Features

- A public clocks page showing up to nine world clocks in a 3×3 grid, in 24-hour `HH:MM` time. The UTC clock is red and the other clocks are green. The colours can be changed.
- Live updates: the clocks page refreshes itself at a configurable interval, and shows a STALE indicator if an update fails.
- An administration settings page, open to everyone to view, for the title, colours, refresh interval, exchange rate settings, ship schedule, local time zone of stored timestamps, table page size and login timeout. Administrator login is required to change any settings.
- A public exchange rates page showing the base-currency value of each configured currency, with rates from Open Exchange Rates.
- Scheduled exchange rate updates, plus an Update Now button on the administration settings page.
- A ship schedule downloaded from the Port of Tauranga shipping CSV feed, updated at scheduled times or with an Update Now button, and cached in the `ships` table.
- A paginated, searchable administration table for the `clocks` records, with Edit, Delete, and CSV/JSON export. The clocks are added, edited, enabled or disabled, reordered and deleted here.
- A paginated, searchable administration table for the cached `xrates` records, with Edit, Delete, and CSV/JSON export.
- A paginated, searchable administration table for the cached `ships` records, with Edit, Delete, and CSV/JSON export.
- Each clock's time zone is chosen from a list of IANA zones, so daylight saving is applied automatically.
- Desktop mode: `serve --launch` opens the clocks page in a browser app-mode window, and `open [--addr ADDR]` opens a clocks page that is already running.
- A single self-contained binary. Data is kept in one SQLite file, and building needs no C compiler.
- An audit log of logins and changes made in the administration pages.

#### World clocks

![World Clocks](docs/world-clocks.png)

## Installation

The application is a single executable binary file (about 14MB) containing the application, application resources, a web server and the SQLite database engine. There are no other dependencies. On first run `serve` creates the SQLite database (`./noticeboard.db`) and the audit log (`./noticeboard.log`); both paths can be changed with `serve` options.

See [Development](#development) if you prefer building from source instead of using prebuilt binaries.

### Linux

Download `noticeboard-<release_tag>-linux-amd64` executable from the [Github Releases page](https://github.com/srackham/noticeboard/releases), rename it to `noticeboard` and make it executable with `chmod +x noticeboard`.

### Microsoft Windows

Download `noticeboard-<release_tag>-windows-amd64.exe` executable from the [Github Releases page](https://github.com/srackham/noticeboard/releases), rename it to `noticeboard.exe`.

## Usage

### Create the administrator account

```sh
./noticeboard set admin USERNAME
```

The username must be one or more printable characters with no spaces. The password is requested twice. It is not echoed, and it is never taken from the command line. Running `set admin` replaces the existing account and ends all existing logins.

### Set the Open Exchange Rates app ID

```sh
./noticeboard set rates-key RATES_KEY
```

The exchange rates page is updated from <https://openexchangerates.org/>. Use an empty app ID to clear it: `./noticeboard set rates-key ""`.

### Start the server

```sh
./noticeboard serve
```

The server listens on `127.0.0.1:8080` by default. Then open the application in a Web browser at `http://127.0.0.1:8080/`. Stop the server with `Ctrl+c`.

Use the `0.0.0.0` "any" IP address to allow other machines on the network to access the server, for example `./noticeboard serve --addr 0.0.0.0:8080`.

### Desktop app mode

To open the clocks page in a local app-mode browser window:

```sh
./noticeboard serve --launch
```

If the server is already running, open the desktop app with the `open` command, e.g.

```sh
./noticeboard open                                  # default 127.0.0.1:8080
./noticeboard open --addr dell7090:8080
```

## CLI

Executable command syntax: `./noticeboard <command> [<arguments>] [<options>]`

Run `./noticeboard --help`, or `./noticeboard <command> --help`, for the full usage.

### Commands

| Command | Purpose                                                   |
| ------- | --------------------------------------------------------- |
| `serve` | Run the web server (public board and admin settings page) |
| `open`  | Open the board in an app-mode browser window              |
| `set`   | Set configuration parameters                              |

### Options

| Command         | Option        | Default             | Purpose                                                                                                                                |
| --------------- | ------------- | ------------------- | -------------------------------------------------------------------------------------------------------------------------------------- |
| `serve`         | `--addr ADDR` | `127.0.0.1:8080`    | Listen address. Use a VPN address to reach the board from other machines.                                                              |
| `serve`         | `--db FILE`   | `./noticeboard.db`  | SQLite database file. It is created if absent.                                                                                         |
| `serve`         | `--log FILE`  | `./noticeboard.log` | Audit log file.                                                                                                                        |
| `serve`         | `--launch`    | off                 | Open the board in an app-mode browser window. If the address is already in use, open the board at that address and exit with status 0. |
| `open`          | `--addr ADDR` | `127.0.0.1:8080`    | Address of the running board. A host and port or a full URL.                                                                           |
| `set admin`     | `--db FILE`   | `./noticeboard.db`  | Database file to create or update.                                                                                                     |
| `set rates-key` | `--db FILE`   | `./noticeboard.db`  | Database file holding the Open Exchange Rates app ID. An empty app ID clears the key.                                                  |

`open` takes no positional arguments; `--addr` defaults to `127.0.0.1:8080`.

## Routes

See [_Routes_ in the design specification](./docs/DESIGN.md#5-routes).

## Timestamps

A _timestamp_ specifies a date and time e.g. `2026-12-09 01:05`.
Timestamp database value are stored as strings formatted like `YYYY-MM-DD HH:MM` in the local timezone.

### User date/time input

Timestamps can be entered in the in any of the following formats:

- `[<year>-]<month>-<day>[ <hour>:<minutes>]`
- `<day>/<month>[/<year>][ <hour>:<minutes>]`
- `now`

Where:

- `<year>` is a 4 digit year or a 2 digit year (current century)
- `<month>` is a one or 2 digit month number.
- `<day>` is a one or 2 digit day number.
- `<hour>` is a one or 2 digit hour number (0..23).
- `<minutes>` is a one or 2 digit minutes number (1..59).
- `now` is the current date/time.
- Square brackets denote optional values:
  - `<year>`: defaults to current year
  - `<hour>:<minutes>`: defaults to `00:00`

Examples:

- `2026-12-09 01:05`
- `26-12-09 01:05`
- `12-9 1:5`
- `12-9`
- `1:5`
- `09/12/2026 01:05`
- `09/12/26 01:05`
- `9/12 1:5`
- `9/12`
- `now`

## Development

### Requirements

- [mise](https://mise.jdx.dev/), which installs the Go version pinned in `mise.toml`. Alternatively, install Go 1.26.6 yourself.
- A host clock kept accurate, for example with NTP. The clocks page shows the host's time.
- Optional: Chrome or Chromium, for the browser tests. Without it those tests skip, as they do with `go test -short ./...`.
- Optional: the [GitHub CLI](https://cli.github.com/) (`gh`), for `mise run release`.

### Build

```sh
mise install
mise run build
```

This produces the `noticeboard` executable. The templates, static files and database migrations are embedded in it, so rebuild after changing them. Without mise, run:

```sh
CGO_ENABLED=0 go build -o noticeboard .
```

For another platform, set `GOOS` and `GOARCH`, for example `GOOS=windows GOARCH=amd64`.

### mise development tasks

Run `mise tasks` to list them.

- `mise run build` builds the `./noticeboard` development binary without CGO. It first runs `tidy` and `test`.
- `mise run test` runs `go vet ./...` and then `go test ./...`, which includes the browser tests. They skip when Chrome or Chromium is not installed.
- `mise run test-short` runs `go vet ./...` and then `go test -short ./...`, which skips the browser tests and takes a few seconds.
- `mise run test-browser` runs only the browser tests (`go test ./internal/web -run InBrowser -count=1 -v`), which drive headless Chrome with `chromedp`.
- `mise run fmt` formats the Go source.
- `mise run tidy` verifies and tidies the Go modules.
- `mise run dist <version>` builds the Linux and Windows (amd64) binaries and their checksum file into `dist/`. The working directory must be clean and the local tag `<version>` must point at `HEAD`; an existing build of the same version is not overwritten.
- `mise run release <version>` publishes the artifacts already built by `dist` for the local tag `<version>` as a draft GitHub release, after verifying their checksums. It pushes the tag and requires the `gh` CLI.

## Security

The server uses plain HTTP only. It has no TLS and no login throttling. The settings and table pages are open to everyone to view, but changing data requires administrator login. Admin sessions do not survive a restart: starting the server logs out any administrator who was signed in, so they must log in again. While signed in, the admin pages also sign out a browser after a period without user activity (15 minutes by default, set by the Login timeout setting). Run it on a trusted network, such as a VPN, and keep the listen address off public interfaces.
