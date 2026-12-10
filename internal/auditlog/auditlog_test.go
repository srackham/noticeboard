package auditlog

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
)

// readLines returns the lines of the log file at path.
func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func newLog(t *testing.T) (*Logger, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return l, path
}

func TestRecordFormat(t *testing.T) {
	l, path := newLog(t)
	// The record is written in the server's local zone, whatever the zone of the time.
	when := time.Date(2024, time.June, 1, 14, 5, 0, 0, time.FixedZone("UTC+5", 5*3600))

	if err := l.Record(when, "192.0.2.1", "POST", "/login", 422, "login failed a@example.com"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	if err := l.Record(when, "192.0.2.1", "POST", "/logout", 204, ""); err != nil {
		t.Fatalf("Record: %v", err)
	}

	lines := readLines(t, path)
	stamp := localtime.Format(when)
	want := []string{
		stamp + " 192.0.2.1 POST /login 422 login failed a@example.com",
		stamp + " 192.0.2.1 POST /logout 204",
	}
	if len(lines) != len(want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
}

func TestRecordSanitisesControlCharacters(t *testing.T) {
	l, path := newLog(t)
	when := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)

	if err := l.Record(when, "192.0.2.1", "POST", "/login", 422, "login failed a\r\n2024 forged"); err != nil {
		t.Fatalf("Record: %v", err)
	}
	lines := readLines(t, path)
	if len(lines) != 1 {
		t.Fatalf("control characters split the record into %d lines: %q", len(lines), lines)
	}
}

func TestWriterAppendsApplicationLines(t *testing.T) {
	l, path := newLog(t)
	when := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)
	w := l.Writer()

	if _, err := w.Write([]byte("2024/06/01 00:00:00 ships scheduler: update: boom\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	if err := l.Record(when, "192.0.2.1", "POST", "/login", 200, ""); err != nil {
		t.Fatalf("Record: %v", err)
	}
	// One Write is one line, and control characters cannot forge a line.
	if _, err := w.Write([]byte("multi\nline\r\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}

	lines := readLines(t, path)
	want := []string{
		"2024/06/01 00:00:00 ships scheduler: update: boom",
		localtime.Format(when) + " 192.0.2.1 POST /login 200",
		"multi_line",
	}
	if len(lines) != len(want) {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}
}

func TestSetOutputSendsRecordsToTheSharedOutput(t *testing.T) {
	l, path := newLog(t)
	when := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)
	// As main wires it: the console and the file sink, written once each.
	var console bytes.Buffer
	l.SetOutput(io.MultiWriter(&console, l.Writer()))

	if err := l.Record(when, "192.0.2.1", "POST", "/login", 200, "login ok admin"); err != nil {
		t.Fatalf("Record: %v", err)
	}

	want := localtime.Format(when) + " 192.0.2.1 POST /login 200 login ok admin"
	if got := console.String(); got != want+"\n" {
		t.Errorf("console = %q, want %q", got, want+"\n")
	}
	if lines := readLines(t, path); len(lines) != 1 || lines[0] != want {
		t.Errorf("file lines = %q, want [%q]", lines, want)
	}
}

func TestCapKeepsNewestLines(t *testing.T) {
	l, path := newLog(t)
	when := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)

	total := MaxLines + 5
	for i := 0; i < total; i++ {
		if err := l.Record(when, "192.0.2.1", "POST", "/tables/clocks", 200, fmt.Sprintf("line %d", i)); err != nil {
			t.Fatalf("Record %d: %v", i, err)
		}
	}

	lines := readLines(t, path)
	if len(lines) != MaxLines {
		t.Fatalf("file has %d lines, want %d", len(lines), MaxLines)
	}
	if !strings.HasSuffix(lines[0], "line 5") {
		t.Errorf("oldest kept line = %q, want the one ending \"line 5\"", lines[0])
	}
	if !strings.HasSuffix(lines[len(lines)-1], fmt.Sprintf("line %d", total-1)) {
		t.Errorf("newest line = %q, want the last one written", lines[len(lines)-1])
	}
}

func TestReopenCountsExistingLines(t *testing.T) {
	when := time.Date(2024, time.June, 1, 0, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "audit.log")

	first, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for i := 0; i < 600; i++ {
		if err := first.Record(when, "192.0.2.1", "GET", "/", 200, ""); err != nil {
			t.Fatalf("Record: %v", err)
		}
	}

	second, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	for i := 0; i < 600; i++ {
		if err := second.Record(when, "192.0.2.1", "GET", "/", 200, ""); err != nil {
			t.Fatalf("Record after reopen: %v", err)
		}
	}
	if n := len(readLines(t, path)); n != MaxLines {
		t.Errorf("after reopen the file has %d lines, want %d", n, MaxLines)
	}
}

func TestOpenFailsForUnwritablePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-dir", "audit.log")
	if _, err := Open(path); err == nil {
		t.Error("Open succeeded for a path whose directory does not exist")
	}
}
