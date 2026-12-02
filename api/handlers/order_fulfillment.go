package handlers

import (
	"bytes"
	dbpkg "database"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"api/config"
	"api/invoice"
	"api/mailer"
)

func ensureOrderInvoice(db *sql.DB, cfg *config.Config, order *dbpkg.Order, paymentLabel, notes string) (*dbpkg.Invoice, []byte, error) {
	if order == nil || cfg == nil {
		return nil, nil, fmt.Errorf("commande ou configuration manquante")
	}
	name := strings.TrimSpace(order.BillingName)
	if name == "" {
		name = order.Email
	}
	created, err := dbpkg.CreateInvoice(db, &dbpkg.Invoice{
		OrderID:            order.OrderID,
		CustomerEmail:      order.Email,
		CustomerName:       name,
		CustomerAddress:    order.BillingAddress,
		CustomerPostalCode: order.BillingPostalCode,
		CustomerCity:       order.BillingCity,
		CustomerCountry:    order.BillingCountry,
		CustomerSIRET:      order.BillingSIRET,
		Plan:               order.Plan,
		BillingCycle:       order.BillingCycle,
		Technicians:        order.Technicians,
		AmountHT:           order.Price,
		AmountTVA:          0,
		AmountTTC:          order.Price,
		Status:             "paid",
		Notes:              notes,
	})
	if err != nil {
		return nil, nil, err
	}

	var pdfBytes []byte
	if created.PDFPath != "" && strings.EqualFold(filepath.Ext(created.PDFPath), ".pdf") && isAllowedInvoicePath(cfg, created.PDFPath) {
		if raw, readErr := os.ReadFile(created.PDFPath); readErr == nil && bytes.HasPrefix(raw, []byte("%PDF-")) {
			pdfBytes = raw
		}
	}
	if len(pdfBytes) == 0 {
		pdfPath, generated, generateErr := invoice.GenerateInvoicePDF(cfg.InvoicesDir, created, paymentLabel)
		if generateErr != nil {
			return nil, nil, generateErr
		}
		created.PDFPath = pdfPath
		pdfBytes = generated
		if _, err := db.Exec(`UPDATE invoices SET pdf_path = ? WHERE invoice_number = ?`, pdfPath, created.InvoiceNumber); err != nil {
			return nil, nil, err
		}
	}
	return created, pdfBytes, nil
}

// deliverPendingOrderEmails sends the license and invoice emails once each.
// licenseKey carries the plaintext key for first deliveries; it is empty on
// recovery re-deliveries, in which case the email shows the support-safe hint
// and points to support instead of re-sending a secret (or printing a hash).
func deliverPendingOrderEmails(db *sql.DB, mail *mailer.Mailer, order *dbpkg.Order, lic *dbpkg.License, inv *dbpkg.Invoice, pdfBytes []byte, licenseKey string) error {
	if mail == nil {
		return nil
	}
	status, err := dbpkg.GetOrderEmailStatus(db, order.OrderID)
	if err != nil {
		return err
	}
	if !status.LicenseSent {
		var sendErr error
		if order.OrderKind == "renewal" {
			sendErr = mail.SendRenewalConfirmation(order.Email, order.Plan, lic.LicenseID, lic.ExpiresAt.Format("2006-01-02"), order.Technicians, order.TermsVersion)
		} else {
			displayKey := licenseKey
			if displayKey == "" {
				displayKey = lic.KeyHint + " (clé envoyée lors du premier envoi ; contactez-nous en cas de perte)"
			}
			sendErr = mail.SendLicenseEmail(order.Email, order.Plan, lic.LicenseID, displayKey, lic.ExpiresAt.Format("2006-01-02"), order.Technicians, order.TermsVersion)
		}
		if sendErr != nil {
			return fmt.Errorf("envoi de la confirmation de licence: %w", sendErr)
		}
		if err := dbpkg.MarkOrderEmailSent(db, order.OrderID, "license"); err != nil {
			return err
		}
	}
	if !status.InvoiceSent {
		if inv == nil || len(pdfBytes) == 0 {
			return fmt.Errorf("facture PDF indisponible")
		}
		if err := mail.SendInvoiceEmailWithPDF(order.Email, inv.InvoiceNumber, order.Plan, order.Price, pdfBytes); err != nil {
			return fmt.Errorf("envoi de la facture: %w", err)
		}
		if err := dbpkg.MarkOrderEmailSent(db, order.OrderID, "invoice"); err != nil {
			return err
		}
	}
	return nil
}
