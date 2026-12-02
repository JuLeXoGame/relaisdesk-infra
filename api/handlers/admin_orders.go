package handlers

import (
	dbpkg "database"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"api/config"
	"api/cryptopay"
	"api/mailer"
)

type AdminOrderView struct {
	dbpkg.Order
	PaymentComplete  bool `json:"payment_complete"`
	LicenseCreated   bool `json:"license_created"`
	InvoiceCreated   bool `json:"invoice_created"`
	LicenseEmailSent bool `json:"license_email_sent"`
	InvoiceEmailSent bool `json:"invoice_email_sent"`
	FulfillmentDone  bool `json:"fulfillment_done"`
	// Crypto summarizes the latest quote of a crypto order (nil otherwise)
	// so the operator can reconcile OKX deposits manually when needed.
	Crypto *AdminCryptoView `json:"crypto,omitempty"`
}

// AdminCryptoView is the operator-facing summary of a crypto quote.
type AdminCryptoView struct {
	Asset        string  `json:"asset"`
	AmountCrypto string  `json:"amount_crypto"`
	RateEUR      string  `json:"rate_eur"`
	PayAddress   string  `json:"pay_address"`
	DestTag      *uint32 `json:"dest_tag,omitempty"`
	Status       string  `json:"status"`
	ExpiresAt    string  `json:"expires_at"`
	TxID         string  `json:"txid,omitempty"`
}

// AdminListOrdersHandler lists orders with filters.
func AdminListOrdersHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := r.URL.Query().Get("status")
		email := r.URL.Query().Get("email")
		page, limit := paginationParams(r, 0)

		orders, err := dbpkg.ListOrders(db, status, email, limit, (page-1)*limit)
		if err != nil {
			writeJSONError(w, err.Error(), http.StatusInternalServerError)
			return
		}
		total, err := dbpkg.CountOrders(db, status, email)
		if err != nil {
			writeJSONError(w, err.Error(), http.StatusInternalServerError)
			return
		}

		// Batch lookups: a few queries instead of N+1.
		ids := make([]string, 0, len(orders))
		var cryptoIDs []string
		for i := range orders {
			if orders[i].OrderID == "" {
				continue
			}
			ids = append(ids, orders[i].OrderID)
			if _, err := cryptopay.AssetForPaymentMethod(orders[i].PaymentMethod); err == nil {
				cryptoIDs = append(cryptoIDs, orders[i].OrderID)
			}
		}
		emailStatuses, err := dbpkg.GetOrderEmailStatusBatch(db, ids)
		if err != nil {
			writeJSONError(w, "Impossible de lire l'état de livraison des commandes", http.StatusInternalServerError)
			return
		}
		quotes, err := dbpkg.GetCryptoQuotesByOrderIDs(db, cryptoIDs)
		if err != nil {
			writeJSONError(w, err.Error(), http.StatusInternalServerError)
			return
		}

		views := make([]AdminOrderView, 0, len(orders))
		for _, order := range orders {
			emailStatus := emailStatuses[order.OrderID]
			view := AdminOrderView{
				Order:            order,
				PaymentComplete:  order.Status == "paid",
				LicenseCreated:   order.LicenseID != "",
				InvoiceCreated:   order.InvoiceNumber != "",
				LicenseEmailSent: emailStatus.LicenseSent,
				InvoiceEmailSent: emailStatus.InvoiceSent,
			}
			view.FulfillmentDone = view.PaymentComplete && view.LicenseCreated && view.InvoiceCreated &&
				view.LicenseEmailSent && view.InvoiceEmailSent
			if quote := quotes[order.OrderID]; quote != nil {
				view.Crypto = &AdminCryptoView{
					Asset: quote.Asset, AmountCrypto: quote.AmountCrypto, RateEUR: quote.RateEUR,
					PayAddress: quote.PayAddress, DestTag: quote.DestTag, Status: quote.Status,
					ExpiresAt: quote.ExpiresAt.UTC().Format(time.RFC3339), TxID: quote.TxID,
				}
			}
			views = append(views, view)
		}

		writeJSON(w, http.StatusOK, map[string]interface{}{
			"orders": views,
			"total":  total,
			"page":   page,
			"limit":  limit,
		})
	}
}

// AdminMarkOrderPaidHandler marks a bank transfer as paid or retries any
// missing fulfillment stage of an already paid order. Every stage is idempotent.
func AdminMarkOrderPaidHandler(db *sql.DB, cfg *config.Config, mail *mailer.Mailer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pathParts := strings.Split(r.URL.Path, "/")
		// /api/v1/admin/orders/{order_id}/mark-paid
		if len(pathParts) < 6 {
			writeJSONError(w, "Chemin invalide", http.StatusBadRequest)
			return
		}

		orderID := pathParts[5]
		order, err := dbpkg.GetOrderByID(db, orderID)
		if err != nil {
			writeJSONError(w, "Commande introuvable", http.StatusNotFound)
			return
		}

		alreadyPaid := order.Status == "paid"
		isCryptoOrder := order.PaymentMethod == "crypto_btc" || order.PaymentMethod == "crypto_xrp"
		if !alreadyPaid && (order.Status != "pending" || (order.PaymentMethod != "bank_transfer" && !isCryptoOrder)) {
			writeJSONError(w, "Seule une commande par virement ou crypto en attente peut être validée", http.StatusConflict)
			return
		}

		var lic *dbpkg.License
		if alreadyPaid {
			if order.LicenseID == "" {
				writeJSONError(w, "Commande payée sans licence associée", http.StatusConflict)
				return
			}
			lic, err = dbpkg.GetLicense(db, order.LicenseID)
		} else {
			methodTag := "Virement"
			if isCryptoOrder {
				methodTag = "Crypto (manuel)"
			}
			if order.OrderKind == "renewal" {
				lic, err = dbpkg.FulfillPendingRenewalOrder(db, order.OrderID, fmt.Sprintf("Renouvellement %s %s (%s)", methodTag, order.OrderID, order.Plan))
			} else {
				lic, err = dbpkg.FulfillPendingOrder(db, order.OrderID, fmt.Sprintf("Validation %s %s (%s)", methodTag, order.OrderID, order.Plan))
			}
		}
		if err != nil || lic == nil {
			writeJSONError(w, "Impossible de finaliser cette commande", http.StatusConflict)
			return
		}

		label := paymentLabel(order)
		notes := fmt.Sprintf("Paiement commande %s", order.OrderID)
		var cryptoQuote *dbpkg.CryptoQuote
		if isCryptoOrder {
			if q, qErr := dbpkg.GetCryptoQuoteByOrderID(db, order.OrderID); qErr == nil && q != nil {
				cryptoQuote = q
				txRef := q.TxID
				if txRef == "" {
					txRef = "validation manuelle"
				}
				notes = cryptoInvoiceNotes(q.Asset, q.AmountCrypto, q.RateEUR, q.QuotedAt, txRef)
				if !alreadyPaid {
					_, _ = dbpkg.MarkCryptoQuotePaidByID(db, q.ID, txRef, q.Sender, 1)
					_ = dbpkg.ExpireCryptoQuotesForOrder(db, order.OrderID)
				}
			}
		}
		createdInv, _, err := ensureOrderInvoice(
			db, cfg, order, label, notes,
		)
		if err != nil {
			log.Printf("[Admin Orders] Erreur facture pour commande %s: %v", order.OrderID, err)
			writeJSONError(w, "Commande payée, mais la facture n'a pas pu être générée; réessayez", http.StatusInternalServerError)
			return
		}
		if isCryptoOrder && cryptoQuote != nil && !alreadyPaid {
			txRef := cryptoQuote.TxID
			if txRef == "" {
				txRef = "validation-manuelle"
			}
			_ = dbpkg.RecordCryptoPayment(db, &dbpkg.CryptoPayment{
				OrderID: order.OrderID, InvoiceNumber: createdInv.InvoiceNumber, Asset: cryptoQuote.Asset,
				AmountCrypto: cryptoQuote.AmountCrypto, RateEUR: cryptoQuote.RateEUR, RateAt: cryptoQuote.QuotedAt,
				TxID: txRef, Sender: cryptoQuote.Sender,
			})
		}
		if err := EnqueueOrderDeliveryEmail(db, order.OrderID, deliveryKeyFor(order, lic.LicenseKey)); err != nil {
			log.Printf("[Admin Orders] Notifications non mises en file pour commande %s: %v", order.OrderID, err)
			writeJSONError(w, "Commande payée, mais les notifications n'ont pas pu être mises en file", http.StatusInternalServerError)
			return
		}

		status := "paid"
		if alreadyPaid {
			status = "already_paid"
		}
		responseKey := lic.LicenseKey
		if alreadyPaid || order.OrderKind == "renewal" {
			// Re-read license: LicenseKey carries the stored hash, which
			// must never be displayed; show the hint instead.
			responseKey = lic.KeyHint
		}

		auditLog(r, "ORDER MARK-PAID", "commande "+order.OrderID+" validée, licence "+MaskLicenseID(lic.LicenseID))
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"status":         status,
			"order_id":       order.OrderID,
			"license_id":     lic.LicenseID,
			"license_key":    responseKey,
			"invoice_number": createdInv.InvoiceNumber,
			"email":          lic.Email,
			"expires_at":     lic.ExpiresAt.Format(time.RFC3339),
			"technicians":    lic.MaxConnections,
		})
	}
}

// AdminDeleteOrderHandler permanently deletes an order by its ID.
func AdminDeleteOrderHandler(db *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		orderID := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/admin/orders/"))
		if orderID == "" || strings.Contains(orderID, "/") {
			writeJSONError(w, "Identifiant de commande invalide", http.StatusBadRequest)
			return
		}

		if err := dbpkg.DeleteOrder(db, orderID); err != nil {
			writeJSONError(w, err.Error(), http.StatusBadRequest)
			return
		}

		auditLog(r, "ORDER DELETE", "commande "+orderID+" supprimée")
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"deleted":  true,
			"order_id": orderID,
		})
	}
}
