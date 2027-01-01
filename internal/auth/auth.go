// Package auth manages the single administrator password (DESIGN.md section 4.1),
// password hashing, login checks and server-side sessions (section 4.2).
package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

// Input errors. Callers can test them with errors.Is.
var (
	ErrEmptyPassword   = errors.New("password must not be empty")
	ErrPasswordTooLong = errors.New("password must be at most 72 bytes")
)

// maxPasswordBytes is the most bytes bcrypt uses. Longer passwords are rejected rather than truncated.
const maxPasswordBytes = 72

// ValidatePassword reports whether pw may be used. It counts bytes, not characters.
func ValidatePassword(pw string) error {
	switch {
	case pw == "":
		return ErrEmptyPassword
	case len(pw) > maxPasswordBytes:
		return ErrPasswordTooLong
	}
	return nil
}

// HashPassword returns the bcrypt hash of pw at bcrypt.DefaultCost.
func HashPassword(pw string) (string, error) {
	if err := ValidatePassword(pw); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

// checkPassword reports whether pw matches the bcrypt hash.
func checkPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

// Authenticate reports whether password matches the administrator password.
// With no administrator password set, it returns false and no error.
func Authenticate(ctx context.Context, db *sql.DB, password string) (bool, error) {
	var storedHash string
	err := db.QueryRowContext(ctx, `SELECT password_hash FROM admins WHERE id = 1`).Scan(&storedHash)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read admin: %w", err)
	}
	return checkPassword(storedHash, password), nil
}

// AdminExists reports whether the administrator password has been set.
func AdminExists(ctx context.Context, db *sql.DB) (bool, error) {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM admins`).Scan(&n); err != nil {
		return false, fmt.Errorf("count admins: %w", err)
	}
	return n > 0, nil
}

// UpsertAdmin creates the administrator password, or replaces it if one exists.
// The password is hashed. In one transaction it also deletes every session, so
// existing logins end.
func UpsertAdmin(ctx context.Context, db *sql.DB, password string) error {
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("save admin: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO admins (id, password_hash) VALUES (1, ?)
		ON CONFLICT(id) DO UPDATE SET password_hash = excluded.password_hash`,
		hash); err != nil {
		return fmt.Errorf("save admin: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions`); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("save admin: %w", err)
	}
	return nil
}
