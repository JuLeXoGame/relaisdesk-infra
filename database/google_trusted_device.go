package database

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Google authenticates only the first factor. A trusted device token is issued
// only after a successful second factor on that device and is kept in the OS
// credential vault, so it acts as a possession factor. Each account may opt in
// to accept "Google + trusted device" without a code. The option is off by
// default, requires a valid 2FA code to turn on, resets when 2FA is disabled,
// and is never honoured for accounts tied to an ADMIN licence. The email code
// stays unavailable after Google (same mailbox), whatever this option says.

var ErrGoogleTrustedDeviceAdmin = errors.New("option indisponible pour les comptes administrateur")

func accountHasAdminLicenseTx(tx *sql.Tx, email string) (bool, error) {
	var admin int
	err := tx.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM licences l
			WHERE UPPER(TRIM(COALESCE(l.notes, ''))) = 'ADMIN'
			  AND (LOWER(l.email) = LOWER(?)
			       OR l.customer_id IN (SELECT customer_id FROM customer_users WHERE LOWER(email) = LOWER(?)))
		)`, email, email).Scan(&admin)
	return admin == 1, err
}

func googleTrustedDeviceAllowedTx(tx *sql.Tx, email string) (bool, error) {
	var on int
	err := tx.QueryRow(`SELECT COALESCE(google_trusted_device, 0) FROM customer_accounts WHERE email = ? COLLATE NOCASE`, email).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil || on != 1 {
		return false, err
	}
	admin, err := accountHasAdminLicenseTx(tx, email)
	if err != nil {
		return false, err
	}
	return !admin, nil
}

// useTrustedDeviceTx reports whether token is a live trusted device of email
// and, if so, records its use.
func useTrustedDeviceTx(tx *sql.Tx, email, token string, now time.Time) (bool, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return false, nil
	}
	var exists int
	err := tx.QueryRow(`
		SELECT 1 FROM customer_trusted_devices
		WHERE device_token_hash = ? AND email = ? COLLATE NOCASE AND expires_at > ?
	`, hashSessionToken(token), email, now.Format(time.RFC3339)).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(`UPDATE customer_trusted_devices SET last_used_at = ? WHERE device_token_hash = ?`, now.Format(time.RFC3339), hashSessionToken(token)); err != nil {
		return false, err
	}
	return true, nil
}

// googleTrustedDeviceBypassTx decides whether a Google sign-in may skip the
// second factor: the account opted in and the token is one of its live
// trusted devices.
func googleTrustedDeviceBypassTx(tx *sql.Tx, email, token string, now time.Time) (bool, error) {
	if strings.TrimSpace(token) == "" {
		return false, nil
	}
	allowed, err := googleTrustedDeviceAllowedTx(tx, email)
	if err != nil || !allowed {
		return false, err
	}
	return useTrustedDeviceTx(tx, email, token, now)
}

func firstDeviceToken(deviceToken []string) string {
	if len(deviceToken) == 0 {
		return ""
	}
	return strings.TrimSpace(deviceToken[0])
}

// CustomerGoogleTrustedDeviceEnabled reports the account's opt-in.
func CustomerGoogleTrustedDeviceEnabled(db *sql.DB, email string) (bool, error) {
	var on int
	err := db.QueryRow(`SELECT COALESCE(google_trusted_device, 0) FROM customer_accounts WHERE email = ? COLLATE NOCASE`, strings.ToLower(strings.TrimSpace(email))).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return on == 1, err
}

// SetCustomerGoogleTrustedDevice turns the opt-in on (2FA must be active and
// a valid authenticator or recovery code is consumed) or off (always allowed).
func SetCustomerGoogleTrustedDevice(db *sql.DB, email string, enabled bool, code string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return errors.New("adresse e-mail requise")
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	value := 0
	if enabled {
		admin, err := accountHasAdminLicenseTx(tx, email)
		if err != nil {
			return err
		}
		if admin {
			return ErrGoogleTrustedDeviceAdmin
		}
		if strings.TrimSpace(code) == "" {
			return errors.New("code de validation requis")
		}
		if err = consumeMFACodeTx(tx, "", email, code, time.Now().UTC()); err != nil {
			// Persist the MFA failure counter.
			_ = tx.Commit()
			return err
		}
		value = 1
	}
	res, err := tx.Exec(`UPDATE customer_accounts SET google_trusted_device = ? WHERE email = ? COLLATE NOCASE`, value, email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("compte introuvable")
	}
	return tx.Commit()
}
