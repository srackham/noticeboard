package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"noticeboard/internal/auth"
	"noticeboard/internal/db"
	"noticeboard/internal/settings"
)

// fakePrompt answers each prompt with the next value in answers.
func fakePrompt(answers ...string) promptFunc {
	return func(string) (string, error) {
		if len(answers) == 0 {
			return "", errors.New("unexpected prompt")
		}
		answer := answers[0]
		answers = answers[1:]
		return answer, nil
	}
}

// openDB opens the database at path, which the test has created.
func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	sqlDB, err := db.Open(path)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return sqlDB
}

func TestAdminInitCreatesAccount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noticeboard.db")
	if err := adminInit(path, fakePrompt("pw one", "pw one")); err != nil {
		t.Fatalf("adminInit: %v", err)
	}

	sqlDB := openDB(t, path)
	ok, err := auth.Authenticate(context.Background(), sqlDB, "pw one")
	if err != nil || !ok {
		t.Errorf("Authenticate = %v, %v; want true, nil", ok, err)
	}
}

func TestAdminInitMismatchChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noticeboard.db")
	err := adminInit(path, fakePrompt("first", "second"))
	if err == nil {
		t.Fatal("adminInit succeeded with mismatched passwords")
	}

	sqlDB := openDB(t, path)
	if ok, _ := auth.AdminExists(context.Background(), sqlDB); ok {
		t.Error("mismatched passwords still created an account")
	}
}

func TestAdminInitRejectsBadInput(t *testing.T) {
	tests := []struct {
		name    string
		answers []string
		want    error
	}{
		{name: "empty password", answers: []string{"", ""}, want: auth.ErrEmptyPassword},
		{name: "password too long", answers: []string{string(make([]byte, 73))}, want: auth.ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "noticeboard.db")
			err := adminInit(path, fakePrompt(tt.answers...))
			if !errors.Is(err, tt.want) {
				t.Errorf("adminInit error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAdminInitReplacesAccountAndEndsSessions(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "noticeboard.db")
	if err := adminInit(path, fakePrompt("old pw", "old pw")); err != nil {
		t.Fatalf("first adminInit: %v", err)
	}

	sqlDB := openDB(t, path)
	token, err := auth.CreateSession(ctx, sqlDB)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	if err := adminInit(path, fakePrompt("new pw", "new pw")); err != nil {
		t.Fatalf("second adminInit: %v", err)
	}
	if ok, _ := auth.ValidSession(ctx, sqlDB, token); ok {
		t.Error("session survived admin init")
	}
	if ok, _ := auth.Authenticate(ctx, sqlDB, "old pw"); ok {
		t.Error("old password still works")
	}
	if ok, _ := auth.Authenticate(ctx, sqlDB, "new pw"); !ok {
		t.Error("new password does not work")
	}
}

func TestSetAdminRejectsUsernameArgument(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"set", "admin", "someone", "--db", filepath.Join(t.TempDir(), "noticeboard.db")}, &stdout, &stderr); code != 2 {
		t.Errorf("set admin with a username exited %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), `unexpected argument "someone"`) {
		t.Errorf("stderr = %q, want an unexpected argument error", stderr.String())
	}
}

func TestSetRatesKeyStoresAndClears(t *testing.T) {
	path := filepath.Join(t.TempDir(), "noticeboard.db")
	var stdout, stderr bytes.Buffer

	if code := run([]string{"set", "rates-key", "test-app", "--db", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("set rates-key exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "app ID saved") {
		t.Errorf("stdout = %q, want a saved message", stdout.String())
	}

	sqlDB := openDB(t, path)
	st, err := settings.Get(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("settings.Get: %v", err)
	}
	if st.RatesKey != "test-app" {
		t.Errorf("RatesKey = %q, want test-app", st.RatesKey)
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"set", "rates-key", "", "--db", path}, &stdout, &stderr); code != 0 {
		t.Fatalf("clear rates-key exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "app ID cleared") {
		t.Errorf("stdout = %q, want a cleared message", stdout.String())
	}
	st, err = settings.Get(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("settings.Get after clear: %v", err)
	}
	if st.RatesKey != "" {
		t.Errorf("RatesKey = %q after clear, want empty", st.RatesKey)
	}
}

func TestSetRatesKeyRejectsBadInput(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want int
	}{
		{name: "missing argument", args: []string{"set", "rates-key"}, want: 2},
		{name: "too many arguments", args: []string{"set", "rates-key", "one", "two"}, want: 2},
		{name: "internal whitespace", args: []string{"set", "rates-key", "bad key"}, want: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := run(tt.args, &stdout, &stderr); code != tt.want {
				t.Errorf("run(%v) = %d, want %d:\n%s", tt.args, code, tt.want, stderr.String())
			}
		})
	}
}

func TestOpenHelpAndUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"open", "--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("open --help exited %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "noticeboard open [--addr ADDR]") {
		t.Errorf("open usage = %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"open", "extra"}, &stdout, &stderr); code != 2 {
		t.Errorf("open extra exited %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), `unexpected argument "extra"`) {
		t.Errorf("open extra error = %q", stderr.String())
	}

	stderr.Reset()
	if code := run([]string{"open", "--addr"}, &stdout, &stderr); code != 2 {
		t.Errorf("open --addr without a value exited %d, want 2", code)
	}
}
