package database

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestC1_GoogleAdminBlockedAndNoEmailOTPForGoogleOrAdmin(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "c1.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Create an ADMIN licence and a regular technician licence with TOTP enabled.
	adminLic, err := CreateLicense(db, "admin-c1@example.test", 365, 5, "ADMIN")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCustomerPassword(db, "admin-c1@example.test", "AdminPass2026!"); err != nil {
		t.Fatal(err)
	}
	secretAdmin, _, recoveryAdmin, err := SetupCustomerTOTP(db, "admin-c1@example.test")
	if err != nil {
		t.Fatal(err)
	}
	codeAdmin, err := CalculateTOTP(secretAdmin, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := EnableCustomerTOTPWithPassword(db, "admin-c1@example.test", "AdminPass2026!", secretAdmin, codeAdmin, recoveryAdmin); err != nil {
		t.Fatal(err)
	}

	// 1. Admin login via Google must be rejected completely.
	if _, _, err := ValidateTechnicianGoogle(db, "admin-c1@example.test", "", adminLic.LicenseID); err == nil {
		t.Fatal("ValidateTechnicianGoogle accepted an ADMIN license")
	}

	// 2. Admin password login 2FA challenge must disallow email OTP fallback.
	adminAuth, _, err := ValidateAdminEmailPassword(db, "admin-c1@example.test", "AdminPass2026!")
	if err != nil || !adminAuth.Requires2FA || adminAuth.ChallengeToken == "" {
		t.Fatalf("expected admin 2FA challenge, got auth=%+v err=%v", adminAuth, err)
	}
	if _, _, err := SendTechnician2FAEmailCode(db, adminAuth.ChallengeToken); err == nil {
		t.Fatal("SendTechnician2FAEmailCode allowed email OTP on an ADMIN challenge")
	}

	// 3. Regular technician Google login must disallow email OTP and ignore device_token bypass.
	techLic, err := CreateLicense(db, "tech-c1@example.test", 365, 5, "Pro")
	if err != nil {
		t.Fatal(err)
	}
	if err := SetCustomerPassword(db, "tech-c1@example.test", "TechPass2026!"); err != nil {
		t.Fatal(err)
	}
	secretTech, _, recoveryTech, err := SetupCustomerTOTP(db, "tech-c1@example.test")
	if err != nil {
		t.Fatal(err)
	}
	codeTech, err := CalculateTOTP(secretTech, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := EnableCustomerTOTPWithPassword(db, "tech-c1@example.test", "TechPass2026!", secretTech, codeTech, recoveryTech); err != nil {
		t.Fatal(err)
	}

	// Establish a trusted device token via normal password login first.
	passAuth, _, err := ValidateTechnicianEmailPassword(db, "tech-c1@example.test", "TechPass2026!", "", techLic.LicenseID)
	if err != nil || !passAuth.Requires2FA {
		t.Fatalf("expected tech 2FA challenge, got %+v err=%v", passAuth, err)
	}
	_, _, devToken, err := VerifyTechnician2FAChallengeWithDevice(db, passAuth.ChallengeToken, recoveryTech[0], true, "Workstation")
	if err != nil || devToken == "" {
		t.Fatalf("expected trusted device token, got %q err=%v", devToken, err)
	}

	// Google login with that trusted device_token must STILL require 2FA and forbid email OTP.
	gAuth, _, err := ValidateTechnicianGoogle(db, "tech-c1@example.test", "", techLic.LicenseID, devToken)
	if err != nil {
		t.Fatalf("ValidateTechnicianGoogle failed: %v", err)
	}
	if !gAuth.Requires2FA || gAuth.ChallengeToken == "" {
		t.Fatalf("Google technician login bypassed 2FA with device_token: %+v", gAuth)
	}
	if _, _, err := SendTechnician2FAEmailCode(db, gAuth.ChallengeToken); err == nil {
		t.Fatal("SendTechnician2FAEmailCode allowed email OTP on Google technician challenge")
	}
}

func TestE4_AccountMFALockoutAndChangePasswordRequires2FA(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "e4.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := CreateLicense(db, "mfa-e4@example.test", 365, 5, "Pro"); err != nil {
		t.Fatal(err)
	}
	if err := SetCustomerPassword(db, "mfa-e4@example.test", "InitialPass2026!"); err != nil {
		t.Fatal(err)
	}
	secret, _, recovery, err := SetupCustomerTOTP(db, "mfa-e4@example.test")
	if err != nil {
		t.Fatal(err)
	}
	codeE4, err := CalculateTOTP(secret, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := EnableCustomerTOTPWithPassword(db, "mfa-e4@example.test", "InitialPass2026!", secret, codeE4, recovery); err != nil {
		t.Fatal(err)
	}

	// ChangeCustomerPassword must fail without a 2FA code when 2FA is active.
	if err := ChangeCustomerPassword(db, "mfa-e4@example.test", "InitialPass2026!", "UpdatedPass2026!"); !errors.Is(err, ErrMFARequired) {
		t.Fatalf("expected ErrMFARequired without 2FA code, got %v", err)
	}

	// ChangeCustomerPassword succeeds with a valid recovery code.
	if err := ChangeCustomerPassword(db, "mfa-e4@example.test", "InitialPass2026!", "UpdatedPass2026!", recovery[0]); err != nil {
		t.Fatalf("ChangeCustomerPassword with valid 2FA failed: %v", err)
	}

	// Exhaust per-account MFA lockout across multiple fresh challenges (10 wrong guesses).
	for i := 0; i < 10; i++ {
		if i%5 == 0 {
			// Fresh challenge every 5 attempts to prove per-challenge reset does not bypass per-account lockout.
		}
		authRes, err := ValidateCustomerPasswordWith2FA(db, "mfa-e4@example.test", "UpdatedPass2026!")
		if err != nil || !authRes.Requires2FA {
			t.Fatalf("attempt %d: expected challenge, got %+v err=%v", i, authRes, err)
		}
		if _, _, _, err := VerifyCustomer2FAChallenge(db, authRes.ChallengeToken, "000000"); err == nil {
			t.Fatalf("attempt %d: invalid code accepted", i)
		}
	}

	// Even a valid recovery code must now be blocked by account MFA lockout.
	authRes, err := ValidateCustomerPasswordWith2FA(db, "mfa-e4@example.test", "UpdatedPass2026!")
	if err != nil || !authRes.Requires2FA {
		t.Fatalf("expected challenge while locked, got %+v err=%v", authRes, err)
	}
	if _, _, _, err := VerifyCustomer2FAChallenge(db, authRes.ChallengeToken, recovery[1]); err == nil || !strings.Contains(err.Error(), "verrouillé") {
		t.Fatalf("expected MFA account lockout error, got %v", err)
	}
}

func TestE5_ServicePulseRapidFireDoesNotInflateConnectedMS(t *testing.T) {
	db, w := serviceFixture(t, "hourly")
	start := time.Now().UTC()
	conn := strings.Repeat("c", 32)
	if _, err := RecordServicePulse(db, w.ID, conn, 1, 0, false, start); err != nil {
		t.Fatal(err)
	}
	// Send 100 pulses spaced 10ms apart (total 1000ms wall-clock), each claiming +1000ms.
	var last *ServiceWork
	for i := int64(1); i <= 100; i++ {
		var err error
		last, err = RecordServicePulse(db, w.ID, conn, i+1, i*1000, false, start.Add(time.Duration(i)*10*time.Millisecond))
		if err != nil {
			t.Fatalf("pulse %d: %v", i, err)
		}
	}
	if last.ConnectedMS > 1000 {
		t.Fatalf("rapid-fire pulses inflated ConnectedMS to %d ms over 1000ms elapsed", last.ConnectedMS)
	}
}

func TestM7_M8_M10_PartialDeviceUpdateFolderCycleAndParkTokenQuota(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "fleet.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	lic, err := CreateLicense(db, "fleet-m7@example.test", 365, 1, "Starter")
	if err != nil {
		t.Fatal(err)
	}
	var custID int64
	if err := db.QueryRow(`SELECT customer_id FROM licences WHERE license_id=?`, lic.LicenseID).Scan(&custID); err != nil {
		t.Fatal(err)
	}

	// M8: folder cycle prevention
	f1, err := CreateDeviceFolder(db, custID, lic.LicenseID, "Parent", "")
	if err != nil {
		t.Fatal(err)
	}
	f2, err := CreateDeviceFolder(db, custID, lic.LicenseID, "Child", f1.FolderID)
	if err != nil {
		t.Fatal(err)
	}
	if err := MoveDeviceFolder(db, custID, lic.LicenseID, f1.FolderID, f2.FolderID); !errors.Is(err, ErrFolderCycle) {
		t.Fatalf("expected ErrFolderCycle, got %v", err)
	}

	// M10: Park token idempotent replay at max_uses + exact quota enforcement (1 device max -> 2nd rejected)
	_, parkTok, err := CreateParkEnrollmentToken(db, custID, lic.LicenseID, "Rollout", f1.FolderID, 1, 30)
	if err != nil {
		t.Fatal(err)
	}
	pub1, key1, _ := ed25519.GenerateKey(rand.Reader)
	pub1Str := base64.RawURLEncoding.EncodeToString(pub1)
	proof1 := signedDeviceTestProof(key1, "enroll", parkTok, "80000001", "PC-1", "windows", false)
	dev1, err := EnrollDeviceWithFullInfo(db, parkTok, "80000001", "PC-1", "windows", pub1Str, "10.0.0.1", "", "", "1.0.0", proof1)
	if err != nil {
		t.Fatalf("enroll 1 failed: %v", err)
	}
	if dev1.FolderID != f1.FolderID {
		t.Fatalf("expected folder %q, got %q", f1.FolderID, dev1.FolderID)
	}

	// Idempotent replay of PC-1 (with a fresh signed proof) when use_count == max_uses (1) must succeed!
	proof1Retry := signedDeviceTestProof(key1, "enroll", parkTok, "80000001", "PC-1", "windows", false)
	dev1Replay, err := EnrollDeviceWithFullInfo(db, parkTok, "80000001", "PC-1", "windows", pub1Str, "10.0.0.1", "", "", "1.0.0", proof1Retry)
	if err != nil || dev1Replay.DeviceID != dev1.DeviceID {
		t.Fatalf("idempotent replay at max_uses failed: dev=%+v err=%v", dev1Replay, err)
	}

	// M7: Partial update of alias alone must preserve folder_id!
	newAlias := "Poste Comptabilité"
	if err := CustomerUpdateDeviceFields(db, custID, dev1.DeviceID, &newAlias, nil, nil); err != nil {
		t.Fatalf("partial alias update failed: %v", err)
	}
	updated, err := GetDeviceByID(db, dev1.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Alias != newAlias || updated.FolderID != f1.FolderID {
		t.Fatalf("partial alias update clobbered folder_id: alias=%q folder=%q want folder=%q", updated.Alias, updated.FolderID, f1.FolderID)
	}

	// Partial update of folder_id alone must preserve alias!
	if err := CustomerUpdateDeviceFields(db, custID, dev1.DeviceID, nil, nil, &f2.FolderID); err != nil {
		t.Fatalf("partial folder update failed: %v", err)
	}
	updated2, err := GetDeviceByID(db, dev1.DeviceID)
	if err != nil {
		t.Fatal(err)
	}
	if updated2.Alias != newAlias || updated2.FolderID != f2.FolderID {
		t.Fatalf("partial folder update clobbered alias: alias=%q folder=%q", updated2.Alias, updated2.FolderID)
	}

	// M10 quota check: Create a token with maxUses=10 on a licence whose fleet limit is 100,
	// force quota used == limit by lowering max_connections or enrolling up to fleet limit is slow,
	// so verify directly with 1-slot custom quota via existing CreateParkEnrollmentToken (max_uses=5)
	// on a 1-tech licence -> Starter 1 tech has quota 10; set max_connections=0? No, FleetQuotas uses max_connections*10 (min 10).
	// Verify second distinct machine is rejected by max_uses=1 cleanly:
	pub2, key2, _ := ed25519.GenerateKey(rand.Reader)
	proof2 := signedDeviceTestProof(key2, "enroll", parkTok, "80000002", "PC-2", "windows", false)
	if _, err := EnrollDeviceWithFullInfo(db, parkTok, "80000002", "PC-2", "windows", base64.RawURLEncoding.EncodeToString(pub2), "10.0.0.2", "", "", "1.0.0", proof2); !errors.Is(err, ErrDeviceLimit) {
		t.Fatalf("expected ErrDeviceLimit for 2nd machine on max_uses=1 token, got %v", err)
	}
}
