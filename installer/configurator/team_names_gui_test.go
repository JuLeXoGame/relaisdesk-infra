package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

// TestTeamNamesRender builds the team rows, the invite form and the edit
// dialog content with names. With RELAISDESK_PREVIEW_DIR set, it saves
// screenshots of each.
func TestTeamNamesRender(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(&relaisDeskTheme{})
	SetLang(LangFR)
	noop := func(int) {}
	folders := []customerFolder{
		{FolderID: "f1", Name: "Compta", LicenseID: "LIC-1"},
		{FolderID: "f2", Name: "Technique", LicenseID: "LIC-1"},
	}
	names := map[string]string{"f1": "Compta", "f2": "Technique"}
	past := time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339)
	future := time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)
	members := []customerTeamMember{
		{MemberID: "m1", LicenseID: "LIC-1", Email: "ada@example.test", FirstName: "Ada", LastName: "Lovelace", Status: "active", FolderIDs: []string{"f1"}},
		{MemberID: "m2", LicenseID: "LIC-1", Email: "sans-nom@example.test", Status: "invited", InviteExpiresAt: future},
		{MemberID: "m3", LicenseID: "LIC-1", Email: "grace@example.test", FirstName: "Grace", LastName: "Hopper", Status: "invited", InviteExpiresAt: past, FolderIDs: []string{"f1", "f2"}},
	}
	rows := container.NewVBox()
	for _, m := range members {
		rows.Add(buildTeamMemberRow(m, names, folders, 1, noop))
	}
	if s, _ := teamMemberStatus(members[2]); s != T("team_status_expired") {
		t.Fatalf("expired invitation shown as %q", s)
	}
	d := teamMemberDialogContent(members[0], folders)
	if d.firstName.Text != "Ada" || d.lastName.Text != "Lovelace" {
		t.Fatalf("edit dialog must be prefilled, got %q %q", d.firstName.Text, d.lastName.Text)
	}
	invite := teamInviteForm([]string{"LIC-1 (pro)"}, map[string]string{"LIC-1 (pro)": "LIC-1"}, folders, 1, noop)
	shots := map[string]struct {
		obj  fyne.CanvasObject
		size fyne.Size
	}{
		"team-rows":   {createSectionBox(container.NewVBox(servicesTitle("Membres"), rows)), fyne.NewSize(1100, 400)},
		"team-invite": {invite, fyne.NewSize(700, 520)},
		"team-edit":   {container.NewPadded(d.content), fyne.NewSize(520, 470)},
	}
	if !teamNamesValid("Ada", "Lovelace") || teamNamesValid(string(make([]rune, 81)), "") {
		t.Fatal("name length check")
	}
	out := os.Getenv("RELAISDESK_PREVIEW_DIR")
	for name, s := range shots {
		w := test.NewWindow(container.NewStack(widget.NewLabel(""), s.obj))
		w.Resize(s.size)
		img := w.Canvas().Capture()
		if out != "" {
			f, err := os.Create(filepath.Join(out, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, img)
			f.Close()
		}
		w.Close()
	}
}
