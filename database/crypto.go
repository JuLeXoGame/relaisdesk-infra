package database

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// CryptoQuote is a priced payment request for a crypto order. Amounts stay
// exact decimal strings; conversions happen once at quote time.
type CryptoQuote struct {
	ID              int64
	OrderID         string
	Asset           string // 'BTC' or 'XRP'
	AmountCrypto    string
	RateEUR         string
	RateSource      string
	QuotedAt        time.Time
	ExpiresAt       time.Time
	PayAddress      string
	DestTag         *uint32 // XRP only (fixed OKX deposit tag)
	Status          string // 'pending', 'paid', 'expired' or 'cancelled'
	TxID            string
	Sender          string
	Confirmations   int
}

// CryptoPayment is one row of the payments registry (cahier crypto section 6).
type CryptoPayment struct {
	ID            int64
	OrderID       string
	InvoiceNumber string
	Asset         string
	AmountCrypto  string
	RateEUR       string
	RateAt        time.Time
	TxID          string
	Sender        string
	CreatedAt     time.Time
}

// sqlRowScanner abstracts *sql.Row and *sql.Rows (single vs batch scans).
type sqlRowScanner interface {
	Scan(dest ...any) error
}

func scanCryptoQuote(row sqlRowScanner) (*CryptoQuote, error) {
	var q CryptoQuote
	var destTag sql.NullInt64
	var quotedAtRaw, expiresAtRaw any
	err := row.Scan(
		&q.ID, &q.OrderID, &q.Asset, &q.AmountCrypto, &q.RateEUR, &q.RateSource,
		&quotedAtRaw, &expiresAtRaw, &q.PayAddress, &destTag,
		&q.Status, &q.TxID, &q.Sender, &q.Confirmations,
	)
	if err != nil {
		return nil, err
	}
	if q.QuotedAt, err = ParseSQLiteTime(quotedAtRaw); err != nil {
		return nil, err
	}
	if q.ExpiresAt, err = ParseSQLiteTime(expiresAtRaw); err != nil {
		return nil, err
	}
	if destTag.Valid && destTag.Int64 > 0 {
		tag := uint32(destTag.Int64)
		q.DestTag = &tag
	}
	return &q, nil
}

const cryptoQuoteColumns = `
	id, order_id, asset, amount_crypto, rate_eur, rate_source,
	quoted_at, expires_at, pay_address, dest_tag,
	status, txid, sender, confirmations
`

// CreateCryptoQuote stores a pending quote for an order. One live quote per
// order: callers expire or cancel the previous one first.
func CreateCryptoQuote(db *sql.DB, quote *CryptoQuote) error {
	if quote == nil {
		return errors.New("devis crypto requis")
	}
	if quote.Asset != "BTC" && quote.Asset != "XRP" {
		return errors.New("actif crypto invalide")
	}
	if quote.OrderID == "" || quote.AmountCrypto == "" || quote.RateEUR == "" || quote.PayAddress == "" {
		return errors.New("devis crypto incomplet")
	}
	if quote.Asset == "XRP" && quote.DestTag == nil {
		return errors.New("destination tag XRP requis")
	}
	now := time.Now().UTC()
	res, err := db.Exec(`
		INSERT INTO crypto_quotes (
			order_id, asset, amount_crypto, rate_eur, rate_source,
			quoted_at, expires_at, pay_address, dest_tag,
			status, txid, sender, confirmations,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', '', '', 0, ?, ?)
	`,
		quote.OrderID, quote.Asset, quote.AmountCrypto, quote.RateEUR, "OKX",
		quote.QuotedAt.UTC().Format(time.RFC3339), quote.ExpiresAt.UTC().Format(time.RFC3339),
		quote.PayAddress, destTagValue(quote.DestTag),
		now.Format(time.RFC3339), now.Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("création devis crypto: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	quote.ID = id
	quote.Status = "pending"
	quote.RateSource = "OKX"
	return nil
}

func destTagValue(tag *uint32) any {
	if tag == nil {
		return nil
	}
	return int64(*tag)
}

// GetCryptoQuoteByOrderID returns the latest quote of an order.
func GetCryptoQuoteByOrderID(db *sql.DB, orderID string) (*CryptoQuote, error) {
	return scanCryptoQuote(db.QueryRow(`
		SELECT `+cryptoQuoteColumns+`
		FROM crypto_quotes WHERE order_id = ? ORDER BY id DESC LIMIT 1
	`, orderID))
}

// GetCryptoQuotesByOrderIDs returns the latest quote of each order in a few
// chunked queries instead of one query per order (N+1). Orders without any
// quote are absent from the returned map.
func GetCryptoQuotesByOrderIDs(db *sql.DB, orderIDs []string) (map[string]*CryptoQuote, error) {
	out := make(map[string]*CryptoQuote, len(orderIDs))
	for _, chunk := range chunkStrings(orderIDs, 500) {
		placeholders := make([]string, len(chunk))
		args := make([]interface{}, len(chunk))
		for i, id := range chunk {
			placeholders[i] = "?"
			args[i] = id
		}
		rows, err := db.Query(`SELECT `+cryptoQuoteColumns+` FROM crypto_quotes WHERE order_id IN (`+strings.Join(placeholders, ",")+`) ORDER BY id DESC`, args...)
		if err != nil {
			return nil, fmt.Errorf("requête batch devis crypto: %w", err)
		}
		for rows.Next() {
			q, err := scanCryptoQuote(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			if _, seen := out[q.OrderID]; !seen {
				out[q.OrderID] = q
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("requête batch devis crypto: %w", err)
		}
		rows.Close()
	}
	return out, nil
}

// GetCryptoQuoteByID returns one quote by row id.
func GetCryptoQuoteByID(db *sql.DB, id int64) (*CryptoQuote, error) {
	if id <= 0 {
		return nil, sql.ErrNoRows
	}
	return scanCryptoQuote(db.QueryRow(`
		SELECT `+cryptoQuoteColumns+`
		FROM crypto_quotes WHERE id = ?
	`, id))
}

const cryptoQuoteColumnsAliased = `
	q.id, q.order_id, q.asset, q.amount_crypto, q.rate_eur, q.rate_source,
	q.quoted_at, q.expires_at, q.pay_address, q.dest_tag,
	q.status, q.txid, q.sender, q.confirmations
`

// ListOpenCryptoQuotes returns the matchable quotes of an asset for the OKX
// deposit watcher: pending quotes plus recently expired ones belonging to
// orders that are still pending. Pending rows come first, oldest first.
func ListOpenCryptoQuotes(db *sql.DB, asset string, expiredSince time.Time, limit int) ([]CryptoQuote, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := db.Query(`
		SELECT `+cryptoQuoteColumnsAliased+`
		FROM crypto_quotes q
		JOIN orders o ON o.order_id = q.order_id
		WHERE q.asset = ?
		  AND o.status = 'pending'
		  AND (q.status = 'pending' OR (q.status = 'expired' AND q.expires_at > ?))
		ORDER BY CASE q.status WHEN 'pending' THEN 0 ELSE 1 END ASC, q.id ASC
		LIMIT ?
	`, asset, expiredSince.UTC().Format(time.RFC3339), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CryptoQuote
	for rows.Next() {
		var q CryptoQuote
		var destTag sql.NullInt64
		var quotedAtRaw, expiresAtRaw any
		if err := rows.Scan(
			&q.ID, &q.OrderID, &q.Asset, &q.AmountCrypto, &q.RateEUR, &q.RateSource,
			&quotedAtRaw, &expiresAtRaw, &q.PayAddress, &destTag,
			&q.Status, &q.TxID, &q.Sender, &q.Confirmations,
		); err != nil {
			return nil, err
		}
		if q.QuotedAt, err = ParseSQLiteTime(quotedAtRaw); err != nil {
			return nil, err
		}
		if q.ExpiresAt, err = ParseSQLiteTime(expiresAtRaw); err != nil {
			return nil, err
		}
		if destTag.Valid && destTag.Int64 > 0 {
			tag := uint32(destTag.Int64)
			q.DestTag = &tag
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

// MarkCryptoQuotePaidByID flips one open (pending or recently expired) quote
// to paid. It reports whether the quote transitioned (false when already
// settled: safe to call twice, and a second deposit never re-pays).
func MarkCryptoQuotePaidByID(db *sql.DB, quoteID int64, txid, sender string, confirmations int) (bool, error) {
	if quoteID <= 0 {
		return false, errors.New("devis crypto requis")
	}
	res, err := db.Exec(`
		UPDATE crypto_quotes
		SET status = 'paid', txid = ?, sender = ?, confirmations = ?, updated_at = ?
		WHERE id = ? AND status IN ('pending', 'expired')
	`, txid, sender, confirmations, time.Now().UTC().Format(time.RFC3339), quoteID)
	if err != nil {
		return false, err
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows == 1, nil
}

// ExpireCryptoQuotes expires pending quotes past their deadline.
func ExpireCryptoQuotes(db *sql.DB, now time.Time) (int64, error) {
	res, err := db.Exec(`
		UPDATE crypto_quotes SET status = 'expired', updated_at = ?
		WHERE status = 'pending' AND expires_at <= ?
	`, now.UTC().Format(time.RFC3339), now.UTC().Format(time.RFC3339))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ExpireCryptoQuotesForOrder expires the pending quotes of one order (used
// before issuing a refreshed quote).
func ExpireCryptoQuotesForOrder(db *sql.DB, orderID string) error {
	_, err := db.Exec(`
		UPDATE crypto_quotes SET status = 'expired', updated_at = ?
		WHERE order_id = ? AND status = 'pending'
	`, time.Now().UTC().Format(time.RFC3339), orderID)
	return err
}

// RecordCryptoPayment appends one row to the payments registry.
func RecordCryptoPayment(db *sql.DB, payment *CryptoPayment) error {
	if payment == nil || payment.OrderID == "" || payment.Asset == "" || payment.AmountCrypto == "" {
		return errors.New("paiement crypto incomplet")
	}
	_, err := db.Exec(`
		INSERT INTO crypto_payments (
			order_id, invoice_number, asset, amount_crypto, rate_eur, rate_at,
			txid, sender, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`,
		payment.OrderID, payment.InvoiceNumber, payment.Asset, payment.AmountCrypto,
		payment.RateEUR, payment.RateAt.UTC().Format(time.RFC3339),
		payment.TxID, payment.Sender, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// ListCryptoPaymentsByOrder returns the registry rows of an order.
func ListCryptoPaymentsByOrder(db *sql.DB, orderID string) ([]CryptoPayment, error) {
	rows, err := db.Query(`
		SELECT id, order_id, invoice_number, asset, amount_crypto, rate_eur, rate_at,
		       txid, sender, created_at
		FROM crypto_payments WHERE order_id = ? ORDER BY id ASC
	`, orderID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CryptoPayment
	for rows.Next() {
		var p CryptoPayment
		var rateAtRaw, createdAtRaw any
		if err := rows.Scan(
			&p.ID, &p.OrderID, &p.InvoiceNumber, &p.Asset, &p.AmountCrypto,
			&p.RateEUR, &rateAtRaw, &p.TxID, &p.Sender, &createdAtRaw,
		); err != nil {
			return nil, err
		}
		var err error
		if p.RateAt, err = ParseSQLiteTime(rateAtRaw); err != nil {
			return nil, err
		}
		if p.CreatedAt, err = ParseSQLiteTime(createdAtRaw); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// IsSeenCryptoDeposit reports whether an OKX deposit id was already observed
// (either matched to a quote or quarantined for manual reconciliation).
func IsSeenCryptoDeposit(db *sql.DB, depID string) (bool, error) {
	depID = strings.TrimSpace(depID)
	if depID == "" {
		return false, nil
	}
	var exists int
	err := db.QueryRow(`SELECT 1 FROM crypto_seen_deposits WHERE dep_id = ?`, depID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil && exists == 1, err
}

// RecordSeenCryptoDeposit persistently records an observed OKX deposit id
// (status='matched' or 'unmatched_manual') so later quotes can never claim a
// previously unmatched deposit. Returns true if newly recorded.
func RecordSeenCryptoDeposit(db *sql.DB, depID, asset, txid, amount, status, orderID string) (bool, error) {
	depID = strings.TrimSpace(depID)
	if depID == "" {
		return false, errors.New("dep_id requis")
	}
	res, err := db.Exec(`
		INSERT OR IGNORE INTO crypto_seen_deposits (dep_id, asset, txid, amount, status, order_id, seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, depID, strings.ToUpper(strings.TrimSpace(asset)), strings.TrimSpace(txid), strings.TrimSpace(amount),
		strings.TrimSpace(status), strings.TrimSpace(orderID), time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ExtendOrderExpiryForCrypto ensures a pending order's expires_at stays at
// least minExpiresAt so hourly order expiration cannot cancel an order while
// a freshly refreshed crypto quote (and its on-chain grace window) is live.
func ExtendOrderExpiryForCrypto(db *sql.DB, orderID string, minExpiresAt time.Time) error {
	target := minExpiresAt.UTC().Format(time.RFC3339)
	_, err := db.Exec(`
		UPDATE orders
		SET expires_at = ?
		WHERE order_id = ? AND status = 'pending'
		  AND (expires_at IS NULL OR julianday(expires_at) < julianday(?))
	`, target, orderID, target)
	return err
}
