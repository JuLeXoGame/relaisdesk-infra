package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"api/cryptopay"
	"api/invoice"
	dbpkg "database"
)

func TestC2_DepositHistoryTrueOKXPagination(t *testing.T) {
	// Simulate 105 deposits ordered newest-first (ts = 2000000 down to 1000000).
	// OKX `after=<ts>` returns strictly older records (ts < after).
	var all []string
	var allTs []int64
	baseTs := int64(1758500000000)
	for i := 0; i < 105; i++ {
		ts := baseTs - int64(i)*10000
		allTs = append(allTs, ts)
		all = append(all, fmt.Sprintf(`{"ccy":"BTC","amt":"0.001","from":"s","to":"bc1q","txId":"tx-%d","ts":"%d","state":"2","depId":"dep-%d"}`, i, ts, i))
	}
	pages := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		afterRaw := r.URL.Query().Get("after")
		var afterTs int64
		if afterRaw != "" {
			afterTs, _ = strconv.ParseInt(afterRaw, 10, 64)
		}
		var pageRows []string
		for i, ts := range allTs {
			if afterTs > 0 && ts >= afterTs {
				continue
			}
			pageRows = append(pageRows, all[i])
			if len(pageRows) == 100 {
				break
			}
		}
		_, _ = w.Write([]byte(`{"code":"0","msg":"","data":[` + strings.Join(pageRows, ",") + `]}`))
	}))
	defer server.Close()

	// Ask for deposits since index 102 (103 deposits should be returned across 2 pages!).
	since := strconv.FormatInt(allTs[102], 10)
	creds := cryptopay.OKXCredentials{Key: "k", Secret: "s", Passphrase: "p"}
	got, err := cryptopay.DepositHistory(context.Background(), server.Client(), server.URL, creds, "BTC", since)
	if err != nil {
		t.Fatal(err)
	}
	if pages != 2 || len(got) != 103 {
		t.Fatalf("C2: expected 2 pages & 103 deposits, got pages=%d count=%d", pages, len(got))
	}
}

func TestE2_DepositQuarantineAndCollisionAvoidance(t *testing.T) {
	now := time.Now().UTC()
	// Deposit arrives for 0.00024899 (1 satoshi short of quote 1 = 0.00024900).
	okx := mockOKXServer(t, map[string]string{
		"BTC": okxDepositRow("BTC", "0.00024899", "bc1qoperator", "UNDERPAID", "dep-quarantine-1", now.UnixMilli()),
	})
	defer okx.Close()

	db, err := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "e2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := cryptoTestConfig(okx.URL)
	cfg.InvoicesDir = t.TempDir()

	// Victim creates order 1 (0.00024900).
	rec1 := httptest.NewRecorder()
	PublicOrderHandler(db, cfg, nil)(rec1, httptest.NewRequest(http.MethodPost, "/api/v1/public/order", bytes.NewReader(cryptoOrderBody("crypto_btc"))))
	if rec1.Code != http.StatusCreated {
		t.Fatalf("order 1: %d %s", rec1.Code, rec1.Body.String())
	}
	var recap1 map[string]any
	_ = json.Unmarshal(rec1.Body.Bytes(), &recap1)

	// Watcher sees underpaid deposit -> must quarantine it in crypto_seen_deposits.
	drainCryptoInstructions(t, db, 1)
	pollOKXDepositsOnce(context.Background(), db, cfg, nil)
	seen, err := dbpkg.IsSeenCryptoDeposit(db, "dep-quarantine-1")
	if err != nil || !seen {
		t.Fatalf("E2: unmatched deposit was not persistently quarantined: seen=%v err=%v", seen, err)
	}

	// Second concurrent order for same plan must get a distinct collision-free amount!
	rec2 := httptest.NewRecorder()
	PublicOrderHandler(db, cfg, nil)(rec2, httptest.NewRequest(http.MethodPost, "/api/v1/public/order", bytes.NewReader(cryptoOrderBody("crypto_btc"))))
	if rec2.Code != http.StatusCreated {
		t.Fatalf("order 2: %d %s", rec2.Code, rec2.Body.String())
	}
	var recap2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &recap2)
	if recap2["amount_crypto"] == recap1["amount_crypto"] {
		t.Fatalf("E2: concurrent orders got identical crypto amount %v", recap2["amount_crypto"])
	}

	// Even if an attacker injects a quote matching 0.00024899 dated earlier, quarantined deposit must NEVER match!
	if _, err := db.Exec(`UPDATE crypto_quotes SET amount_crypto='0.00024899' WHERE order_id=?`, recap2["order_id"]); err != nil {
		t.Fatal(err)
	}
	drainCryptoInstructions(t, db, 1)
	pollOKXDepositsOnce(context.Background(), db, cfg, nil)
	if job, err := dbpkg.ClaimNextJob(db, time.Now().UTC()); err != nil || job != nil {
		t.Fatalf("E2: quarantined deposit was stolen by later quote: job=%+v err=%v", job, err)
	}
}

func TestE9_ExpiredOrderRefreshRejectedAndCancelledQuoteUnmodified(t *testing.T) {
	okx := mockRateServer(t, "100000")
	defer okx.Close()

	db, err := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "e9-handler.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := cryptoTestConfig(okx.URL)
	cfg.InvoicesDir = t.TempDir()

	rec := httptest.NewRecorder()
	PublicOrderHandler(db, cfg, nil)(rec, httptest.NewRequest(http.MethodPost, "/api/v1/public/order", bytes.NewReader(cryptoOrderBody("crypto_btc"))))
	if rec.Code != http.StatusCreated {
		t.Fatalf("order: %d", rec.Code)
	}
	var recap map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &recap)
	orderID := recap["order_id"].(string)
	q, err := dbpkg.GetCryptoQuoteByOrderID(db, orderID)
	if err != nil {
		t.Fatal(err)
	}

	// Expire the parent order -> refresh MUST return 409 Conflict.
	_, _ = db.Exec(`UPDATE crypto_quotes SET status='expired' WHERE order_id=?`, orderID)
	_, _ = db.Exec(`UPDATE orders SET expires_at=? WHERE order_id=?`, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), orderID)
	refRec := httptest.NewRecorder()
	CryptoQuoteRefreshHandler(db, cfg)(refRec, httptest.NewRequest(http.MethodPost, "/api/v1/public/crypto/quote", strings.NewReader(`{"order_id":"`+orderID+`","email":"crypto@example.com"}`)))
	if refRec.Code != http.StatusConflict {
		t.Fatalf("E9: refresh on expired order = %d, want 409", refRec.Code)
	}

	// Cancel parent order -> completeCryptoPayment MUST NOT flip quote status to 'paid'.
	_, _ = db.Exec(`UPDATE orders SET status='cancelled' WHERE order_id=?`, orderID)
	if err := completeCryptoPayment(db, cfg, orderID, q.ID, "TX-LATE", "bc1q", 1); err == nil {
		t.Fatal("E9: completeCryptoPayment succeeded on cancelled order")
	}
	qAfter, err := dbpkg.GetCryptoQuoteByID(db, q.ID)
	if err != nil || qAfter.Status == "paid" {
		t.Fatalf("E9: cancelled order flipped quote to paid: %+v err=%v", qAfter, err)
	}
}

func TestM12_ManualCryptoMarkPaidAnnualInvoiceAndHTMLUploadUTF8(t *testing.T) {
	okx := mockRateServer(t, "100000")
	defer okx.Close()

	db, err := dbpkg.InitDatabase(filepath.Join(t.TempDir(), "m12.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := cryptoTestConfig(okx.URL)
	cfg.InvoicesDir = t.TempDir()

	// 1. Annual invoice renders Annuel + 1-year period + crypto Notes in HTML & PDF.
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	inv := &dbpkg.Invoice{
		InvoiceNumber: "FAC-2026-0099", OrderID: "ORD-ANN", CustomerEmail: "ann@example.test", CustomerName: "SAS Annuel",
		Plan: "pro", BillingCycle: "annual", Technicians: 5, AmountHT: 590, AmountTTC: 590, Status: "paid",
		CreatedAt: now, Notes: "Montant crypto : 0.00590000 BTC – Cours : 100000 EUR/BTC (OKX) – TXID : TXANN123",
	}
	pdfPath, pdfBytes, err := invoice.GenerateInvoicePDF(cfg.InvoicesDir, inv, "Bitcoin (BTC)")
	if err != nil || !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || pdfPath == "" {
		t.Fatalf("PDF gen failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(filepath.Join(cfg.InvoicesDir, "FAC-2026-0099.html"))
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlBytes)
	if !strings.Contains(htmlStr, "(Annuel)") || !strings.Contains(htmlStr, "02/12/2027") || !strings.Contains(htmlStr, "TXANN123") {
		t.Fatalf("M12: HTML invoice missing annual/period/notes: %s", htmlStr)
	}

	// 2. AdminMarkOrderPaidHandler manually reconciles a pending crypto_btc order.
	recOrd := httptest.NewRecorder()
	PublicOrderHandler(db, cfg, nil)(recOrd, httptest.NewRequest(http.MethodPost, "/api/v1/public/order", bytes.NewReader(cryptoOrderBody("crypto_btc"))))
	if recOrd.Code != http.StatusCreated {
		t.Fatalf("crypto order: %d", recOrd.Code)
	}
	var recap map[string]any
	_ = json.Unmarshal(recOrd.Body.Bytes(), &recap)
	ordID := recap["order_id"].(string)

	recMark := httptest.NewRecorder()
	AdminMarkOrderPaidHandler(db, cfg, nil)(recMark, httptest.NewRequest(http.MethodPost, "/api/v1/admin/orders/"+ordID+"/mark-paid", nil))
	if recMark.Code != http.StatusOK {
		t.Fatalf("M12: manual mark-paid on crypto order failed: %d %s", recMark.Code, recMark.Body.String())
	}
	createdInv, err := dbpkg.GetInvoiceByOrderID(db, ordID)
	if err != nil || !strings.Contains(createdInv.Notes, "Montant crypto :") {
		t.Fatalf("M12: manual crypto invoice missing crypto notes: %+v err=%v", createdInv, err)
	}

	// 3. HTML upload with multibyte UTF-8 straddling byte 4096 must succeed; NUL byte after byte 4096 must fail.
	uploadHTML := func(name string, content []byte) int {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("customer_email", "html@example.test")
		_ = w.WriteField("customer_name", "HTML Client")
		_ = w.WriteField("amount", "100")
		fw, _ := w.CreateFormFile("file", name)
		_, _ = fw.Write(content)
		_ = w.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/admin/invoices/upload", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		rec := httptest.NewRecorder()
		AdminUploadInvoiceHandler(db, cfg)(rec, req)
		return rec.Code
	}
	// Prefix 4095 'a' bytes + 2-byte UTF-8 'é' (bytes 4095..4096) -> straddles 4096 boundary!
	validBoundaryHTML := append(append([]byte("<html>"), bytes.Repeat([]byte("a"), 4089)...), []byte("é</html>")...)
	if code := uploadHTML("boundary.html", validBoundaryHTML); code != http.StatusCreated {
		t.Fatalf("M12: valid UTF-8 HTML across 4096 boundary rejected: %d", code)
	}
	nulAfter4096 := append(append([]byte("<html>"), bytes.Repeat([]byte("a"), 5000)...), 0x00, '<', '/', 'h', 't', 'm', 'l', '>')
	if code := uploadHTML("nul.html", nulAfter4096); code != http.StatusBadRequest {
		t.Fatalf("M12: HTML with NUL byte after 4096 accepted: %d", code)
	}
}
