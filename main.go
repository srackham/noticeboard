// Command noticeboard serves world clocks and exchange rates on public pages
// and provides an administration settings page for managing them. Its open command
// launches an already-running clocks page in a browser window.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // embeds the IANA zone database, so zones load without system tzdata (Windows)

	"golang.org/x/term"

	"noticeboard/internal/auditlog"
	"noticeboard/internal/auth"
	"noticeboard/internal/db"
	"noticeboard/internal/settings"
	"noticeboard/internal/web"
)

const (
	defaultAddr = "127.0.0.1:8080"
	defaultDB   = "./noticeboard.db"
	defaultLog  = "./noticeboard.log"

	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 5 * time.Second
)

const topUsage = `Usage:
  noticeboard serve [--addr ADDR] [--db FILE] [--log FILE] [--launch]
  noticeboard open [--addr ADDR]
  noticeboard set admin USERNAME [--db FILE]
  noticeboard set rates-key RATES_KEY [--db FILE]
  noticeboard --help

Commands:
  serve    Run the web server (public board and admin settings page)
  open     Open the board in an app-mode browser window
  set      Set configuration parameters

Run 'noticeboard <command> --help' for command options.
`

const serveUsage = `Usage:
  noticeboard serve [--addr ADDR] [--db FILE] [--log FILE] [--launch]

Run the web server.

Options:
  --addr ADDR  listen address (default 127.0.0.1:8080)
  --db FILE    SQLite database file (default ./noticeboard.db)
  --log FILE   audit and application log file (default ./noticeboard.log)
  --launch     open the board in an app-mode browser window
`

const openUsage = `Usage:
  noticeboard open [--addr ADDR]

Open the board in an app-mode browser window. The address is optional and
defaults to 127.0.0.1:8080. It is a host and port, for example dell7090:8080,
or a full http:// or https:// URL.

Options:
  --addr ADDR  address of the running board (default 127.0.0.1:8080)
`

const setUsage = `Usage:
  noticeboard set admin USERNAME [--db FILE]
  noticeboard set rates-key RATES_KEY [--db FILE]

Set configuration parameters.

Subcommands:
  admin      Create or replace the administrator account. The password is
             prompted for without echo; it is never taken from the command line.
  rates-key  Set the Open Exchange Rates app ID. An empty RATES_KEY clears it.

Run 'noticeboard set <subcommand> --help' for subcommand options.
`

const setAdminUsage = `Usage:
  noticeboard set admin USERNAME [--db FILE]

Create or replace the administrator account. The password is prompted for
without echo; it is never taken from the command line.

Options:
  --db FILE    SQLite database file (default ./noticeboard.db)
`

const setRatesKeyUsage = `Usage:
  noticeboard set rates-key RATES_KEY [--db FILE]

Set the Open Exchange Rates app ID. An empty RATES_KEY (for example "")
clears the stored key.

Options:
  --db FILE    SQLite database file (default ./noticeboard.db)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches the command line and returns the process exit status:
// 0 on success or help, 2 for usage errors, 1 for runtime failures.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, topUsage)
		return 2
	}
	switch args[0] {
	case "-h", "-help", "--help":
		fmt.Fprint(stdout, topUsage)
		return 0
	case "serve":
		return runServe(args[1:], stdout, stderr)
	case "open":
		return runOpen(args[1:], stdout, stderr)
	case "set":
		return runSet(args[1:], stdout, stderr)
	default:
		return usageFail(stderr, topUsage, fmt.Sprintf("unknown command %q", args[0]))
	}
}

func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "listen address")
	dbPath := fs.String("db", defaultDB, "SQLite database file")
	logPath := fs.String("log", defaultLog, "audit and application log file")
	launch := fs.Bool("launch", false, "open the board in an app-mode browser window")

	positional, code, ok := parseCommand(fs, serveUsage, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return usageFail(stderr, serveUsage, fmt.Sprintf("unexpected argument %q", positional[0]))
	}

	sqlDB, err := db.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	defer sqlDB.Close()

	audit, err := auditlog.Open(*logPath)
	if err != nil {
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	// The application's log messages and the audit records share one output: the
	// console and the log file, capped like the audit log. Audit records are
	// written with the same log.Printf mechanism (see auditlog.Logger.SetOutput).
	sink := io.MultiWriter(stderr, audit.Writer())
	log.SetOutput(sink)
	audit.SetOutput(sink)

	// With --launch the window opens only once the server is listening. If the
	// address is already in use, the clocks page is probably running there already, so
	// the window opens on it and the command exits with status 0.
	var onListen func(url string)
	if *launch {
		onListen = func(url string) { openWindow(url, stdout, stderr) }
	}
	if err := serveHTTP(*addr, sqlDB, audit, stdout, onListen); err != nil {
		if *launch && isAddrInUse(err) {
			fmt.Fprintf(stdout, "noticeboard: %s is already in use: opening in browser window\n", *addr)
			openWindow(clocksURL(*addr), stdout, stderr)
			return 0
		}
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	return 0
}

func runOpen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	addr := fs.String("addr", defaultAddr, "address of the running board")

	positional, code, ok := parseCommand(fs, openUsage, args, stdout, stderr)
	if !ok {
		return code
	}
	if len(positional) > 0 {
		return usageFail(stderr, openUsage, fmt.Sprintf("unexpected argument %q", positional[0]))
	}

	openWindow(openURL(*addr), stdout, stderr)
	return 0
}

func runSet(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return usageFail(stderr, setUsage, "missing set subcommand")
	}
	switch args[0] {
	case "-h", "-help", "--help":
		fmt.Fprint(stdout, setUsage)
		return 0
	case "admin":
		return runSetAdmin(args[1:], stdout, stderr)
	case "rates-key":
		return runSetRatesKey(args[1:], stdout, stderr)
	default:
		return usageFail(stderr, setUsage, fmt.Sprintf("unknown set subcommand %q", args[0]))
	}
}

func runSetAdmin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set admin", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDB, "SQLite database file")

	positional, code, ok := parseCommand(fs, setAdminUsage, args, stdout, stderr)
	if !ok {
		return code
	}
	switch {
	case len(positional) == 0:
		return usageFail(stderr, setAdminUsage, "missing USERNAME")
	case len(positional) > 1:
		return usageFail(stderr, setAdminUsage, fmt.Sprintf("unexpected argument %q", positional[1]))
	}

	prompt := func(p string) (string, error) { return promptPassword(stderr, p) }
	if err := adminInit(*dbPath, positional[0], prompt); err != nil {
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "noticeboard: administrator account saved for %s; existing sessions ended\n",
		auth.NormaliseUsername(positional[0]))
	return 0
}

func runSetRatesKey(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("set rates-key", flag.ContinueOnError)
	dbPath := fs.String("db", defaultDB, "SQLite database file")

	positional, code, ok := parseCommand(fs, setRatesKeyUsage, args, stdout, stderr)
	if !ok {
		return code
	}
	switch {
	case len(positional) == 0:
		return usageFail(stderr, setRatesKeyUsage, "missing RATES_KEY")
	case len(positional) > 1:
		return usageFail(stderr, setRatesKeyUsage, fmt.Sprintf("unexpected argument %q", positional[1]))
	}

	key := strings.TrimSpace(positional[0])
	if strings.ContainsAny(key, " \t\r\n") {
		fmt.Fprintln(stderr, "noticeboard: the app ID must not contain white space")
		return 1
	}

	sqlDB, err := db.Open(*dbPath)
	if err != nil {
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	defer sqlDB.Close()

	if err := settings.SetRatesKey(context.Background(), sqlDB, key); err != nil {
		fmt.Fprintf(stderr, "noticeboard: %v\n", err)
		return 1
	}
	if key == "" {
		fmt.Fprintln(stdout, "noticeboard: Open Exchange Rates app ID cleared")
	} else {
		fmt.Fprintln(stdout, "noticeboard: Open Exchange Rates app ID saved")
	}
	return 0
}

// promptFunc reads a line of secret input, for example without echo.
type promptFunc func(prompt string) (string, error)

// adminInit creates or replaces the administrator account. The password is
// entered twice. If the entries differ, nothing is changed. The database is
// opened only after the password is confirmed.
func adminInit(dbPath, username string, prompt promptFunc) error {
	// Check the username before the password is asked for.
	if err := auth.ValidateUsername(auth.NormaliseUsername(username)); err != nil {
		return err
	}
	password, err := prompt("Password: ")
	if err != nil {
		return err
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	again, err := prompt("Confirm password: ")
	if err != nil {
		return err
	}
	if password != again {
		return errors.New("passwords do not match; no changes made")
	}

	sqlDB, err := db.Open(dbPath)
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	return auth.UpsertAdmin(context.Background(), sqlDB, username, password)
}

// promptPassword reads one line from the terminal without echo. It refuses to
// run when stdin is not a terminal, so a password is never read from a pipe or
// a file.
func promptPassword(stderr io.Writer, prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("the password must be entered at an interactive terminal")
	}
	fmt.Fprint(stderr, prompt)
	secret, err := term.ReadPassword(fd)
	fmt.Fprintln(stderr)
	if err != nil {
		return "", err
	}
	return string(secret), nil
}

// serveHTTP listens on addr and serves until SIGINT or SIGTERM, then shuts
// down gracefully.
//
// onListen, when not nil, is called with the clocks page URL once the server is
// listening. Desktop mode uses it to open the window.
func serveHTTP(addr string, sqlDB *sql.DB, audit *auditlog.Logger, stdout io.Writer, onListen func(url string)) error {
	site, err := web.New(sqlDB, assetFS, audit)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           site.Handler(),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	// Starting the server ends any admin session left over from a previous run, so
	// the administrator must log in again. This happens only after the listen
	// succeeds: the --launch fallback opens an already-running server instead of
	// starting one, and must not log that server's administrator out.
	if err := auth.DeleteAllSessions(context.Background(), sqlDB); err != nil {
		ln.Close()
		return err
	}
	fmt.Fprintf(stdout, "noticeboard: listening on http://%s\n", ln.Addr())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	schedulerCtx, stopScheduler := context.WithCancel(ctx)
	var schedulers sync.WaitGroup
	schedulers.Add(2)
	go func() {
		defer schedulers.Done()
		site.RunRatesScheduler(schedulerCtx)
	}()
	go func() {
		defer schedulers.Done()
		site.RunShipsScheduler(schedulerCtx)
	}()
	defer func() {
		stopScheduler()
		schedulers.Wait()
	}()

	if onListen != nil {
		onListen(clocksURL(ln.Addr().String()))
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		// Serve returns only on failure here, because Shutdown has not been called.
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		// In-flight requests did not finish in time; close the remaining connections.
		srv.Close()
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// parseCommand parses flags and positional arguments in any order. On -h or
// --help it prints usage to stdout and reports exit status 0. On a usage error
// it prints the message and usage to stderr and reports exit status 2. When ok
// is true, the parsed positional arguments are returned.
func parseCommand(fs *flag.FlagSet, usage string, args []string, stdout, stderr io.Writer) (positional []string, code int, ok bool) {
	// The flag package's own messages are discarded; usageFail reports errors.
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}

	positional, err := parseInterspersed(fs, args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprint(stdout, usage)
		return nil, 0, false
	case err != nil:
		return nil, usageFail(stderr, usage, err.Error()), false
	}
	return positional, 0, true
}

// parseInterspersed lets flags appear after positional arguments, which the
// standard flag package does not do by itself. Arguments after "--" are
// always positional.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return positional, nil
		}
		consumed := len(args) - len(rest)
		if consumed > 0 && args[consumed-1] == "--" {
			return append(positional, rest...), nil
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
}

// usageFail prints an error message followed by usage to stderr and returns
// exit status 2.
func usageFail(stderr io.Writer, usage, msg string) int {
	fmt.Fprintf(stderr, "noticeboard: %s\n\n%s", msg, usage)
	return 2
}
