package database

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestGoogleTrustedDeviceOptIn(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "google-trusted.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const email, password = "tech-gtd@example.test", "TechPass2026!"
	lic, err := CreateLicense(db, email, 365, 5, "Pro")
	if err != nil {
		t.Fatal(err)
	}
	if err = SetCustomerPassword(db, email, password); err != nil {
		t.Fatal(err)
	}
	secret, _, recovery, err := SetupCustomerTOTP(db, email)
	if err != nil {
		t.Fatal(err)
	}
	code, err := CalculateTOTP(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = EnableCustomerTOTPWithPassword(db, email, password, secret, code, recovery); err != nil {
		t.Fatal(err)
	}

	// A trusted device obtained through a normal password + 2FA login.
	passAuth, _, err := ValidateTechnicianEmailPassword(db, email, password, "", lic.LicenseID)
	if err != nil || !passAuth.Requires2FA {
		t.Fatalf("expected 2FA challenge, got %+v err=%v", passAuth, err)
	}
	_, _, devToken, err := VerifyTechnician2FAChallengeWithDevice(db, passAuth.ChallengeToken, recovery[0], true, "Workstation")
	if err != nil || devToken == "" {
		t.Fatalf("expected trusted device token, got %q err=%v", devToken, err)
	}

	// Off by default: Google + trusted device still asks for the code.
	if on, err := CustomerGoogleTrustedDeviceEnabled(db, email); err != nil || on {
		t.Fatalf("option must be off by default, got %v err=%v", on, err)
	}
	if res, _, err := ValidateTechnicianGoogle(db, email, "", lic.LicenseID, devToken); err != nil || !res.Requires2FA {
		t.Fatalf("Google bypassed 2FA without the opt-in: %+v err=%v", res, err)
	}
	if res, err := AuthenticateCustomerGoogle(db, email, devToken); err != nil || !res.Requires2FA {
		t.Fatalf("customer Google bypassed 2FA without the opt-in: %+v err=%v", res, err)
	}

	// Turning it on needs a valid factor.
	if err = SetCustomerGoogleTrustedDevice(db, email, true, ""); err == nil {
		t.Fatal("opt-in accepted without a code")
	}
	if err = SetCustomerGoogleTrustedDevice(db, email, true, "000000"); err == nil {
		t.Fatal("opt-in accepted with a wrong code")
	}
	if err = SetCustomerGoogleTrustedDevice(db, email, true, recovery[1]); err != nil {
		t.Fatalf("opt-in refused with a valid code: %v", err)
	}

	// On: Google + trusted device skips the code, for technician and customer.
	res, _, err := ValidateTechnicianGoogle(db, email, "", lic.LicenseID, devToken)
	if err != nil || res.Requires2FA || res.SessionToken == "" {
		t.Fatalf("technician Google with trusted device should open a session: %+v err=%v", res, err)
	}
	cres, err := AuthenticateCustomerGoogle(db, email, devToken)
	if err != nil || cres.Requires2FA || cres.SessionToken == "" {
		t.Fatalf("customer Google with trusted device should open a session: %+v err=%v", cres, err)
	}
	// Without a trusted device, or with an unknown one, the code is still required.
	for _, token := range []string{"", "not-a-device"} {
		if res, _, err := ValidateTechnicianGoogle(db, email, "", lic.LicenseID, token); err != nil || !res.Requires2FA {
			t.Fatalf("Google without a valid trusted device (%q) bypassed 2FA: %+v err=%v", token, res, err)
		}
		if res, err := AuthenticateCustomerGoogle(db, email, token); err != nil || !res.Requires2FA {
			t.Fatalf("customer Google without a valid trusted device (%q) bypassed 2FA: %+v err=%v", token, res, err)
		}
	}
	// An expired trusted device no longer counts.
	if _, err = db.Exec(`UPDATE customer_trusted_devices SET expires_at=? WHERE device_token_hash=?`, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), hashSessionToken(devToken)); err != nil {
		t.Fatal(err)
	}
	if res, _, err := ValidateTechnicianGoogle(db, email, "", lic.LicenseID, devToken); err != nil || !res.Requires2FA {
		t.Fatalf("expired trusted device bypassed 2FA: %+v err=%v", res, err)
	}

	// Turning it off needs nothing; disabling 2FA also resets it.
	if err = SetCustomerGoogleTrustedDevice(db, email, false, ""); err != nil {
		t.Fatalf("opt-out refused: %v", err)
	}
	if err = SetCustomerGoogleTrustedDevice(db, email, true, recovery[2]); err != nil {
		t.Fatal(err)
	}
	if err = DisableCustomerTOTP(db, email, password, recovery[3]); err != nil {
		t.Fatal(err)
	}
	if on, err := CustomerGoogleTrustedDeviceEnabled(db, email); err != nil || on {
		t.Fatalf("disabling 2FA must reset the opt-in, got %v err=%v", on, err)
	}
}

func TestGoogleTrustedDeviceRefusedForAdmin(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "google-trusted-admin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const email, password = "admin-gtd@example.test", "AdminPass2026!"
	if _, err = CreateLicense(db, email, 365, 5, "ADMIN"); err != nil {
		t.Fatal(err)
	}
	if err = SetCustomerPassword(db, email, password); err != nil {
		t.Fatal(err)
	}
	secret, _, recovery, err := SetupCustomerTOTP(db, email)
	if err != nil {
		t.Fatal(err)
	}
	code, err := CalculateTOTP(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err = EnableCustomerTOTPWithPassword(db, email, password, secret, code, recovery); err != nil {
		t.Fatal(err)
	}
	if err = SetCustomerGoogleTrustedDevice(db, email, true, recovery[0]); !errors.Is(err, ErrGoogleTrustedDeviceAdmin) {
		t.Fatalf("ADMIN account must not opt in, got %v", err)
	}
	// Even if the flag were set directly, it is ignored for ADMIN accounts.
	if _, err = db.Exec(`UPDATE customer_accounts SET google_trusted_device=1 WHERE email=?`, email); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if allowed, err := googleTrustedDeviceAllowedTx(tx, email); err != nil || allowed {
		t.Fatalf("ADMIN account must never be allowed, got %v err=%v", allowed, err)
	}
}
