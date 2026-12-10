package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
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
