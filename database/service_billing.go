package database

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var ErrServiceState = errors.New("prestation indisponible ou état incompatible")

type ServiceMerchant struct {
	CustomerID   int64  `json:"-"`
	Enabled      bool   `json:"enabled"`
	AccountID    string `json:"account_id"`
	SetupStarted int64  `json:"-"`
}
type ServiceRate struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Mode   string `json:"mode"`
	Cents  int64  `json:"cents"`
	Active bool   `json:"active"`
	// PayTiming is "start" (paid or card authorised before the remote
	// control) or "end" (payment link after the work).
	PayTiming string `json:"pay_timing"`
}

// Ceilings offered for an hourly rate paid at the start: the card is
// authorised for the rate times the ceiling, and only the confirmed time is
// captured when the work is closed.
var ServiceCapMinutes = []int64{30, 60, 90, 120, 180, 240, 480}

func validServiceCap(minutes int64) bool {
	for _, m := range ServiceCapMinutes {
		if m == minutes {
			return true
		}
	}
	return false
}

type ServiceWork struct {
	ID              string `json:"id"`
	CustomerID      int64  `json:"-"`
	LicenseID       string `json:"license_id"`
	MemberID        string `json:"-"`
	TargetKind      string `json:"target_kind"`
	TargetID        string `json:"target_id"`
	PeerID          string `json:"peer_id"`
	Label           string `json:"label"`
	Mode            string `json:"mode"`
	RateCents       int64  `json:"rate_cents"`
	AccountID       string `json:"-"`
	State           string `json:"state"`
	Paid            bool   `json:"paid"`
	ConnectedMS     int64  `json:"connected_ms"`
	AmountCents     int64  `json:"amount_cents"`
	CreatedAt       int64  `json:"created_at"`
	ConnectionID    string `json:"-"`
	Sequence        int64  `json:"-"`
	CumulativeMS    int64  `json:"-"`
	LastSeenMS      int64  `json:"-"`
	ConnectionOpen  bool   `json:"connection_open"`
	CheckoutID      string `json:"-"`
	CheckoutURL     string `json:"checkout_url,omitempty"`
	CheckoutStarted int64  `json:"-"`
	PayTiming       string `json:"pay_timing"`
	// For an hourly rate paid at the start: the authorised ceiling, the
	// amount held on the card and whether Stripe confirmed the hold.
	CapMS          int64  `json:"cap_ms"`
	HoldCents      int64  `json:"hold_cents"`
	Authorized     bool   `json:"authorized"`
	PaymentIntent  string `json:"-"`
	ConnectAllowed bool   `json:"connect_allowed"`
}

// Held reports an hourly rate whose payment is secured by a card hold.
func (w *ServiceWork) Held() bool { return w.Mode == "hourly" && w.PayTiming == "start" }

// CanConnect is the single rule deciding whether the remote control may run
// (and be metered): paid fixed price, confirmed card hold under its ceiling,
// or a payment due at the end.
func (w *ServiceWork) CanConnect() bool {
	if w.State == "finished" || w.State == "cancelled" {
		return false
	}
	if w.Held() {
		return w.Authorized && w.ConnectedMS < w.CapMS
	}
	if w.Mode == "prepaid" && w.PayTiming == "start" {
		return w.Paid
	}
	return true
}

func ServiceID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "SVC-" + hex.EncodeToString(b[:]), nil
}
func GetServiceMerchant(db *sql.DB, customer int64) (*ServiceMerchant, error) {
	m := &ServiceMerchant{CustomerID: customer}
	err := db.QueryRow(`SELECT enabled,account_id,setup_started FROM service_merchants WHERE customer_id=?`, customer).Scan(&m.Enabled, &m.AccountID, &m.SetupStarted)
	if errors.Is(err, sql.ErrNoRows) {
		return m, nil
	}
	return m, err
}
func EnsureServiceMerchant(db *sql.DB, customer int64) (*ServiceMerchant, error) {
	_, err := db.Exec(`INSERT INTO service_merchants(customer_id,setup_started) VALUES(?,?) ON CONFLICT(customer_id) DO NOTHING`, customer, time.Now().Unix())
	if err != nil {
		return nil, err
	}
	return GetServiceMerchant(db, customer)
}
func ListServiceRates(db *sql.DB, customer int64) ([]ServiceRate, error) {
	rows, err := db.Query(`SELECT id,label,mode,cents,active,pay_timing FROM service_rates WHERE customer_id=? ORDER BY active DESC,rowid DESC LIMIT 200`, customer)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceRate{}
	for rows.Next() {
		var r ServiceRate
		if err = rows.Scan(&r.ID, &r.Label, &r.Mode, &r.Cents, &r.Active, &r.PayTiming); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func CreateServiceRate(db *sql.DB, customer int64, r ServiceRate) (*ServiceRate, error) {
	r.Label = strings.TrimSpace(r.Label)
	if r.PayTiming == "" {
		r.PayTiming = "start"
	}
	if (r.PayTiming != "start" && r.PayTiming != "end") || r.Label == "" || len(r.Label) > 160 || strings.ContainsAny(r.Label, "\x00\r\n") || (r.Mode != "prepaid" && r.Mode != "hourly") || r.Cents < 50 || r.Cents > 1000000 {
		return nil, ErrServiceState
	}
	var err error
	r.ID, err = ServiceID()
	if err != nil {
		return nil, err
	}
	r.Active = true
	result, err := db.Exec(`INSERT INTO service_rates(id,customer_id,label,mode,cents,pay_timing) SELECT ?,?,?,?,?,? WHERE (SELECT COUNT(*) FROM service_rates WHERE customer_id=? AND active=1)<100`, r.ID, customer, r.Label, r.Mode, r.Cents, r.PayTiming, customer)
	if err != nil {
		return nil, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return nil, ErrServiceState
	}
	return &r, nil
}

const serviceColumns = `id,customer_id,license_id,member_id,target_kind,target_id,peer_id,label,mode,rate_cents,account_id,state,paid,connected_ms,amount_cents,created_at,connection_id,sequence,cumulative_ms,last_seen_ms,connection_open,checkout_id,checkout_url,checkout_started,pay_timing,cap_ms,hold_cents,authorized,payment_intent`

type serviceScanner interface{ Scan(...any) error }

func scanService(row serviceScanner) (*ServiceWork, error) {
	var w ServiceWork
	err := row.Scan(&w.ID, &w.CustomerID, &w.LicenseID, &w.MemberID, &w.TargetKind, &w.TargetID, &w.PeerID, &w.Label, &w.Mode, &w.RateCents, &w.AccountID, &w.State, &w.Paid, &w.ConnectedMS, &w.AmountCents, &w.CreatedAt, &w.ConnectionID, &w.Sequence, &w.CumulativeMS, &w.LastSeenMS, &w.ConnectionOpen, &w.CheckoutID, &w.CheckoutURL, &w.CheckoutStarted, &w.PayTiming, &w.CapMS, &w.HoldCents, &w.Authorized, &w.PaymentIntent)
	w.ConnectAllowed = err == nil && w.CanConnect()
	return &w, err
}
func GetServiceWork(db *sql.DB, id string) (*ServiceWork, error) {
	return scanService(db.QueryRow(`SELECT `+serviceColumns+` FROM service_work WHERE id=?`, id))
}
func ListServiceWork(db *sql.DB, customer int64, license, member string) ([]ServiceWork, error) {
	rows, err := db.Query(`SELECT `+serviceColumns+` FROM service_work WHERE customer_id=? AND (?='' OR license_id=?) AND (?='' OR member_id=?) ORDER BY created_at DESC LIMIT 100`, customer, license, license, member, member)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceWork{}
	for rows.Next() {
		w, e := scanService(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

// ErrServiceCap reports a ceiling outside the offered choices or whose hold
// would be under Stripe's 0.50 EUR minimum.
var ErrServiceCap = errors.New("plafond invalide : choisissez une durée maximale dont le montant atteint au moins 0,50 €")

// ErrServiceCapMissing asks for an application that offers the ceiling.
var ErrServiceCapMissing = errors.New("ce tarif est payé par empreinte bancaire : mettez à jour l'application RelaisDesk Technicien pour choisir la durée maximale")

func CreateServiceWork(db *sql.DB, customer int64, license, member, kind, target, peer, rate string, capMinutes int64) (*ServiceWork, error) {
	id, err := ServiceID()
	if err != nil {
		return nil, err
	}
	var mode, timing string
	var cents int64
	err = db.QueryRow(`SELECT mode,pay_timing,cents FROM service_rates WHERE id=? AND customer_id=? AND active=1`, rate, customer).Scan(&mode, &timing, &cents)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrServiceState
	}
	if err != nil {
		return nil, err
	}
	var capMS, hold int64
	if mode == "hourly" && timing == "start" {
		if capMinutes == 0 {
			// Sent by applications older than the card hold.
			return nil, ErrServiceCapMissing
		}
		if !validServiceCap(capMinutes) {
			return nil, ErrServiceCap
		}
		capMS = capMinutes * 60000
		if hold, err = ServiceAmount(cents, capMS); err != nil || hold < 50 {
			return nil, ErrServiceCap
		}
	}
	// The rate is re-checked unchanged in the insert itself.
	result, err := db.Exec(`INSERT INTO service_work(id,customer_id,license_id,member_id,target_kind,target_id,peer_id,label,mode,rate_cents,account_id,amount_cents,created_at,pay_timing,cap_ms,hold_cents)
 SELECT ?,r.customer_id,?,?,?,?,?,r.label,r.mode,r.cents,m.account_id,CASE WHEN r.mode='prepaid' THEN r.cents ELSE 0 END,?,r.pay_timing,?,?
 FROM service_rates r JOIN service_merchants m ON m.customer_id=r.customer_id WHERE r.id=? AND r.customer_id=? AND r.active=1 AND r.mode=? AND r.pay_timing=? AND r.cents=? AND m.enabled=1 AND m.account_id<>'' AND EXISTS(SELECT 1 FROM licences WHERE license_id=? AND customer_id=r.customer_id)`, id, license, member, kind, target, peer, time.Now().Unix(), capMS, hold, rate, customer, mode, timing, cents, license)
	if err != nil {
		return nil, err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return nil, ErrServiceState
	}
	return GetServiceWork(db, id)
}

// Only bounded, consecutive confirmations contribute time; silence never does.
func RecordServicePulse(db *sql.DB, id, connection string, seq, cumulative int64, closed bool, now time.Time) (*ServiceWork, error) {
	if len(connection) != 32 || seq < 1 || cumulative < 0 || cumulative > 7*24*3600000 {
		return nil, ErrServiceState
	}
	if _, err := hex.DecodeString(connection); err != nil {
		return nil, ErrServiceState
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	w, err := scanService(tx.QueryRow(`SELECT `+serviceColumns+` FROM service_work WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	// A closing pulse of the running connection is still recorded once the
	// ceiling is reached, so the work can be closed cleanly.
	closing := closed && w.ConnectionID == connection && w.ConnectionOpen && w.State == "open"
	if !w.CanConnect() && !closing {
		return nil, ErrServiceState
	}
	at := now.UnixMilli()
	if w.ConnectionID == connection {
		if seq <= w.Sequence {
			return w, nil
		}
		if !w.ConnectionOpen || cumulative < w.CumulativeMS {
			return nil, ErrServiceState
		}
		delta := cumulative - w.CumulativeMS
		gap := at - w.LastSeenMS
		if gap < 0 || delta > gap+1000 {
			return nil, ErrServiceState
		}
		if gap <= 6000 && seq == w.Sequence+1 {
			credited := delta
			if credited > gap {
				credited = gap
			}
			w.ConnectedMS += credited
			if w.Held() && w.ConnectedMS > w.CapMS {
				// Time past the authorised ceiling is never billed.
				w.ConnectedMS = w.CapMS
			}
		}
	} else {
		if (w.ConnectionOpen && at-w.LastSeenMS < 10000) || seq != 1 || cumulative != 0 || closed {
			return nil, ErrServiceState
		}
	}
	if w.ConnectedMS > 7*24*3600000 {
		return nil, ErrServiceState
	}
	_, err = tx.Exec(`UPDATE service_work SET state='open',connected_ms=?,connection_id=?,sequence=?,cumulative_ms=?,last_seen_ms=?,connection_open=? WHERE id=?`, w.ConnectedMS, connection, seq, cumulative, at, !closed, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return GetServiceWork(db, id)
}
func ServiceAmount(cents, ms int64) (int64, error) {
	if cents < 50 || cents > 1000000 || ms < 0 || ms > 7*24*3600000 {
		return 0, ErrServiceState
	}
	return (cents*ms + 1800000) / 3600000, nil
}
func FinishServiceWork(db *sql.DB, id string, cancel bool, now time.Time) (*ServiceWork, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	w, err := scanService(tx.QueryRow(`SELECT `+serviceColumns+` FROM service_work WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	if w.State == "finished" || w.State == "cancelled" {
		return w, nil
	}
	if !cancel && w.Mode == "prepaid" && w.PayTiming == "start" && !w.Paid {
		return nil, errors.New("forfait non payé : annulez-le ou attendez la confirmation du paiement")
	}
	if !cancel && w.Held() && !w.Authorized {
		return nil, errors.New("empreinte bancaire non confirmée : annulez la prestation ou attendez la confirmation")
	}
	if w.ConnectionOpen && now.UnixMilli()-w.LastSeenMS < 10000 {
		return nil, errors.New("fermez la prise en main avant de terminer la prestation")
	}
	state := "finished"
	amount := w.AmountCents
	if cancel {
		if w.CheckoutStarted != 0 || w.Paid {
			if w.Held() {
				return nil, errors.New("une empreinte bancaire existe : elle doit d'abord être libérée")
			}
			return nil, errors.New("un paiement existe : gérer le remboursement depuis Stripe")
		}
		state = "cancelled"
	} else if w.Mode == "hourly" {
		billed := w.ConnectedMS
		if w.Held() && billed > w.CapMS {
			billed = w.CapMS
		}
		amount, err = ServiceAmount(w.RateCents, billed)
		if err != nil {
			return nil, err
		}
	}
	_, err = tx.Exec(`UPDATE service_work SET state=?,connection_open=0,amount_cents=? WHERE id=?`, state, amount, id)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return GetServiceWork(db, id)
}

// CancelReleasedServiceWork cancels a card-hold work once its Stripe
// authorisation or Checkout session has been released by the caller.
func CancelReleasedServiceWork(db *sql.DB, id string, now time.Time) (*ServiceWork, error) {
	w, err := GetServiceWork(db, id)
	if err != nil {
		return nil, err
	}
	if w.State == "cancelled" {
		return w, nil
	}
	if !w.Held() || w.Paid || w.State == "finished" {
		return nil, ErrServiceState
	}
	if w.ConnectionOpen && now.UnixMilli()-w.LastSeenMS < 10000 {
		return nil, errors.New("fermez la prise en main avant d'annuler la prestation")
	}
	if _, err = db.Exec(`UPDATE service_work SET state='cancelled',connection_open=0,authorized=0,amount_cents=0 WHERE id=? AND paid=0 AND state IN ('prepared','open')`, id); err != nil {
		return nil, err
	}
	return GetServiceWork(db, id)
}

// MarkServiceAuthorized records the card hold confirmed by Stripe.
func MarkServiceAuthorized(db *sql.DB, id, checkout, intent string) error {
	_, err := db.Exec(`UPDATE service_work SET authorized=1,payment_intent=? WHERE id=? AND checkout_id=? AND paid=0 AND state IN ('prepared','open') AND (payment_intent='' OR payment_intent=?) AND mode='hourly' AND pay_timing='start'`, intent, id, checkout, intent)
	return err
}

// MarkServiceCaptured records the captured amount of a card hold.
func MarkServiceCaptured(db *sql.DB, id, intent string) error {
	_, err := db.Exec(`UPDATE service_work SET paid=1,authorized=0 WHERE id=? AND payment_intent=? AND state='finished' AND mode='hourly' AND pay_timing='start'`, id, intent)
	return err
}

// MarkServiceReleased records a hold released without capture (amount under
// the Stripe minimum, or nothing to bill).
func MarkServiceReleased(db *sql.DB, id, intent string) error {
	_, err := db.Exec(`UPDATE service_work SET authorized=0 WHERE id=? AND payment_intent=? AND paid=0 AND mode='hourly' AND pay_timing='start'`, id, intent)
	return err
}

// migrateServicePayTiming adds the payment-timing columns. Rates created
// before default to the start; works already prepared keep their original
// behaviour (hourly works were always paid at the end).
func migrateServicePayTiming(db *sql.DB) error {
	if err := ensureColumn(db, "service_rates", "pay_timing", "TEXT NOT NULL DEFAULT 'start' CHECK(pay_timing IN ('start','end'))"); err != nil {
		return err
	}
	var existing int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('service_work') WHERE name='pay_timing'`).Scan(&existing); err != nil {
		return err
	}
	if existing == 0 {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(`ALTER TABLE service_work ADD COLUMN pay_timing TEXT NOT NULL DEFAULT 'start' CHECK(pay_timing IN ('start','end'))`); err != nil {
			return err
		}
		if _, err = tx.Exec(`UPDATE service_work SET pay_timing='end' WHERE mode='hourly'`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	for _, c := range []struct{ column, definition string }{
		{"cap_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"hold_cents", "INTEGER NOT NULL DEFAULT 0"},
		{"authorized", "INTEGER NOT NULL DEFAULT 0 CHECK(authorized IN (0,1))"},
		{"payment_intent", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := ensureColumn(db, "service_work", c.column, c.definition); err != nil {
			return err
		}
	}
	return nil
}
