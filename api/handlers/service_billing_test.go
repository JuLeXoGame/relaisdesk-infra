package handlers

import (
	"api/config"
	"api/middleware"
	"api/servicelegal"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	dbpkg "database"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type serviceTransport func(*http.Request) (*http.Response, error)

func (f serviceTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func serviceTestFixture(t *testing.T) (*sql.DB, *dbpkg.License, string, *config.Config) {
	t.Helper()
	db, e := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "billing.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	lic, e := dbpkg.CreateLicense(db, "merchant@example.test", 365, 5, "Pro")
	if e != nil {
		t.Fatal(e)
	}
	token, e := dbpkg.CreateTechnicianSession(db, lic.LicenseID)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.QueryRow(`SELECT customer_id FROM licences WHERE license_id=?`, lic.LicenseID).Scan(&lic.CustomerID); e != nil {
		t.Fatal(e)
	}
	if _, e = dbpkg.EnsureServiceMerchant(db, lic.CustomerID); e != nil {
		t.Fatal(e)
	}
	db.Exec(`UPDATE service_merchants SET enabled=1,account_id='acct_merchant'`)
	if e = dbpkg.AcceptServiceTerms(db, lic.CustomerID, servicelegal.Version, servicelegal.Hash()); e != nil {
		t.Fatal(e)
	}
	return db, lic, token, &config.Config{ServicePaymentsEnabled: true, StripeSecretKey: "sk_test_fixture", StripeConnectWebhookSecret: "whsec_fixture", PublicWebsiteURL: "https://relaisdesk.fr"}
}
func serviceTestCall(h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func TestServiceAPIIsolationAndDisabled(t *testing.T) {
	db, lic, token, c := serviceTestFixture(t)
	rate, e := dbpkg.CreateServiceRate(db, lic.CustomerID, dbpkg.ServiceRate{Label: "Help", Mode: "hourly", Cents: 6000, PayTiming: "end"})
	if e != nil {
		t.Fatal(e)
	}
	code, e := dbpkg.CreateViewerCode(db, lic.LicenseID, "")
	if e != nil {
		t.Fatal(e)
	}
	db.Exec(`UPDATE viewer_codes SET client_rustdesk_id='123456789' WHERE code=?`, code.Code)
	h := middleware.TechnicianAuth(db)(TechnicianServiceBillingHandler(db, c))
	body := fmt.Sprintf(`{"rate_id":%q,"target_kind":"code","target_id":%q,"client_agreed":true}`, rate.ID, code.Code)
	res := serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body)
	if res.Code != 201 {
		t.Fatal(res.Code, res.Body.String())
	}
	var work dbpkg.ServiceWork
	json.Unmarshal(res.Body.Bytes(), &work)
	other, _ := dbpkg.CreateLicense(db, "other@example.test", 365, 5, "Pro")
	otherToken, _ := dbpkg.CreateTechnicianSession(db, other.LicenseID)
	res = serviceTestCall(h, "GET", "/api/v1/technician/service-billing/"+work.ID, otherToken, "")
	if res.Code != 404 {
		t.Fatal("tenant leak", res.Code)
	}
	c.ServicePaymentsEnabled = false
	res = serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body)
	if res.Code != 503 {
		t.Fatal("disabled sales accepted")
	}
	c.ServicePaymentsEnabled = true
	res = serviceTestCall(h, "POST", "/api/v1/technician/service-billing/"+work.ID+"/checkout", token, `{}`)
	if res.Code != 409 {
		t.Fatal("hourly payment before completion")
	}
	res = serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, strings.Replace(body, "true", "false", 1))
	if res.Code != 400 {
		t.Fatal("missing client agreement accepted")
	}
}

func TestServiceOwnerTermsGateAndExpiredAccess(t *testing.T) {
	db, lic, _, c := serviceTestFixture(t)
	if _, err := db.Exec(`DELETE FROM service_terms_acceptances`); err != nil {
		t.Fatal(err)
	}
	h := CustomerServiceBillingHandler(db, c)
	call := func(role, method, suffix, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/customer/service-billing"+suffix, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), middleware.CustomerIdentityContextKey, &dbpkg.CustomerIdentity{ID: lic.CustomerID, Role: role}))
		w := httptest.NewRecorder()
		h(w, r)
		return w
	}
	old := serviceHTTPClient
	defer func() { serviceHTTPClient = old }()
	serviceHTTPClient = &http.Client{Transport: serviceTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatal("Stripe called before legal checks")
		return nil, fmt.Errorf("unexpected call")
	})}
	for _, suffix := range []string{"/onboarding", "/rates"} {
		if res := call("owner", "POST", suffix, `{}`); res.Code != 409 {
			t.Fatal(suffix, res.Code, res.Body.String())
		}
	}
	if res := call("owner", "PUT", "", `{"enabled":true}`); res.Code != 409 {
		t.Fatal("enabled without terms", res.Code)
	}
	for _, body := range []string{`{"accepted":false}`, `{"accepted":true,"version":"old"}`, fmt.Sprintf(`{"accepted":true,"version":%q,"sha256":"wrong"}`, servicelegal.Version)} {
		if res := call("owner", "POST", "/terms/accept", body); res.Code != 409 {
			t.Fatal("invalid proof accepted", res.Code)
		}
	}
	body := fmt.Sprintf(`{"accepted":true,"version":%q,"sha256":%q}`, servicelegal.Version, servicelegal.Hash())
	if res := call("member", "POST", "/terms/accept", body); res.Code != 403 {
		t.Fatal("member accepted owner contract")
	}
	for i := 0; i < 2; i++ {
		if res := call("owner", "POST", "/terms/accept", body); res.Code != 200 {
			t.Fatal(res.Body.String())
		}
	}
	if _, err := db.Exec(`UPDATE licences SET expires_at=datetime('now','-1 day') WHERE license_id=?`, lic.LicenseID); err != nil {
		t.Fatal(err)
	}
	if res := call("owner", "GET", "", ""); res.Code != 200 || !strings.Contains(res.Body.String(), `"active_license":false`) {
		t.Fatal("expired owner lost access", res.Body.String())
	}
	if res := call("owner", "POST", "/onboarding", `{}`); res.Code != 409 {
		t.Fatal("expired owner can configure")
	}
	c.ServicePaymentsEnabled = false
	if res := call("owner", "PUT", "", `{"enabled":false}`); res.Code != 200 {
		t.Fatal("cannot disable after global stop", res.Body.String())
	}
}
func TestServiceCheckoutAndWebhook(t *testing.T) {
	db, lic, _, c := serviceTestFixture(t)
	rate, _ := dbpkg.CreateServiceRate(db, lic.CustomerID, dbpkg.ServiceRate{Label: "Assistance", Mode: "prepaid", Cents: 6000})
	work, e := dbpkg.CreateServiceWork(db, lic.CustomerID, lic.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, 0)
	if e != nil {
		t.Fatal(e)
	}
	old := serviceHTTPClient
	defer func() { serviceHTTPClient = old }()
	created := 0
	amount := int64(6000)
	paid := false
	serviceHTTPClient = &http.Client{Transport: serviceTransport(func(r *http.Request) (*http.Response, error) {
		body := ""
		if strings.HasPrefix(r.URL.Path, "/v1/accounts/") {
			body = `{"id":"acct_merchant","charges_enabled":true,"payouts_enabled":true,"details_submitted":true}`
		} else {
			if r.Header.Get("Stripe-Account") != "acct_merchant" {
				t.Fatal("charge not on merchant")
			}
			if r.Method == "POST" {
				created++
				r.ParseForm()
				if r.Form.Get("line_items[0][price_data][unit_amount]") != "6000" || r.Form.Get("payment_intent_data[application_fee_amount]") != "" || r.Header.Get("Idempotency-Key") == "" {
					t.Fatal("incorrect charge")
				}
			}
			status, payment := "open", "unpaid"
			if paid {
				status, payment = "complete", "paid"
			}
			body = fmt.Sprintf(`{"id":"cs_fixture","url":"https://checkout.stripe.com/c/pay/cs_fixture#fidanagsdXNwJ2JnYGNhcXAnKSdic3l%%2Fd3BjYHgl","status":%q,"payment_status":%q,"mode":"payment","currency":"eur","amount_total":%d,"client_reference_id":%q,"livemode":false}`, status, payment, amount, work.ID)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	if e = serviceCheckout(db, c, work); e != nil {
		t.Fatal(e)
	}
	if e = serviceCheckout(db, c, work); e != nil {
		t.Fatal(e)
	}
	if created != 1 {
		t.Fatal("double session")
	}
	if fresh, _ := dbpkg.GetServiceWork(db, work.ID); fresh.Paid {
		t.Fatal("unpaid session settled")
	}
	paid = true
	webhook := ServiceStripeWebhookHandler(db, c)
	call := func(account, signature string) *httptest.ResponseRecorder {
		raw := fmt.Sprintf(`{"type":"checkout.session.completed","account":%q,"livemode":false,"data":{"object":{"id":"cs_fixture"}}}`, account)
		at := fmt.Sprint(time.Now().Unix())
		mac := hmac.New(sha256.New, []byte(c.StripeConnectWebhookSecret))
		mac.Write([]byte(at + "." + raw))
		sig := "t=" + at + ",v1=" + hex.EncodeToString(mac.Sum(nil))
		if signature != "" {
			sig = signature
		}
		r := httptest.NewRequest("POST", "/api/v1/stripe/connect-webhook", strings.NewReader(raw))
		r.Header.Set("Stripe-Signature", sig)
		res := httptest.NewRecorder()
		webhook(res, r)
		return res
	}
	if res := call("acct_merchant", "bad"); res.Code != 400 {
		t.Fatal("unsigned webhook accepted")
	}
	call("acct_other", "")
	fresh, _ := dbpkg.GetServiceWork(db, work.ID)
	if fresh.Paid {
		t.Fatal("wrong account settled")
	}
	amount = 1
	if res := call("acct_merchant", ""); res.Code != 400 {
		t.Fatal("wrong amount accepted")
	}
	amount = 6000
	for i := 0; i < 2; i++ {
		if res := call("acct_merchant", ""); res.Code != 200 {
			t.Fatal(res.Code, res.Body.String())
		}
	}
	fresh, _ = dbpkg.GetServiceWork(db, work.ID)
	if !fresh.Paid {
		t.Fatal("payment missing")
	}
}

func TestServiceTeamFolderAndOwnerAuthorization(t *testing.T) {
	db, lic, _, c := serviceTestFixture(t)
	folder, err := dbpkg.CreateDeviceFolder(db, lic.CustomerID, lic.LicenseID, "Allowed", "")
	if err != nil {
		t.Fatal(err)
	}
	memberToken := func(email string) string {
		m, e := dbpkg.CreateTeamInvitation(db, lic.CustomerID, lic.LicenseID, email, []string{folder.FolderID})
		if e != nil {
			t.Fatal(e)
		}
		invitation, _, e := dbpkg.IssueTeamInvitationToken(db, lic.CustomerID, m.MemberID)
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = dbpkg.AcceptTeamInvitation(db, invitation); e != nil {
			t.Fatal(e)
		}
		token, e := dbpkg.CreatePersonalTechnicianSession(db, email, lic.LicenseID)
		if e != nil {
			t.Fatal(e)
		}
		return token
	}
	token, other := memberToken("member1@example.test"), memberToken("member2@example.test")
	d, err := dbpkg.CreatePermanentEnrollment(db, lic.CustomerID, lic.LicenseID, "Poste", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE devices SET enrollment_version=2,peer_auth_version=1,rustdesk_id='123456789',folder_id=? WHERE device_id=?`, folder.FolderID, d.DeviceID); err != nil {
		t.Fatal(err)
	}
	rate, err := dbpkg.CreateServiceRate(db, lic.CustomerID, dbpkg.ServiceRate{Label: "Hourly", Mode: "hourly", Cents: 6000, PayTiming: "end"})
	if err != nil {
		t.Fatal(err)
	}
	h := middleware.TechnicianAuth(db)(TechnicianServiceBillingHandler(db, c))
	body := fmt.Sprintf(`{"rate_id":%q,"target_kind":"device","target_id":%q,"client_agreed":true}`, rate.ID, d.DeviceID)
	res := serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body)
	if res.Code != 201 {
		t.Fatal(res.Code, res.Body.String())
	}
	var work dbpkg.ServiceWork
	if err = json.Unmarshal(res.Body.Bytes(), &work); err != nil {
		t.Fatal(err)
	}
	if res = serviceTestCall(h, "GET", "/api/v1/technician/service-billing/"+work.ID, other, ""); res.Code != 404 {
		t.Fatal("colleague work leaked", res.Code)
	}
	if _, err = db.Exec(`UPDATE devices SET folder_id='' WHERE device_id=?`, d.DeviceID); err != nil {
		t.Fatal(err)
	}
	if res = serviceTestCall(h, "GET", "/api/v1/technician/service-billing/"+work.ID, token, ""); res.Code != 403 {
		t.Fatal("moved target still accessible")
	}
	if res = serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body); res.Code != 403 {
		t.Fatal("unauthorized target billed")
	}
	if _, err = db.Exec(`UPDATE devices SET folder_id=?,is_active=0 WHERE device_id=?`, folder.FolderID, d.DeviceID); err != nil {
		t.Fatal(err)
	}
	if res = serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body); res.Code != 403 {
		t.Fatal("revoked target billed")
	}
	ownerHandler := CustomerServiceBillingHandler(db, c)
	ownerCall := func(role string, customer int64, path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, strings.NewReader(`{}`))
		r = r.WithContext(context.WithValue(r.Context(), middleware.CustomerIdentityContextKey, &dbpkg.CustomerIdentity{ID: customer, Role: role}))
		w := httptest.NewRecorder()
		ownerHandler(w, r)
		return w
	}
	path := "/api/v1/customer/service-billing/work/" + work.ID + "/finish"
	if res = ownerCall("member", lic.CustomerID, path); res.Code != 403 {
		t.Fatal("member acquired owner actions")
	}
	c.ServicePaymentsEnabled = false
	if res = ownerCall("owner", lic.CustomerID, path); res.Code != 200 {
		t.Fatal("owner cannot close orphaned work when disabled", res.Body.String())
	}
	otherLic, err := dbpkg.CreateLicense(db, "other-owner@example.test", 365, 5, "Pro")
	if err != nil {
		t.Fatal(err)
	}
	var otherCustomer int64
	if err = db.QueryRow(`SELECT customer_id FROM licences WHERE license_id=?`, otherLic.LicenseID).Scan(&otherCustomer); err != nil {
		t.Fatal(err)
	}
	if res = ownerCall("owner", otherCustomer, path); res.Code != 404 {
		t.Fatal("foreign owner action accepted")
	}
}

func TestServiceOnboardingAutoResetAfterAbandon(t *testing.T) {
	db, lic, _, c := serviceTestFixture(t)
	old := time.Now().Add(-25 * time.Hour).Unix()
	if _, err := db.Exec(`UPDATE service_merchants SET account_id='', setup_started=? WHERE customer_id=?`, old, lic.CustomerID); err != nil {
		t.Fatal(err)
	}
	h := CustomerServiceBillingHandler(db, c)
	calls := map[string]int{}
	prev := serviceHTTPClient
	defer func() { serviceHTTPClient = prev }()
	serviceHTTPClient = &http.Client{Transport: serviceTransport(func(r *http.Request) (*http.Response, error) {
		calls[r.URL.Path]++
		var body string
		switch r.URL.Path {
		case "/v1/accounts":
			body = `{"id":"acct_testreset1234567890"}`
		case "/v1/account_links":
			body = `{"url":"https://connect.stripe.com/setup/s/test123"}`
		default:
			return nil, fmt.Errorf("unexpected Stripe call %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header), Request: r}, nil
	})}
	r := httptest.NewRequest("POST", "/api/v1/customer/service-billing/onboarding", strings.NewReader(`{}`))
	r = r.WithContext(context.WithValue(r.Context(), middleware.CustomerIdentityContextKey, &dbpkg.CustomerIdentity{ID: lic.CustomerID, Role: "owner"}))
	w := httptest.NewRecorder()
	h(w, r)
	if w.Code != 200 {
		t.Fatalf("onboarding after abandon: got %d %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "connect.stripe.com") {
		t.Fatalf("no onboarding link: %s", w.Body.String())
	}
	if calls["/v1/accounts"] != 1 {
		t.Fatalf("accounts created %d times, want 1", calls["/v1/accounts"])
	}
	var accountID string
	var setupStarted int64
	if err := db.QueryRow(`SELECT account_id, setup_started FROM service_merchants WHERE customer_id=?`, lic.CustomerID).Scan(&accountID, &setupStarted); err != nil {
		t.Fatal(err)
	}
	if accountID != "acct_testreset1234567890" {
		t.Fatalf("account not stored: %q", accountID)
	}
	if setupStarted <= old {
		t.Fatalf("setup_started not refreshed: %d", setupStarted)
	}
}

// fakeStripeHold simulates the Stripe objects of a card hold on the
// merchant account: one Checkout session and its manual-capture intent.
type fakeStripeHold struct {
	t                     *testing.T
	work                  *dbpkg.ServiceWork
	sessionStatus         string
	intentStatus          string
	capturable, received  int64
	captures, cancels     int
	expires, sessionsMade int
	lastCapture, lastForm string
}

func (f *fakeStripeHold) serve(r *http.Request) (*http.Response, error) {
	body := ""
	if strings.HasPrefix(r.URL.Path, "/v1/accounts/") {
		body = `{"id":"acct_merchant","charges_enabled":true,"payouts_enabled":true,"details_submitted":true}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	}
	if r.Header.Get("Stripe-Account") != "acct_merchant" {
		f.t.Fatal("hold not on the merchant account")
	}
	intent := func() string {
		return fmt.Sprintf(`{"id":"pi_hold","status":%q,"currency":"eur","capture_method":"manual","amount_capturable":%d,"amount_received":%d,"livemode":false}`, f.intentStatus, f.capturable, f.received)
	}
	session := func(expanded bool) string {
		pi := `null`
		if f.intentStatus != "" {
			pi = `"pi_hold"`
			if expanded {
				pi = intent()
			}
		}
		return fmt.Sprintf(`{"id":"cs_hold","url":"https://checkout.stripe.com/c/pay/cs_hold","status":%q,"payment_status":"unpaid","mode":"payment","currency":"eur","amount_total":%d,"client_reference_id":%q,"payment_intent":%s,"livemode":false}`, f.sessionStatus, f.work.HoldCents, f.work.ID, pi)
	}
	r.ParseForm()
	switch {
	case r.Method == "POST" && r.URL.Path == "/v1/checkout/sessions":
		f.sessionsMade++
		f.lastForm = r.Form.Encode()
		if r.Form.Get("payment_intent_data[capture_method]") != "manual" || r.Form.Get("line_items[0][price_data][unit_amount]") != fmt.Sprint(f.work.HoldCents) {
			f.t.Fatalf("hold not requested as a manual capture of the ceiling: %s", f.lastForm)
		}
		f.sessionStatus = "open"
		body = session(false)
	case r.Method == "GET" && r.URL.Path == "/v1/checkout/sessions/cs_hold":
		body = session(r.URL.Query().Get("expand[]") == "payment_intent")
	case r.Method == "POST" && r.URL.Path == "/v1/checkout/sessions/cs_hold/expire":
		f.expires++
		f.sessionStatus = "expired"
		body = session(false)
	case r.Method == "GET" && r.URL.Path == "/v1/payment_intents/pi_hold":
		body = intent()
	case r.Method == "POST" && r.URL.Path == "/v1/payment_intents/pi_hold/capture":
		f.captures++
		f.lastCapture = r.Form.Get("amount_to_capture")
		var amount int64
		fmt.Sscan(f.lastCapture, &amount)
		if f.intentStatus != "requires_capture" || amount > f.capturable || r.Header.Get("Idempotency-Key") == "" {
			return &http.Response{StatusCode: 400, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"bad capture"}}`)), Header: make(http.Header)}, nil
		}
		f.intentStatus, f.received, f.capturable = "succeeded", amount, 0
		body = intent()
	case r.Method == "POST" && r.URL.Path == "/v1/payment_intents/pi_hold/cancel":
		f.cancels++
		f.intentStatus, f.capturable = "canceled", 0
		body = intent()
	default:
		f.t.Fatalf("unexpected Stripe call %s %s", r.Method, r.URL.String())
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

func heldWork(t *testing.T, cents, capMinutes int64) (*sql.DB, *dbpkg.ServiceWork, *fakeStripeHold, *config.Config, func()) {
	t.Helper()
	db, lic, _, c := serviceTestFixture(t)
	rate, e := dbpkg.CreateServiceRate(db, lic.CustomerID, dbpkg.ServiceRate{Label: "Assistance", Mode: "hourly", Cents: cents, PayTiming: "start"})
	if e != nil {
		t.Fatal(e)
	}
	work, e := dbpkg.CreateServiceWork(db, lic.CustomerID, lic.LicenseID, "", "device", "DEV-TEST-1234", "123456789", rate.ID, capMinutes)
	if e != nil {
		t.Fatal(e)
	}
	f := &fakeStripeHold{t: t, work: work}
	old := serviceHTTPClient
	serviceHTTPClient = &http.Client{Transport: serviceTransport(f.serve)}
	return db, work, f, c, func() { serviceHTTPClient = old }
}

// The client completes Checkout: Stripe holds the ceiling on the card.
func (f *fakeStripeHold) authorize() {
	f.sessionStatus, f.intentStatus, f.capturable = "complete", "requires_capture", f.work.HoldCents
}

func TestServiceCardHoldCapturesOnlyTheConfirmedTime(t *testing.T) {
	db, work, f, c, restore := heldWork(t, 6000, 60)
	defer restore()
	if work.HoldCents != 6000 || work.ConnectAllowed {
		t.Fatalf("unexpected hold: %+v", work)
	}
	if _, e := serviceWorkAction(db, c, work, "checkout"); e != nil {
		t.Fatal(e)
	}
	if _, e := serviceWorkAction(db, c, work, "checkout"); e != nil || f.sessionsMade != 1 {
		t.Fatal("second hold created", e, f.sessionsMade)
	}
	if !strings.Contains(f.lastForm, "Empreinte+bancaire") {
		t.Fatal("the client is not told that the amount is only held:", f.lastForm)
	}
	// Webhook for a session completed without a hold yet: nothing recorded.
	webhook := ServiceStripeWebhookHandler(db, c)
	call := func() *httptest.ResponseRecorder {
		raw := `{"type":"checkout.session.completed","account":"acct_merchant","livemode":false,"data":{"object":{"id":"cs_hold"}}}`
		at := fmt.Sprint(time.Now().Unix())
		mac := hmac.New(sha256.New, []byte(c.StripeConnectWebhookSecret))
		mac.Write([]byte(at + "." + raw))
		r := httptest.NewRequest("POST", "/api/v1/stripe/connect-webhook", strings.NewReader(raw))
		r.Header.Set("Stripe-Signature", "t="+at+",v1="+hex.EncodeToString(mac.Sum(nil)))
		res := httptest.NewRecorder()
		webhook(res, r)
		return res
	}
	if res := call(); res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	if v, _ := dbpkg.GetServiceWork(db, work.ID); v.Authorized {
		t.Fatal("hold recorded before Stripe confirmed it")
	}
	f.authorize()
	if res := call(); res.Code != 200 {
		t.Fatal(res.Code, res.Body.String())
	}
	v, _ := dbpkg.GetServiceWork(db, work.ID)
	if !v.Authorized || !v.ConnectAllowed {
		t.Fatalf("confirmed hold not recorded: %+v", v)
	}
	// 15 minutes of confirmed connection at 60 EUR/h: 15 EUR captured.
	db.Exec(`UPDATE service_work SET state='open',connected_ms=900000 WHERE id=?`, work.ID)
	v, e := serviceWorkAction(db, c, v, "finish")
	if e != nil {
		t.Fatal(e)
	}
	if !v.Paid || v.AmountCents != 1500 || f.lastCapture != "1500" || f.captures != 1 {
		t.Fatalf("capture wrong: %+v captured=%s", v, f.lastCapture)
	}
	if v, e = serviceWorkAction(db, c, v, "finish"); e != nil || f.captures != 1 {
		t.Fatal("captured twice", e)
	}
}

func TestServiceCardHoldCaptureFailureCanBeRetried(t *testing.T) {
	db, work, f, c, restore := heldWork(t, 6000, 60)
	defer restore()
	serviceWorkAction(db, c, work, "checkout")
	f.authorize()
	serviceWorkAction(db, c, work, "checkout")
	db.Exec(`UPDATE service_work SET state='open',connected_ms=600000 WHERE id=?`, work.ID)
	f.intentStatus = "processing"
	if _, e := serviceWorkAction(db, c, work, "finish"); e == nil || !strings.Contains(e.Error(), "Débiter le montant") {
		t.Fatal("capture failure not reported", e)
	}
	v, _ := dbpkg.GetServiceWork(db, work.ID)
	if v.State != "finished" || v.Paid || !v.Authorized {
		t.Fatalf("work lost after capture failure: %+v", v)
	}
	f.intentStatus = "requires_capture"
	if v, e := serviceWorkAction(db, c, v, "checkout"); e != nil || !v.Paid || f.lastCapture != "1000" {
		t.Fatalf("retry did not capture: %+v %v", v, e)
	}
}

func TestServiceCardHoldReleasedWhenCancelledOrTooSmall(t *testing.T) {
	// Cancelled before the client paid: the link is closed.
	db, work, f, c, restore := heldWork(t, 6000, 60)
	serviceWorkAction(db, c, work, "checkout")
	v, e := serviceWorkAction(db, c, work, "cancel")
	if e != nil || v.State != "cancelled" || f.expires != 1 {
		t.Fatalf("open link not closed on cancel: %+v %v", v, e)
	}
	restore()

	// Cancelled after the hold: the hold is released, nothing captured.
	db, work, f, c, restore = heldWork(t, 6000, 60)
	serviceWorkAction(db, c, work, "checkout")
	f.authorize()
	db.Exec(`UPDATE service_work SET state='open',connected_ms=600000 WHERE id=?`, work.ID)
	v, e = serviceWorkAction(db, c, work, "cancel")
	if e != nil || v.State != "cancelled" || f.cancels != 1 || f.captures != 0 || v.Paid {
		t.Fatalf("hold not released on cancel: %+v %v", v, e)
	}
	restore()

	// Finished under the 0.50 EUR minimum: released instead of captured.
	db, work, f, c, restore = heldWork(t, 6000, 60)
	defer restore()
	serviceWorkAction(db, c, work, "checkout")
	f.authorize()
	serviceWorkAction(db, c, work, "checkout")
	db.Exec(`UPDATE service_work SET state='open',connected_ms=20000 WHERE id=?`, work.ID)
	v, e = serviceWorkAction(db, c, work, "finish")
	if e != nil || v.Paid || v.Authorized || f.cancels != 1 || f.captures != 0 || v.AmountCents != 33 {
		t.Fatalf("small amount not released: %+v %v", v, e)
	}
}

func TestServiceTechnicianChoosesTheCeiling(t *testing.T) {
	db, lic, token, c := serviceTestFixture(t)
	d, err := dbpkg.CreatePermanentEnrollment(db, lic.CustomerID, lic.LicenseID, "Poste", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`UPDATE devices SET enrollment_version=2,peer_auth_version=1,rustdesk_id='123456789' WHERE device_id=?`, d.DeviceID); err != nil {
		t.Fatal(err)
	}
	rate, err := dbpkg.CreateServiceRate(db, lic.CustomerID, dbpkg.ServiceRate{Label: "Hourly", Mode: "hourly", Cents: 6000})
	if err != nil || rate.PayTiming != "start" {
		t.Fatal("hourly rates must default to a card hold", err)
	}
	h := middleware.TechnicianAuth(db)(TechnicianServiceBillingHandler(db, c))
	body := func(capMinutes int) string {
		return fmt.Sprintf(`{"rate_id":%q,"target_kind":"device","target_id":%q,"client_agreed":true,"cap_minutes":%d}`, rate.ID, d.DeviceID, capMinutes)
	}
	if res := serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body(45)); res.Code != 409 {
		t.Fatal("unsupported ceiling accepted", res.Code)
	}
	res := serviceTestCall(h, "POST", "/api/v1/technician/service-billing", token, body(120))
	if res.Code != 201 {
		t.Fatal(res.Code, res.Body.String())
	}
	var w dbpkg.ServiceWork
	json.Unmarshal(res.Body.Bytes(), &w)
	if w.HoldCents != 12000 || w.CapMS != 7200000 || w.PayTiming != "start" || w.ConnectAllowed {
		t.Fatalf("unexpected hold: %+v", w)
	}
	if res = serviceTestCall(h, "GET", "/api/v1/technician/service-billing", token, ""); !strings.Contains(res.Body.String(), `"cap_minutes":[30,60,90,120,180,240,480]`) || !strings.Contains(res.Body.String(), `"pay_timing":"start"`) {
		t.Fatal("catalog misses the payment timing or the ceilings", res.Body.String())
	}
}
