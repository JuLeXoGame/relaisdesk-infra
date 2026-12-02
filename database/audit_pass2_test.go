package database

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE8_RetentionAndDeleteOrderWithCryptoQuotes(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "e8.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Create two expired unpaid crypto orders with crypto_quotes rows.
	o1, err := CreateOrder(db, "ret1@example.test", "starter", 1, "crypto_btc", "Test 1", "")
	if err != nil {
		t.Fatal(err)
	}
	o2, err := CreateOrder(db, "ret2@example.test", "starter", 1, "crypto_btc", "Test 2", "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, o := range []*Order{o1, o2} {
		if err := CreateCryptoQuote(db, &CryptoQuote{
			OrderID: o.OrderID, Asset: "BTC", AmountCrypto: "0.00024900", RateEUR: "100000",
			QuotedAt: now.Add(-120 * 24 * time.Hour), ExpiresAt: now.Add(-119 * 24 * time.Hour),
			PayAddress: "bc1qtest",
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE orders SET status='cancelled', expires_at=? WHERE order_id=?`, now.AddDate(0, -4, 0).Format(time.RFC3339), o.OrderID); err != nil {
			t.Fatal(err)
		}
	}

	// DeleteOrder must succeed on crypto order without payments.
	if err := DeleteOrder(db, o1.OrderID); err != nil {
		t.Fatalf("E8: DeleteOrder failed on crypto order: %v", err)
	}

	// PurgeExpiredOperationalData must succeed and remove o2 without FK error.
	res, err := PurgeExpiredOperationalData(db, now)
	if err != nil {
		t.Fatalf("E8: PurgeExpiredOperationalData failed with FK error: %v", err)
	}
	if res.UnpaidOrders != 1 {
		t.Fatalf("E8: expected 1 unpaid order purged, got %d", res.UnpaidOrders)
	}
}

func TestE9_ListOpenCryptoQuotesExcludesNonPendingOrders(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "e9.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	oPaid, err := CreateOrder(db, "paid@example.test", "starter", 1, "crypto_btc", "Paid", "")
	if err != nil {
		t.Fatal(err)
	}
	oPend, err := CreateOrder(db, "pend@example.test", "starter", 1, "crypto_btc", "Pending", "")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, o := range []*Order{oPaid, oPend} {
		if err := CreateCryptoQuote(db, &CryptoQuote{
			OrderID: o.OrderID, Asset: "BTC", AmountCrypto: "0.00024900", RateEUR: "100000",
			QuotedAt: now.Add(-10 * time.Minute), ExpiresAt: now.Add(-1 * time.Minute),
			PayAddress: "bc1qtest",
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE crypto_quotes SET status='expired'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE orders SET status='paid' WHERE order_id=?`, oPaid.OrderID); err != nil {
		t.Fatal(err)
	}

	quotes, err := ListOpenCryptoQuotes(db, "BTC", now.Add(-24*time.Hour), 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(quotes) != 1 || quotes[0].OrderID != oPend.OrderID {
		t.Fatalf("E9: expected only pending order quote, got %+v", quotes)
	}
}

func TestM5_M13_CreditNoteAndWithdrawalIdempotency(t *testing.T) {
	db, err := InitDatabase(filepath.Join(t.TempDir(), "pass2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// M5: FailJob scrubs license_key when transitioning to dead.
	ok, err := EnqueueJob(db, "order_delivery_email", `{"order_id":"ORD-1","license_key":"SECRET-KEY-1234"}`, "dead-scrub-1", 1, time.Now().UTC().Add(-time.Second))
	if err != nil || !ok {
		t.Fatalf("enqueue: %v %v", ok, err)
	}
	job, err := ClaimNextJob(db, time.Now().UTC())
	if err != nil || job == nil {
		t.Fatalf("claim: %+v %v", job, err)
	}
	if err := FailJob(db, job, errTestSMTP, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	var payload, status string
	if err := db.QueryRow(`SELECT payload, status FROM jobs WHERE id=?`, job.ID).Scan(&payload, &status); err != nil {
		t.Fatal(err)
	}
	if status != "dead" || strings.Contains(payload, "SECRET-KEY-1234") || !strings.Contains(payload, "ORD-1") {
		t.Fatalf("M5: dead job payload not scrubbed: status=%q payload=%q", status, payload)
	}

	// M13: RFC3339 expired timestamp earlier today must NOT be treated as active.
	lic, err := CreateLicense(db, "rfc3339@example.test", 1, 2, "ADMIN")
	if err != nil {
		t.Fatal(err)
	}
	expiredToday := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)
	if _, err := db.Exec(`UPDATE licences SET expires_at=? WHERE license_id=?`, expiredToday, lic.LicenseID); err != nil {
		t.Fatal(err)
	}
	if err := IncrementConnections(db, lic.LicenseID); err == nil {
		t.Fatal("M13: IncrementConnections accepted RFC3339-expired licence")
	}
	if _, err := FindActiveAdminLicense(db, "rfc3339@example.test"); err == nil {
		t.Fatal("M13: FindActiveAdminLicense accepted RFC3339-expired admin licence")
	}
	stats, err := GetStats(db)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Active != 0 || stats.Expired != 1 {
		t.Fatalf("M13: GetStats misclassified RFC3339 expired licence: %+v", stats)
	}

	// Low: Duplicate credit note rejected + idempotent withdrawal request.
	ord, err := CreateOrder(db, "inv@example.test", "starter", 1, "bank_transfer", "Client", "")
	if err != nil {
		t.Fatal(err)
	}
	inv, err := CreateInvoice(db, &Invoice{
		OrderID: ord.OrderID, CustomerEmail: ord.Email, CustomerName: "Client",
		Plan: "starter", BillingCycle: "annual", Technicians: 1, AmountHT: 249, AmountTTC: 249, Status: "paid",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateCreditNote(db, inv.InvoiceNumber, "Remboursement"); err != nil {
		t.Fatalf("first credit note failed: %v", err)
	}
	if _, err := CreateCreditNote(db, inv.InvoiceNumber, "Doublon"); err == nil {
		t.Fatal("duplicate full credit note was allowed")
	}
	gotByOrd, err := GetInvoiceByOrderID(db, ord.OrderID)
	if err != nil || gotByOrd.InvoiceNumber != inv.InvoiceNumber || gotByOrd.BillingCycle != "annual" {
		t.Fatalf("GetInvoiceByOrderID returned %+v err=%v", gotByOrd, err)
	}

	w1, err := CreateWithdrawalRequest(db, ord.OrderID, ord.Email, "Client")
	if err != nil {
		t.Fatal(err)
	}
	w2, err := CreateWithdrawalRequest(db, ord.OrderID, ord.Email, "Client")
	if err != nil || w2.RequestID != w1.RequestID {
		t.Fatalf("CreateWithdrawalRequest not idempotent: %+v vs %+v (err=%v)", w1, w2, err)
	}
}

var errTestSMTP = errString("smtp down")

type errString string

func (e errString) Error() string { return string(e) }
