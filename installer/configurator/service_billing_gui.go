package main

import (
	"fmt"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"strings"
	"time"
)

var sessionServicesEnabled bool
var serviceWindows = map[fyne.Window]bool{}

func closeServiceBillingUI() {
	if fyneApp == nil {
		return
	}
	fyne.Do(func() {
		for win := range serviceWindows {
			win.Close()
		}
	})
}

func openServiceDialog(kind, target string) {
	token := sessionToken
	auth := sessionNetworkAuthorization
	go func() {
		catalog, err := serviceCatalog(token)
		binary := ""
		if err == nil {
			binary, err = ensureRustDesk()
		}
		if err == nil {
			err = checkServiceEngine(binary)
		}
		fyne.Do(func() {
			if token != sessionToken || auth != sessionNetworkAuthorization {
				return
			}
			if err != nil {
				dialog.ShowError(err, mainWindow)
				return
			}
			if auth == nil {
				dialog.ShowInformation("Prestations", "Reconnectez-vous avant de démarrer une prestation.", mainWindow)
				return
			}
			win := fyneApp.NewWindow("Connexion & Prestation")
			serviceWindows[win] = true
			win.Resize(fyne.NewSize(640, 600))
			var work *ServiceWork
			var bridge *serviceBridge
			busy := false
			closed := false
			summary := widget.NewLabel("Choisissez le tarif convenu avec le client. Aucune saisie bancaire dans RelaisDesk.")
			summary.Wrapping = fyne.TextWrapWord
			message := widget.NewLabel("")
			message.Wrapping = fyne.TextWrapWord
			labels := []string{}
			for _, r := range catalog.Rates {
				labels = append(labels, serviceRateChoice(r))
			}
			rateSelect := widget.NewSelect(labels, nil)
			// Plafond de l'empreinte bancaire, pour un tarif horaire payé au début.
			caps := catalog.CapMinutes
			if len(caps) == 0 {
				caps = []int64{30, 60, 90, 120, 180, 240, 480}
			}
			capLabels := []string{}
			for _, m := range caps {
				capLabels = append(capLabels, serviceDurationLabel(m))
			}
			var updateHold func()
			capSelect := widget.NewSelect(capLabels, func(string) { updateHold() })
			holdInfo := widget.NewLabel("")
			holdInfo.Wrapping = fyne.TextWrapWord
			capBox := container.NewVBox(widget.NewLabel("Durée maximale couverte par l'empreinte bancaire"), capSelect, holdInfo)
			updateHold = func() {
				index := rateSelect.SelectedIndex()
				if index < 0 || !catalog.Rates[index].Held() {
					capBox.Hide()
					return
				}
				capBox.Show()
				if c := capSelect.SelectedIndex(); c >= 0 {
					hold := serviceHoldCents(catalog.Rates[index].Cents, caps[c])
					holdInfo.SetText(fmt.Sprintf("Montant bloqué sur la carte du client : %.2f € maximum. Seul le temps connecté sera débité à la fin ; la prise en main s'arrête automatiquement après %s.", float64(hold)/100, capLabels[c]))
				}
			}
			for i, m := range caps {
				if m == 60 {
					capSelect.SetSelectedIndex(i)
				}
			}
			rateSelect.OnChanged = func(string) { updateHold() }
			agreed := widget.NewCheck("Le client a accepté ce tarif et son mode de calcul", nil)
			password := widget.NewPasswordEntry()
			password.SetPlaceHolder("Mot de passe du poste (facultatif)")
			link := widget.NewEntry()
			link.Disable()
			var controls []*widget.Button
			var pay *widget.Button
			refresh := func() {
				if work != nil {
					summary.SetText(serviceWorkSummary(work))
					link.SetText(work.CheckoutURL)
					pay.SetText(servicePayButtonLabel(work))
				}
				for _, b := range controls {
					if busy {
						b.Disable()
					} else {
						b.Enable()
					}
				}
			}
			run := func(task func() (*ServiceWork, error)) {
				if token != sessionToken || auth != sessionNetworkAuthorization {
					message.SetText("Session terminée : fermez cette fenêtre et reconnectez-vous.")
					return
				}
				if busy {
					return
				}
				busy = true
				refresh()
				message.SetText("Traitement en cours…")
				go func() {
					next, e := task()
					fyne.Do(func() {
						if closed || token != sessionToken || auth != sessionNetworkAuthorization {
							return
						}
						busy = false
						if e != nil {
							message.SetText(e.Error())
						} else {
							if next != nil {
								work = next
							}
							message.SetText("")
						}
						refresh()
					})
				}()
			}
			prepare := widget.NewButton("Préparer la prestation", func() {
				if !catalog.Enabled {
					message.SetText("Nouvelles prestations désactivées.")
					return
				}
				if work != nil {
					message.SetText("Terminez cette prestation avant d'en créer une autre.")
					return
				}
				index := rateSelect.SelectedIndex()
				if index < 0 || !agreed.Checked {
					message.SetText("Sélectionnez un tarif et confirmez l'accord du client.")
					return
				}
				rate := catalog.Rates[index]
				var capMinutes int64
				if rate.Held() {
					c := capSelect.SelectedIndex()
					if c < 0 {
						message.SetText("Choisissez la durée maximale couverte par l'empreinte bancaire.")
						return
					}
					capMinutes = caps[c]
					if serviceHoldCents(rate.Cents, capMinutes) < 50 {
						message.SetText("Durée trop courte pour ce tarif : l'empreinte doit atteindre au moins 0,50 €.")
						return
					}
				}
				run(func() (*ServiceWork, error) {
					return serviceWorkCall(token, "", "", map[string]any{"rate_id": rate.ID, "target_kind": kind, "target_id": target, "client_agreed": true, "cap_minutes": capMinutes})
				})
			})
			reload := widget.NewButton("Actualiser le paiement / la durée", func() {
				if work != nil {
					id := work.ID
					run(func() (*ServiceWork, error) { return serviceWorkCall(token, id, "", nil) })
				}
			})
			pay = widget.NewButton("Créer le lien Stripe", func() {
				if work != nil {
					id := work.ID
					run(func() (*ServiceWork, error) { return serviceWorkCall(token, id, "checkout", map[string]any{}) })
				}
			})
			copy := widget.NewButton("Copier le lien pour le client", func() {
				if work != nil && validServiceCheckout(work.CheckoutURL) {
					win.Clipboard().SetContent(work.CheckoutURL)
					message.SetText("Lien copié. Le client doit l'ouvrir sur son appareil, sans partage d'écran actif.")
				}
			})
			connect := widget.NewButton("Démarrer / reprendre la connexion", func() {
				if work == nil {
					return
				}
				if bridge != nil {
					message.SetText("La connexion est déjà préparée ; utilisez RustDesk pour vous reconnecter.")
					return
				}
				id := work.ID
				pass := strings.TrimSpace(password.Text)
				run(func() (*ServiceWork, error) {
					fresh, e := serviceWorkCall(token, id, "", nil)
					if e != nil {
						return nil, e
					}
					b, e := startServiceBridge(token, auth.TokenFile, fresh)
					if e != nil {
						return nil, e
					}
					e = launchRustDeskSession(binary, fresh.PeerID, pass)
					if e != nil {
						b.stop()
						return nil, e
					}
					fyne.Do(func() {
						if closed || token != sessionToken || auth != sessionNetworkAuthorization {
							go b.stop()
						} else {
							bridge = b
							if fresh.Held() {
								go watchServiceCeiling(token, fresh.ID, b, func(next *ServiceWork) {
									if closed || bridge != b {
										return
									}
									work = next
									refresh()
									if text := serviceCeilingWarning(next); text != "" {
										message.SetText(text)
									}
								})
							}
						}
					})
					return fresh, nil
				})
			})
			finish := widget.NewButton("Fermer la prise en main et terminer", func() {
				if work == nil {
					return
				}
				id := work.ID
				b := bridge
				bridge = nil
				run(func() (*ServiceWork, error) {
					if b != nil {
						b.stop()
						time.Sleep(11 * time.Second)
					}
					return serviceWorkCall(token, id, "finish", map[string]any{})
				})
			})
			cancel := widget.NewButton("Annuler la prestation sans paiement", func() {
				if work == nil || bridge != nil {
					return
				}
				id := work.ID
				run(func() (*ServiceWork, error) { return serviceWorkCall(token, id, "cancel", map[string]any{}) })
			})
			controls = []*widget.Button{prepare, reload, pay, copy, connect, finish, cancel}
			for _, old := range catalog.Work {
				if old.TargetKind == kind && old.TargetID == target && (old.State == "prepared" || old.State == "open" || (old.State == "finished" && !old.Paid && old.AmountCents >= 50)) {
					v := old
					work = &v
					break
				}
			}
			if !catalog.Enabled && work == nil {
				prepare.Disable()
				message.SetText("L'administrateur de votre entreprise doit activer les prestations dans l'espace client.")
			}
			notice := widget.NewLabel("Au début : le forfait doit être payé, ou l'empreinte bancaire validée par le client, avant la connexion. Pour l'horaire, seule la connexion confirmée est débitée à la clôture et la prise en main s'arrête au plafond choisi.\nÀ la fin : le lien de paiement se crée après la clôture ; fermez toutes les prises en main avant de l'envoyer.\nLa facturation et les remboursements de la prestation relèvent de votre entreprise, pas de RelaisDesk.")
			notice.Wrapping = fyne.TextWrapWord
			updateHold()
			win.SetContent(NewPageVScroll(container.NewVBox(summary, rateSelect, capBox, agreed, prepare, password, connect, reload, finish, cancel, pay, link, copy, message, notice)))
			win.SetOnClosed(func() {
				delete(serviceWindows, win)
				closed = true
				if bridge != nil {
					go bridge.stop()
				}
			})
			refresh()
			win.Show()
		})
	}()
}

// serviceRateChoice décrit un tarif dans la liste : prix, mode et moment du paiement.
func serviceRateChoice(r ServiceRate) string {
	unit := "€ — forfait payé avant la connexion"
	switch {
	case r.Mode == "hourly" && r.PayTiming == "end":
		unit = "€/h — paiement à la fin"
	case r.Mode == "hourly":
		unit = "€/h — empreinte bancaire avant la connexion"
	case r.PayTiming == "end":
		unit = "€ — forfait payé à la fin"
	}
	return fmt.Sprintf("%s — %.2f %s", r.Label, float64(r.Cents)/100, unit)
}

var serviceStateLabels = map[string]string{"prepared": "préparée", "open": "en cours", "finished": "clôturée", "cancelled": "annulée"}

// serviceWorkSummary résume la prestation en cours pour le technicien.
func serviceWorkSummary(w *ServiceWork) string {
	mode := "Forfait"
	if w.Mode == "hourly" {
		mode = "Tarif horaire"
	}
	timing := "paiement au début"
	if w.PayTiming == "end" {
		timing = "paiement à la fin"
	} else if w.Held() {
		timing = "empreinte bancaire au début"
	}
	duration := fmt.Sprintf("Temps confirmé : %.2f min", float64(w.ConnectedMS)/60000)
	if w.Held() {
		duration += " sur " + serviceDurationLabel(w.CapMS/60000) + " maximum"
	}
	payment := "non payé"
	switch {
	case w.Paid:
		payment = "payé"
	case w.Held() && w.Authorized:
		payment = fmt.Sprintf("garanti (%.2f € bloqués sur la carte)", float64(w.HoldCents)/100)
	case w.Held() && (w.State == "finished" || w.State == "cancelled"):
		payment = "empreinte libérée, rien débité"
	case w.Held():
		payment = fmt.Sprintf("empreinte de %.2f € en attente du client", float64(w.HoldCents)/100)
	case w.PayTiming == "end" && w.State != "finished" && w.State != "cancelled":
		payment = "à régler à la fin"
	}
	state := serviceStateLabels[w.State]
	if state == "" {
		state = w.State
	}
	return fmt.Sprintf("%s — %s, %s\n%s • Montant : %.2f €\nÉtat : %s • Paiement : %s", w.Label, mode, timing, duration, float64(w.AmountCents)/100, state, payment)
}

func servicePayButtonLabel(w *ServiceWork) string {
	if w.Held() && w.State == "finished" && w.Authorized && !w.Paid {
		return "Débiter le montant"
	}
	if w.Held() {
		return "Créer le lien d'empreinte bancaire"
	}
	return "Créer le lien Stripe"
}

// serviceCeilingWarning prévient quelques minutes avant la coupure au plafond.
func serviceCeilingWarning(w *ServiceWork) string {
	if !w.Held() || !w.Authorized || w.State == "finished" || w.State == "cancelled" {
		return ""
	}
	left := w.CapMS - w.ConnectedMS
	if left <= 0 {
		return serviceConnectRefusal(w).Error()
	}
	if left <= 5*60000 {
		return fmt.Sprintf("Plus que %d min avant le plafond de l'empreinte : la prise en main sera coupée automatiquement à %s.", (left+59999)/60000, serviceDurationLabel(w.CapMS/60000))
	}
	return ""
}

// watchServiceCeiling relit la prestation toutes les 30 secondes tant que la
// prise en main est préparée, pour afficher le temps restant avant le plafond.
func watchServiceCeiling(token, id string, b *serviceBridge, update func(*ServiceWork)) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if b.stopped.Load() {
			return
		}
		next, err := serviceWorkCall(token, id, "", nil)
		if err != nil || b.stopped.Load() {
			continue
		}
		fyne.Do(func() { update(next) })
	}
}
