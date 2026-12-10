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
		{ID: "r1", Label: "Dépannage à distance", Mode: "prepaid", Cents: 2000, Active: true, PayTiming: "start"},
		{ID: "r2", Label: "Maintenance", Mode: "hourly", Cents: 4500, Active: true, PayTiming: "start"},
		{ID: "r3", Label: "Installation d'imprimante réseau et pilotes", Mode: "prepaid", Cents: 3500, Active: true, PayTiming: "end"},
		{ID: "r4", Label: "Assistance urgente", Mode: "hourly", Cents: 9000, Active: true, PayTiming: "end"},
		{ID: "r5", Label: "Sauvegarde", Mode: "prepaid", Cents: 1500, Active: true, PayTiming: "start"},
	}
	pending := &customerServiceBilling{Available: true, ActiveLicense: true, Terms: terms, Rates: rates}
	acceptedTerms := terms
	acceptedTerms.AcceptedAt = 1796890000
	active := &customerServiceBilling{
		Available: true, ActiveLicense: true, Terms: acceptedTerms, Rates: rates,
		Merchant: customerServiceMerchant{Enabled: true, AccountID: "acct_1Test"},
		Work: []customerServiceWork{
			{ID: "w1", Label: "Dépannage à distance", Mode: "prepaid", PayTiming: "start", State: "prepared", AmountCents: 2000, CreatedAt: 1796900000, CheckoutURL: "https://checkout.example.test/x"},
			{ID: "w2", Label: "Maintenance", Mode: "hourly", PayTiming: "start", State: "open", Authorized: true, HoldCents: 4500, CapMS: 3600000, AmountCents: 0, CreatedAt: 1796910000},
			{ID: "w3", Label: "Maintenance", Mode: "hourly", PayTiming: "start", State: "finished", Paid: true, AmountCents: 3375, CreatedAt: 1796920000},
			{ID: "w4", Label: "Dépannage à distance", Mode: "prepaid", PayTiming: "start", State: "cancelled", AmountCents: 2000, CreatedAt: 1796930000},
			{ID: "w5", Label: "Assistance urgente", Mode: "hourly", PayTiming: "end", State: "open", AmountCents: 0, CreatedAt: 1796940000},
			{ID: "w6", Label: "Installation d'imprimante réseau et pilotes", Mode: "prepaid", PayTiming: "end", State: "finished", AmountCents: 3500, CreatedAt: 1796950000},
			{ID: "w7", Label: "Maintenance", Mode: "hourly", PayTiming: "start", State: "prepared", HoldCents: 9000, CapMS: 7200000, CreatedAt: 1796960000, CheckoutURL: "https://checkout.example.test/y"},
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

// TestServicesWorkActionsFollowPaymentTiming checks the buttons offered for
// each payment timing and card-hold state (same rules as the website).
func TestServicesWorkActionsFollowPaymentTiming(t *testing.T) {
	SetLang(LangFR)
	names := func(w customerServiceWork) string {
		var out []string
		for _, a := range servicesWorkActions(w, true) {
			if a.kind == "open" {
				out = append(out, "link")
			} else {
				out = append(out, a.action)
			}
		}
		return strings.Join(out, ",")
	}
	cases := []struct {
		name string
		work customerServiceWork
		want string
	}{
		{"hold to prepare", customerServiceWork{Mode: "hourly", PayTiming: "start", State: "prepared"}, "checkout,cancel"},
		{"hold link sent", customerServiceWork{Mode: "hourly", PayTiming: "start", State: "prepared", CheckoutURL: "https://checkout.stripe.com/x"}, "link,cancel"},
		{"hold confirmed", customerServiceWork{Mode: "hourly", PayTiming: "start", State: "open", Authorized: true, CheckoutURL: "https://checkout.stripe.com/x"}, "finish,cancel"},
		{"hold to capture", customerServiceWork{Mode: "hourly", PayTiming: "start", State: "finished", Authorized: true, CheckoutURL: "https://checkout.stripe.com/x"}, "checkout"},
		{"hold captured", customerServiceWork{Mode: "hourly", PayTiming: "start", State: "finished", Paid: true}, ""},
		{"fixed price at the end, running", customerServiceWork{Mode: "prepaid", PayTiming: "end", State: "open"}, "finish,cancel"},
		{"fixed price at the end, finished", customerServiceWork{Mode: "prepaid", PayTiming: "end", State: "finished", AmountCents: 3500}, "checkout"},
		{"fixed price first, unpaid", customerServiceWork{Mode: "prepaid", PayTiming: "start", State: "prepared"}, "checkout,cancel"},
		{"fixed price first, paid", customerServiceWork{Mode: "prepaid", PayTiming: "start", State: "prepared", Paid: true}, "finish"},
		{"hourly at the end, finished", customerServiceWork{Mode: "hourly", PayTiming: "end", State: "finished", AmountCents: 900}, "checkout"},
	}
	for _, c := range cases {
		if got := names(c.work); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	if text, _ := servicesPaymentBadge(customerServiceWork{Mode: "hourly", PayTiming: "start", State: "open", Authorized: true, HoldCents: 4500}); !strings.Contains(text, "garanti") {
		t.Fatalf("hold badge: %q", text)
	}
}

// TestServiceBridgeRefusesUntilTheAPIAllowsTheConnection keeps the app from
// starting a metered session the API would refuse.
func TestServiceBridgeRefusesUntilTheAPIAllowsTheConnection(t *testing.T) {
	dir := t.TempDir()
	w := &ServiceWork{ID: "SVC-x", PeerID: "123456789", Mode: "hourly", PayTiming: "start", State: "prepared", HoldCents: 6000, CapMS: 3600000}
	if _, err := startServiceBridge("token", filepath.Join(dir, "session.json"), w); err == nil || !strings.Contains(err.Error(), "empreinte bancaire non confirmée") {
		t.Fatalf("bridge started before the hold: %v", err)
	}
	w.Authorized, w.ConnectedMS = true, 3600000
	if _, err := startServiceBridge("token", filepath.Join(dir, "session.json"), w); err == nil || !strings.Contains(err.Error(), "plafond de 1 h atteint") {
		t.Fatalf("bridge started past the ceiling: %v", err)
	}
	if got := serviceHoldCents(4500, 90); got != 6750 {
		t.Fatalf("hold amount %d", got)
	}
	if got := serviceRateChoice(ServiceRate{Label: "Maintenance", Mode: "hourly", Cents: 4500, PayTiming: "start"}); !strings.Contains(got, "empreinte bancaire") {
		t.Fatal(got)
	}
	if got := serviceCeilingWarning(&ServiceWork{Mode: "hourly", PayTiming: "start", State: "open", Authorized: true, CapMS: 3600000, ConnectedMS: 3600000 - 4*60000}); !strings.Contains(got, "Plus que 4 min") {
		t.Fatal(got)
	}
	if got := serviceWorkSummary(&ServiceWork{Label: "Maintenance", Mode: "hourly", PayTiming: "start", State: "open", Authorized: true, HoldCents: 4500, CapMS: 3600000}); !strings.Contains(got, "garanti (45.00 € bloqués") {
		t.Fatal(got)
	}
}
