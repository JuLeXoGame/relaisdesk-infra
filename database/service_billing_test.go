package database

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// serviceFixture keeps the historical behaviour: fixed prices paid first,
// hourly rates paid at the end.
func serviceFixture(t *testing.T, mode string) (*sql.DB, *ServiceWork) {
	t.Helper()
	timing := "start"
	if mode == "hourly" {
		timing = "end"
	}
	return serviceFixtureTiming(t, mode, timing, 0)
}
func serviceFixtureTiming(t *testing.T, mode, timing string, capMinutes int64) (*sql.DB, *ServiceWork) {
	t.Helper()
	db, e := InitDatabase(filepath.Join(t.TempDir(), "billing.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	lic, e := CreateLicense(db, "provider@example.test", 30, 5, "Pro")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow(`SELECT customer_id FROM licences WHERE license_id=?`, lic.LicenseID).Scan(&lic.CustomerID); e != nil {
		t.Fatal(e)
	}
	if _, e = EnsureServiceMerchant(db, lic.CustomerID); e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`UPDATE service_merchants SET enabled=1,account_id='acct_test' WHERE customer_id=?`, lic.CustomerID); e != nil {
		t.Fatal(e)
	}
	rate, e := CreateServiceRate(db, lic.CustomerID, ServiceRate{Label: "Assistance", Mode: mode, Cents: 6000, PayTiming: timing})
	if e != nil {
		t.Fatal(e)
	}
	work, e := CreateServiceWork(db, lic.CustomerID, lic.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, capMinutes)
	if e != nil {
		t.Fatal(e)
	}
	return db, work
}
func TestServiceMeterConfirmedIntervals(t *testing.T) {
	db, w := serviceFixture(t, "hourly")
	start := time.Now()
	conn := strings.Repeat("a", 32)
	pulse := func(seq, ms int64, closed bool, offset time.Duration) *ServiceWork {
		t.Helper()
		v, e := RecordServicePulse(db, w.ID, conn, seq, ms, closed, start.Add(offset))
		if e != nil {
			t.Fatal(e)
		}
		return v
	}
	pulse(1, 0, false, 0)
	v := pulse(2, 2000, false, 2*time.Second)
	if v.ConnectedMS != 2000 {
		t.Fatal(v.ConnectedMS)
	}
	v = pulse(2, 2000, false, 3*time.Second)
	if v.ConnectedMS != 2000 {
		t.Fatal("duplicate billed")
	}
	if _, e := RecordServicePulse(db, w.ID, strings.Repeat("b", 32), 1, 0, false, start.Add(4*time.Second)); e == nil {
		t.Fatal("parallel session accepted")
	}
	if _, e := FinishServiceWork(db, w.ID, false, start.Add(4*time.Second)); e == nil {
		t.Fatal("active connection finalized")
	}
	v = pulse(3, 4000, false, 30*time.Second)
	if v.ConnectedMS != 2000 {
		t.Fatal("gap billed")
	}
	v = pulse(4, 6000, true, 32*time.Second)
	if v.ConnectedMS != 4000 {
		t.Fatal(v.ConnectedMS)
	}
	// A closed session cannot be revived by a delayed pulse.
	if _, e := RecordServicePulse(db, w.ID, conn, 5, 6001, false, start.Add(33*time.Second)); e == nil {
		t.Fatal("closed session resumed")
	}
	conn = strings.Repeat("c", 32)
	pulse(1, 0, false, 34*time.Second)
	pulse(2, 1000, true, 35*time.Second)
	v, e := FinishServiceWork(db, w.ID, false, start.Add(36*time.Second))
	if e != nil {
		t.Fatal(e)
	}
	if v.ConnectedMS != 5000 || v.AmountCents != 8 {
		t.Fatalf("unexpected duration/price: %+v", v)
	}
	again, e := FinishServiceWork(db, w.ID, false, start.Add(time.Hour))
	if e != nil || again.AmountCents != 8 {
		t.Fatal("finish not idempotent", e)
	}
	if _, e := RecordServicePulse(db, w.ID, strings.Repeat("d", 32), 1, 0, false, start.Add(time.Hour)); e == nil {
		t.Fatal("finalized meter reopened")
	}
}
func TestServicePrepaidGateAndImmutableRate(t *testing.T) {
	db, w := serviceFixture(t, "prepaid")
	conn := strings.Repeat("a", 32)
	now := time.Now()
	if _, e := RecordServicePulse(db, w.ID, conn, 1, 0, false, now); e == nil {
		t.Fatal("unpaid prepaid session accepted")
	}
	db.Exec(`UPDATE service_rates SET cents=500,active=0`)
	w, e := GetServiceWork(db, w.ID)
	if e != nil || w.AmountCents != 6000 {
		t.Fatal("price snapshot changed", e)
	}
	db.Exec(`UPDATE service_work SET paid=1 WHERE id=?`, w.ID)
	if _, e = RecordServicePulse(db, w.ID, conn, 1, 0, false, now); e != nil {
		t.Fatal(e)
	}
	if _, e = FinishServiceWork(db, w.ID, true, now.Add(time.Minute)); e == nil {
		t.Fatal("paid charge silently cancelled")
	}
}
func TestServiceClockAndSequenceAbuse(t *testing.T) {
	db, w := serviceFixture(t, "hourly")
	now := time.Now()
	conn := strings.Repeat("a", 32)
	RecordServicePulse(db, w.ID, conn, 1, 0, false, now)
	if _, e := RecordServicePulse(db, w.ID, conn, 2, 100000, false, now.Add(time.Second)); e == nil {
		t.Fatal("fabricated duration accepted")
	}
	if _, e := RecordServicePulse(db, w.ID, conn, 2, 1, false, now.Add(-time.Second)); e == nil {
		t.Fatal("clock reversal accepted")
	}
	v, e := RecordServicePulse(db, w.ID, conn, 3, 2000, true, now.Add(2*time.Second))
	if e != nil || v.ConnectedMS != 0 {
		t.Fatal("missing sequence billed", e)
	}
}
func TestServiceTariffsAndRounding(t *testing.T) {
	db, w := serviceFixture(t, "hourly")
	for _, r := range []ServiceRate{{Label: "x", Mode: "hourly", Cents: -1}, {Label: "x", Mode: "monthly", Cents: 6000}, {Label: "", Mode: "hourly", Cents: 6000}, {Label: "x\n", Mode: "hourly", Cents: 1000001}} {
		if _, e := CreateServiceRate(db, w.CustomerID, r); e == nil {
			t.Fatal("invalid rate accepted", r)
		}
	}
	for _, v := range []struct{ ms, want int64 }{{0, 0}, {300000, 500}, {900000, 1500}, {1250, 2}, {3600000, 6000}} {
		got, e := ServiceAmount(6000, v.ms)
		if e != nil || got != v.want {
			t.Fatal(v, got, e)
		}
	}
	if _, e := ServiceAmount(1000001, 3600000); e == nil {
		t.Fatal("amount overflow bound not applied")
	}
}

func TestServiceHeldHourlyGateCeilingAndRelease(t *testing.T) {
	db, w := serviceFixtureTiming(t, "hourly", "start", 30)
	if w.PayTiming != "start" || w.CapMS != 30*60000 || w.HoldCents != 3000 || w.Authorized || w.ConnectAllowed {
		t.Fatalf("unexpected hold snapshot: %+v", w)
	}
	conn := strings.Repeat("a", 32)
	now := time.Now()
	if _, e := RecordServicePulse(db, w.ID, conn, 1, 0, false, now); e == nil {
		t.Fatal("connection accepted before the card hold")
	}
	if _, e := FinishServiceWork(db, w.ID, false, now); e == nil {
		t.Fatal("unauthorised hold finished")
	}
	db.Exec(`UPDATE service_work SET checkout_id='cs_1',checkout_started=1 WHERE id=?`, w.ID)
	if e := MarkServiceAuthorized(db, w.ID, "cs_other", "pi_1"); e != nil {
		t.Fatal(e)
	}
	if v, _ := GetServiceWork(db, w.ID); v.Authorized {
		t.Fatal("hold recorded for another checkout")
	}
	if e := MarkServiceAuthorized(db, w.ID, "cs_1", "pi_1"); e != nil {
		t.Fatal(e)
	}
	v, _ := GetServiceWork(db, w.ID)
	if !v.Authorized || !v.ConnectAllowed {
		t.Fatalf("hold not usable: %+v", v)
	}
	if _, e := FinishServiceWork(db, w.ID, true, now); e == nil {
		t.Fatal("held work cancelled without releasing the hold")
	}
	// Push the meter to one second under the ceiling, then past it.
	db.Exec(`UPDATE service_work SET connected_ms=? WHERE id=?`, 30*60000-1000, w.ID)
	if _, e := RecordServicePulse(db, w.ID, conn, 1, 0, false, now); e != nil {
		t.Fatal(e)
	}
	v, e := RecordServicePulse(db, w.ID, conn, 2, 3000, false, now.Add(3*time.Second))
	if e != nil || v.ConnectedMS != 30*60000 || v.ConnectAllowed {
		t.Fatalf("ceiling not enforced: %+v %v", v, e)
	}
	if _, e = RecordServicePulse(db, w.ID, conn, 3, 5000, false, now.Add(5*time.Second)); e == nil {
		t.Fatal("metering continued past the ceiling")
	}
	if v, e = RecordServicePulse(db, w.ID, conn, 3, 5000, true, now.Add(5*time.Second)); e != nil || v.ConnectionOpen || v.ConnectedMS != 30*60000 {
		t.Fatalf("closing pulse refused at the ceiling: %+v %v", v, e)
	}
	v, e = FinishServiceWork(db, w.ID, false, now.Add(6*time.Second))
	if e != nil || v.AmountCents != 3000 {
		t.Fatalf("billed beyond the hold: %+v %v", v, e)
	}
	if e = MarkServiceCaptured(db, w.ID, "pi_other"); e != nil {
		t.Fatal(e)
	}
	if v, _ = GetServiceWork(db, w.ID); v.Paid {
		t.Fatal("capture recorded for another payment")
	}
	if e = MarkServiceCaptured(db, w.ID, "pi_1"); e != nil {
		t.Fatal(e)
	}
	if v, _ = GetServiceWork(db, w.ID); !v.Paid || v.Authorized {
		t.Fatalf("capture not recorded: %+v", v)
	}

	// A released hold cancels the work without any payment.
	db2, w2 := serviceFixtureTiming(t, "hourly", "start", 60)
	db2.Exec(`UPDATE service_work SET checkout_id='cs_2',checkout_started=1 WHERE id=?`, w2.ID)
	MarkServiceAuthorized(db2, w2.ID, "cs_2", "pi_2")
	v, e = CancelReleasedServiceWork(db2, w2.ID, time.Now())
	if e != nil || v.State != "cancelled" || v.Authorized || v.ConnectAllowed {
		t.Fatalf("release not recorded: %+v %v", v, e)
	}
}
func TestServiceHeldCeilingChoices(t *testing.T) {
	db, w := serviceFixtureTiming(t, "hourly", "end", 0)
	rate, e := CreateServiceRate(db, w.CustomerID, ServiceRate{Label: "Petit tarif", Mode: "hourly", Cents: 60, PayTiming: "start"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = CreateServiceWork(db, w.CustomerID, w.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, 0); e != ErrServiceCapMissing {
		t.Fatalf("older application not told to update: %v", e)
	}
	for _, capMinutes := range []int64{45, 481, 30} {
		// 30 min at 0.60 EUR/h is 0.30 EUR: under the Stripe minimum.
		if _, e = CreateServiceWork(db, w.CustomerID, w.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, capMinutes); e != ErrServiceCap {
			t.Fatalf("cap %d accepted: %v", capMinutes, e)
		}
	}
	if v, e := CreateServiceWork(db, w.CustomerID, w.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, 60); e != nil || v.HoldCents != 60 {
		t.Fatalf("valid cap refused: %+v %v", v, e)
	}
	if _, e = CreateServiceRate(db, w.CustomerID, ServiceRate{Label: "x", Mode: "hourly", Cents: 6000, PayTiming: "later"}); e == nil {
		t.Fatal("unknown payment timing accepted")
	}
	if r, e := CreateServiceRate(db, w.CustomerID, ServiceRate{Label: "x", Mode: "prepaid", Cents: 6000}); e != nil || r.PayTiming != "start" {
		t.Fatal("payment timing should default to the start", e)
	}
}
func TestServicePrepaidPaidAtTheEnd(t *testing.T) {
	db, w := serviceFixtureTiming(t, "prepaid", "end", 0)
	if !w.ConnectAllowed || w.AmountCents != 6000 {
		t.Fatalf("fixed price at the end must allow the connection: %+v", w)
	}
	conn := strings.Repeat("a", 32)
	now := time.Now()
	if _, e := RecordServicePulse(db, w.ID, conn, 1, 0, false, now); e != nil {
		t.Fatal(e)
	}
	if _, e := RecordServicePulse(db, w.ID, conn, 2, 2000, true, now.Add(2*time.Second)); e != nil {
		t.Fatal(e)
	}
	v, e := FinishServiceWork(db, w.ID, false, now.Add(3*time.Second))
	if e != nil || v.State != "finished" || v.AmountCents != 6000 || v.Paid {
		t.Fatalf("fixed price not due at the end: %+v %v", v, e)
	}
	// The technician may still give up the payment before finishing.
	db2, w2 := serviceFixtureTiming(t, "prepaid", "end", 0)
	if v, e = FinishServiceWork(db2, w2.ID, true, time.Now()); e != nil || v.State != "cancelled" {
		t.Fatalf("waiver refused: %+v %v", v, e)
	}
}
func TestServicePayTimingMigrationKeepsOpenWork(t *testing.T) {
	db, w := serviceFixture(t, "hourly")
	p, _ := serviceFixtureTiming(t, "prepaid", "start", 0)
	_ = p
	// Simulate a database from before the migration, then migrate again.
	for _, stmt := range []string{
		`ALTER TABLE service_work DROP COLUMN pay_timing`,
		`ALTER TABLE service_rates DROP COLUMN pay_timing`,
	} {
		if _, e := db.Exec(stmt); e != nil {
			t.Skip("SQLite build without DROP COLUMN:", e)
		}
	}
	if e := migrateServicePayTiming(db); e != nil {
		t.Fatal(e)
	}
	v, e := GetServiceWork(db, w.ID)
	if e != nil || v.PayTiming != "end" || !v.ConnectAllowed {
		t.Fatalf("existing hourly work changed behaviour: %+v %v", v, e)
	}
	rates, e := ListServiceRates(db, w.CustomerID)
	if e != nil || len(rates) != 1 || rates[0].PayTiming != "start" {
		t.Fatalf("existing rates must default to the start: %+v %v", rates, e)
	}
	if e = migrateServicePayTiming(db); e != nil {
		t.Fatal("migration not idempotent:", e)
	}
	if v, _ = GetServiceWork(db, w.ID); v.PayTiming != "end" {
		t.Fatal("second migration rewrote the work")
	}
}
