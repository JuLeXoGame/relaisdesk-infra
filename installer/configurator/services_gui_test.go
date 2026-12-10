package main

import (
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
)

func servicesFixtures() map[string]*customerServiceBilling {
	terms := customerServiceTerms{Version: "2026-09-24-prestations-v2", URL: "https://relaisdesk.fr/cgv-prestations.html"}
	rates := []customerServiceRate{
		{ID: "r1", Label: "Dépannage à distance", Mode: "prepaid", Cents: 2000, Active: true},
		{ID: "r2", Label: "Maintenance", Mode: "hourly", Cents: 4500, Active: true},
		{ID: "r3", Label: "Installation d'imprimante réseau et pilotes", Mode: "prepaid", Cents: 3500, Active: true},
		{ID: "r4", Label: "Assistance urgente", Mode: "hourly", Cents: 9000, Active: true},
		{ID: "r5", Label: "Sauvegarde", Mode: "prepaid", Cents: 1500, Active: true},
	}
	pending := &customerServiceBilling{Available: true, ActiveLicense: true, Terms: terms, Rates: rates}
	acceptedTerms := terms
	acceptedTerms.AcceptedAt = 1796890000
	active := &customerServiceBilling{
		Available: true, ActiveLicense: true, Terms: acceptedTerms, Rates: rates,
		Merchant: customerServiceMerchant{Enabled: true, AccountID: "acct_1Test"},
		Work: []customerServiceWork{
			{ID: "w1", Label: "Dépannage à distance", Mode: "prepaid", State: "prepared", AmountCents: 2000, CreatedAt: 1796900000, CheckoutURL: "https://checkout.example.test/x"},
			{ID: "w2", Label: "Maintenance", Mode: "hourly", State: "open", AmountCents: 0, CreatedAt: 1796910000},
			{ID: "w3", Label: "Maintenance", Mode: "hourly", State: "finished", Paid: true, AmountCents: 6750, CreatedAt: 1796920000},
			{ID: "w4", Label: "Dépannage à distance", Mode: "prepaid", State: "cancelled", AmountCents: 2000, CreatedAt: 1796930000},
		},
	}
	empty := &customerServiceBilling{Available: true, ActiveLicense: true, Terms: terms}
	return map[string]*customerServiceBilling{"pending": pending, "active": active, "empty": empty}
}

// TestServicesContentRenders builds the services tab for each state. With
// RELAISDESK_PREVIEW_DIR set, it also saves a screenshot of each one.
func TestServicesContentRenders(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	a.Settings().SetTheme(&relaisDeskTheme{})
	SetLang(LangFR)
	noop := func(int) {}
	out := os.Getenv("RELAISDESK_PREVIEW_DIR")
	for name, nav := range servicesFixtures() {
		for _, size := range []fyne.Size{{Width: 1440, Height: 860}, {Width: 760, Height: 1200}} {
			w := test.NewWindow(container.NewVScroll(servicesContent(nav, 1, noop, noop)))
			w.Resize(size)
			img := w.Canvas().Capture()
			if img == nil {
				t.Fatalf("%s: nothing rendered", name)
			}
			if out != "" {
				f, err := os.Create(filepath.Join(out, name+"-"+itoa(int(size.Width))+".png"))
				if err != nil {
					t.Fatal(err)
				}
				_ = png.Encode(f, img)
				f.Close()
			}
			w.Close()
		}
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

// Clicking "Accepter les conditions" in the app must send the acceptance with
// the version and fingerprint the API returned, then reload the tab.
func TestServicesAcceptTermsButtonSendsRequest(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	SetLang(LangFR)
	oldURL, oldTransport := APIURL, http.DefaultTransport
	customerSessionMu.Lock()
	oldToken := customerSessionToken
	customerSessionToken = "sess-terms"
	customerSessionMu.Unlock()
	t.Cleanup(func() {
		APIURL = oldURL
		http.DefaultTransport = oldTransport
		customerSessionMu.Lock()
		customerSessionToken = oldToken
		customerSessionMu.Unlock()
	})
	APIURL = "https://customer.invalid"
	posted := make(chan map[string]any, 1)
	http.DefaultTransport = fleetAPITransport(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/service-billing/terms/accept") && r.Header.Get("Authorization") == "Bearer sess-terms" {
			var got map[string]any
			_ = json.NewDecoder(r.Body).Decode(&got)
			posted <- got
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: http.Header{}}, nil
	})
	nav := servicesFixtures()["pending"]
	nav.Terms.SHA256 = "abc123"
	reloaded := make(chan int, 1)
	w := test.NewWindow(servicesContent(nav, 7, func(id int) { reloaded <- id }, func(int) {}))
	defer w.Close()
	var accept *widget.Button
	var find func(o fyne.CanvasObject)
	find = func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *widget.Button:
			if v.Text == T("services_terms_accept_btn") {
				accept = v
			}
		case *fyne.Container:
			for _, c := range v.Objects {
				find(c)
			}
		}
	}
	find(w.Content())
	if accept == nil || accept.Disabled() {
		t.Fatal("accept button missing or disabled")
	}
	test.Tap(accept)
	select {
	case got := <-posted:
		if got["accepted"] != true || got["version"] != nav.Terms.Version || got["sha256"] != "abc123" {
			t.Fatalf("acceptance body %v", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no acceptance request sent")
	}
	select {
	case id := <-reloaded:
		if id != 7 {
			t.Fatalf("reloaded panel %d", id)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("tab not reloaded after acceptance")
	}
}
