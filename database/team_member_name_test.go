package database

import (
	"errors"
	"strings"
	"testing"
)

func TestTeamMemberNameIsStoredAndEditable(t *testing.T) {
	db, owner, lic, folder := teamFixture(t)
	m, err := CreateNamedTeamInvitation(db, owner.ID, lic.LicenseID, "tech@example.com",
		TeamMemberName{FirstName: "  Jean   Pierre ", LastName: "Dupont "}, []string{folder.FolderID})
	if err != nil {
		t.Fatal(err)
	}
	if m.FirstName != "Jean Pierre" || m.LastName != "Dupont" {
		t.Fatalf("name not normalized: %q %q", m.FirstName, m.LastName)
	}
	members, err := ListOwnedTeamMembers(db, owner.ID)
	if err != nil || len(members) != 1 || members[0].FirstName != "Jean Pierre" || members[0].LastName != "Dupont" {
		t.Fatalf("listed member %+v err=%v", members, err)
	}

	// Updating folders only keeps the name.
	if err = UpdateTeamFolders(db, owner.ID, m.MemberID, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := teamMember(db, m.MemberID)
	if got.FirstName != "Jean Pierre" || got.LastName != "Dupont" || len(got.Folders) != 0 {
		t.Fatalf("folder update changed the name: %+v", got)
	}

	// The owner can rename, and clear the name.
	if err = UpdateTeamMember(db, owner.ID, m.MemberID, []string{folder.FolderID}, &TeamMemberName{FirstName: "Marie", LastName: "Curie"}); err != nil {
		t.Fatal(err)
	}
	got, _ = teamMember(db, m.MemberID)
	if got.FirstName != "Marie" || got.LastName != "Curie" || len(got.Folders) != 1 {
		t.Fatalf("rename failed: %+v", got)
	}
	if err = UpdateTeamMember(db, owner.ID, m.MemberID, nil, &TeamMemberName{}); err != nil {
		t.Fatal(err)
	}
	got, _ = teamMember(db, m.MemberID)
	if got.FirstName != "" || got.LastName != "" {
		t.Fatalf("name not cleared: %+v", got)
	}

	// Another owner cannot rename this member.
	other, err := EnsureCustomer(db, "other@example.com", "business", "Other")
	if err != nil {
		t.Fatal(err)
	}
	if err = UpdateTeamMember(db, other.ID, m.MemberID, nil, &TeamMemberName{FirstName: "X"}); !errors.Is(err, ErrTeamAccess) {
		t.Fatalf("foreign owner renamed member: %v", err)
	}

	// Invalid names are refused and change nothing.
	for _, bad := range []TeamMemberName{
		{FirstName: strings.Repeat("a", MaxTeamMemberNameLength+1)},
		{LastName: "Dupont‮"},
		{FirstName: "Jean\x00"},
		{FirstName: string([]byte{0xff})},
	} {
		if err = UpdateTeamMember(db, owner.ID, m.MemberID, nil, &bad); !errors.Is(err, ErrTeamMemberName) {
			t.Fatalf("bad name %q accepted: %v", bad, err)
		}
		if _, err = CreateNamedTeamInvitation(db, owner.ID, lic.LicenseID, "bad@example.com", bad, nil); !errors.Is(err, ErrTeamMemberName) {
			t.Fatalf("bad invitation name %q accepted: %v", bad, err)
		}
	}
	if got, _ = teamMember(db, m.MemberID); got.FirstName != "" {
		t.Fatalf("refused name was stored: %+v", got)
	}
	if n := len(must(ListOwnedTeamMembers(db, owner.ID))); n != 1 {
		t.Fatalf("refused invitation was created: %d members", n)
	}

	// Re-inviting a revoked address replaces the recorded name.
	if err = RevokeTeamMember(db, owner.ID, m.MemberID); err != nil {
		t.Fatal(err)
	}
	again, err := CreateNamedTeamInvitation(db, owner.ID, lic.LicenseID, "tech@example.com", TeamMemberName{FirstName: "Paul"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ = teamMember(db, again.MemberID); got.FirstName != "Paul" || got.LastName != "" {
		t.Fatalf("re-invitation kept old name: %+v", got)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
