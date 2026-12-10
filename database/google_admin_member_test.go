package database

import (
	"errors"
	"path/filepath"
	"testing"
)

// The holder of an ADMIN licence is refused Google sign-in (their session is an
// admin session), but the technicians of that licence's team are not: their
// sessions carry team_member_id and are never accepted as admin sessions.
func TestGoogleLoginAdminOwnerRefusedTeamMemberAllowed(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "google-admin-member.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	owner, err := EnsureCustomer(db, "admin-owner@example.test", "business", "Admin")
	if err != nil {
		t.Fatal(err)
	}
	lic, err := CreateLicense(db, owner.Email, 365, 5, "ADMIN")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = ValidateTechnicianGoogle(db, owner.Email, ""); !errors.Is(err, ErrGoogleAdminOwner) {
		t.Fatalf("ADMIN holder must be refused with ErrGoogleAdminOwner, got %v", err)
	}
	if _, _, err = ValidateTechnicianGoogle(db, owner.Email, "", lic.LicenseID); !errors.Is(err, ErrGoogleAdminOwner) {
		t.Fatalf("ADMIN holder with explicit licence must be refused, got %v", err)
	}

	m, err := CreateTeamInvitation(db, owner.ID, lic.LicenseID, "tech-member@example.test", nil)
	if err != nil {
		t.Fatal(err)
	}
	// A pending invitation is not enough.
	if _, _, err = ValidateTechnicianGoogle(db, "tech-member@example.test", ""); err == nil {
		t.Fatal("pending invitation must not sign in with Google")
	}
	token, _, err := IssueTeamInvitationToken(db, owner.ID, m.MemberID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = AcceptTeamInvitation(db, token); err != nil {
		t.Fatal(err)
	}

	res, got, err := ValidateTechnicianGoogle(db, "tech-member@example.test", "")
	if err != nil {
		t.Fatalf("team member of the ADMIN licence must sign in with Google, got %v", err)
	}
	if got.LicenseID != lic.LicenseID || res.SessionToken == "" || res.Requires2FA {
		t.Fatalf("unexpected result %+v lic=%s", res, got.LicenseID)
	}
	if mb, err := TeamMemberForSession(db, res.SessionToken); err != nil || mb == nil || mb.MemberID != m.MemberID {
		t.Fatalf("session must be bound to the team member, got %+v err=%v", mb, err)
	}
	if err = ValidateAdminSession(db, res.SessionToken); err == nil {
		t.Fatal("a team member's Google session must never be an admin session")
	}

	// Once revoked, the member can no longer sign in.
	if err = RevokeTeamMember(db, owner.ID, m.MemberID); err != nil {
		t.Fatal(err)
	}
	if _, _, err = ValidateTechnicianGoogle(db, "tech-member@example.test", ""); err == nil {
		t.Fatal("revoked member must not sign in with Google")
	}
}
