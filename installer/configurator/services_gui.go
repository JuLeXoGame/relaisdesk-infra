package main

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// Couleurs des badges de l'onglet Prestations (mêmes teintes que le site).
var (
	servicesGreen  = color.NRGBA{R: 34, G: 197, B: 94, A: 255}
	servicesOrange = color.NRGBA{R: 245, G: 158, B: 11, A: 255}
	servicesRed    = color.NRGBA{R: 239, G: 68, B: 68, A: 255}
	servicesBlue   = color.NRGBA{R: 56, G: 189, B: 248, A: 255}
	servicesSlate  = color.NRGBA{R: 148, G: 163, B: 184, A: 255}
	servicesMuted  = color.NRGBA{R: 160, G: 174, B: 196, A: 255}
)

// servicesPill dessine un petit badge coloré (texte sur fond teinté).
func servicesPill(text string, c color.NRGBA) fyne.CanvasObject {
	bg := canvas.NewRectangle(color.NRGBA{R: c.R, G: c.G, B: c.B, A: 46})
	bg.CornerRadius = 9
	bg.StrokeColor = color.NRGBA{R: c.R, G: c.G, B: c.B, A: 150}
	bg.StrokeWidth = 1
	txt := canvas.NewText(text, c)
	txt.TextSize = theme.TextSize() - 2
	txt.TextStyle = fyne.TextStyle{Bold: true}
	return container.NewHBox(container.NewStack(bg, container.New(layout.NewCustomPaddedLayout(3, 3, 9, 9), txt)))
}

// servicesStepBadge affiche le numéro d'une étape, ou une coche verte une fois faite.
func servicesStepBadge(n string, done bool) fyne.CanvasObject {
	fill := color.NRGBA{R: 30, G: 58, B: 100, A: 255}
	stroke := color.NRGBA{R: 50, G: 120, B: 200, A: 255}
	label := n
	if done {
		fill = color.NRGBA{R: 22, G: 101, B: 52, A: 255}
		stroke = servicesGreen
		label = "✓"
	}
	circle := canvas.NewCircle(fill)
	circle.StrokeColor = stroke
	circle.StrokeWidth = 1.5
	txt := canvas.NewText(label, color.White)
	txt.TextStyle = fyne.TextStyle{Bold: true}
	txt.Alignment = fyne.TextAlignCenter
	return container.NewGridWrap(fyne.NewSize(28, 28), container.NewStack(circle, container.NewCenter(txt)))
}

// servicesMutedText est une ligne secondaire, plus discrète mais lisible.
func servicesMutedText(text string) fyne.CanvasObject {
	t := canvas.NewText(text, servicesMuted)
	t.TextSize = theme.TextSize() - 1
	return container.New(layout.NewCustomPaddedLayout(0, 2, theme.InnerPadding(), 0), t)
}

// servicesWrapText est un texte normal qui passe à la ligne.
func servicesWrapText(text string) fyne.CanvasObject {
	l := widget.NewLabel(text)
	l.Wrapping = fyne.TextWrapWord
	return l
}

func servicesTitle(text string) *widget.Label {
	return widget.NewLabelWithStyle(text, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
}

// servicesStep construit une étape numérotée : pastille, titre, état, actions.
// Une étape tient sur une ligne : pastille, titre et état à gauche, boutons à droite.
func servicesStep(n, title string, done bool, status string, actions ...fyne.CanvasObject) fyne.CanvasObject {
	text := container.NewVBox(servicesTitle(title), servicesMutedText(status))
	right := container.NewVBox(layout.NewSpacer(), container.NewHBox(actions...), layout.NewSpacer())
	badge := container.NewVBox(layout.NewSpacer(), servicesStepBadge(n, done), layout.NewSpacer())
	body := container.NewBorder(nil, nil, badge, right, text)
	stroke := color.Color(customerCardBorder)
	if done {
		stroke = color.NRGBA{R: 34, G: 197, B: 94, A: 170}
	}
	return createCardBox(body, stroke, color.NRGBA{R: 18, G: 27, B: 46, A: 255})
}

func servicesWorkState(state string) (string, color.NRGBA) {
	switch state {
	case "prepared":
		return T("services_state_prepared"), servicesBlue
	case "open":
		return T("services_state_open"), servicesOrange
	case "finished":
		return T("services_state_finished"), servicesSlate
	case "cancelled":
		return T("services_state_cancelled"), servicesRed
	}
	return state, servicesSlate
}

func servicesSmallButton(label string, icon fyne.Resource, important bool, tapped func()) *widget.Button {
	b := widget.NewButtonWithIcon(label, icon, tapped)
	if important {
		b.Importance = widget.HighImportance
	} else {
		b.Importance = widget.LowImportance
	}
	return b
}

// servicesPanel affiche la mise en route (conditions, Stripe, activation),
// le catalogue de tarifs et les prestations. relaunchSilent (sans écran de
// chargement) sert aux ajouts/suppressions de tarifs ; les autres actions
// gardent le rechargement classique.
func servicesPanel(panelID int, relaunch func(int), relaunchSilent func(int)) fyne.CanvasObject {
	return asyncFetchPanel(panelID, relaunch, func(token string) (fyne.CanvasObject, error) {
		nav, err := getCustomerServiceBilling(token)
		if err != nil {
			return nil, err
		}
		return servicesContent(nav, panelID, relaunch, relaunchSilent), nil
	})
}

// servicesContent construit l'onglet à partir des données déjà chargées.
func servicesContent(nav *customerServiceBilling, panelID int, relaunch func(int), relaunchSilent func(int)) fyne.CanvasObject {
	if !nav.Available {
		return container.NewCenter(widget.NewLabel(T("services_unavailable")))
	}
	accepted := nav.Terms.AcceptedAt > 0
	configurable := nav.Available && nav.ActiveLicense && accepted
	linked := nav.Merchant.AccountID != ""
	onSessionError := func(err error, again func(int)) bool {
		if isCustomerSessionExpired(err) {
			clearCustomerSession()
			again(panelID)
			return true
		}
		return false
	}

	// ── Étape 1 : conditions ──
	var termsActions []fyne.CanvasObject
	termsStatus := TF("services_terms_pending", nav.Terms.Version)
	if accepted {
		termsStatus = TF("services_terms_accepted", formatCustomerDateUnix(nav.Terms.AcceptedAt))
	} else {
		acceptBtn := servicesSmallButton(T("services_terms_accept_btn"), theme.ConfirmIcon(), true, nil)
		acceptBtn.OnTapped = func() {
			acceptBtn.Disable()
			go func() {
				err := acceptCustomerServiceTerms(getCustomerSessionToken(), nav.Terms.Version, nav.Terms.SHA256)
				fyne.Do(func() {
					if err != nil {
						acceptBtn.Enable()
						if !onSessionError(err, relaunch) {
							dialog.ShowError(err, mainWindow)
						}
						return
					}
					relaunch(panelID)
				})
			}()
		}
		termsActions = append(termsActions, acceptBtn)
	}
	if nav.Terms.URL != "" {
		termsURL := nav.Terms.URL
		termsActions = append(termsActions, servicesSmallButton(T("services_terms_read_btn"), theme.DocumentIcon(), false, func() {
			_ = openBrowserCrossPlatform(termsURL)
		}))
	}
	stepTerms := servicesStep("1", T("services_step_terms"), accepted, termsStatus, termsActions...)

	// ── Étape 2 : compte Stripe ──
	stripeStatus := T("services_no_account")
	stripeLabel := T("services_onboard_btn")
	if linked {
		stripeStatus = TF("services_account_line", nav.Merchant.AccountID)
		stripeLabel = T("services_onboard_resume_btn")
	}
	if !configurable && !linked {
		stripeStatus = servicesLockedReason(nav.ActiveLicense)
	}
	onboardBtn := servicesSmallButton(stripeLabel, theme.LoginIcon(), !linked, nil)
	onboardBtn.OnTapped = func() {
		onboardBtn.Disable()
		go func() {
			linkURL, err := startCustomerServiceOnboarding(getCustomerSessionToken())
			fyne.Do(func() {
				onboardBtn.Enable()
				if err != nil {
					if !onSessionError(err, relaunch) {
						showErrorWithLinks(err, mainWindow)
					}
					return
				}
				if linkURL != "" {
					_ = openBrowserCrossPlatform(linkURL)
				}
				relaunch(panelID)
			})
		}()
	}
	if !configurable {
		onboardBtn.Disable()
	}
	stepStripe := servicesStep("2", T("services_step_stripe"), linked, stripeStatus, onboardBtn)

	// ── Étape 3 : activation ──
	enabled := nav.Merchant.Enabled
	enableStatus := T("services_disabled_status")
	enableLabel := T("services_enable_btn")
	if enabled {
		enableStatus = T("services_enabled_status")
		enableLabel = T("services_disable_btn")
	} else if !configurable {
		enableStatus = servicesLockedReason(nav.ActiveLicense)
	}
	toggleBtn := servicesSmallButton(enableLabel, theme.MediaPlayIcon(), !enabled, nil)
	if enabled {
		toggleBtn.SetIcon(theme.MediaPauseIcon())
	}
	toggleBtn.OnTapped = func() {
		toggleBtn.Disable()
		go func() {
			err := setCustomerServiceEnabled(getCustomerSessionToken(), !enabled)
			fyne.Do(func() {
				if err != nil {
					toggleBtn.Enable()
					if !onSessionError(err, relaunch) {
						showErrorWithLinks(err, mainWindow)
					}
					return
				}
				relaunch(panelID)
			})
		}()
	}
	if !enabled && !configurable {
		toggleBtn.Disable()
	}
	stepEnable := servicesStep("3", T("services_step_enable"), enabled, enableStatus, toggleBtn)

	setupCard := createSectionBox(container.NewVBox(
		servicesTitle(T("services_setup_title")),
		stepTerms, stepStripe, stepEnable,
	), customerCardBorder, customerCardFill)

	// ── Catalogue ──
	addRateBtn := servicesSmallButton(T("services_rate_add_btn"), theme.ContentAddIcon(), true, func() {
		openServiceRateDialog(panelID, relaunchSilent)
	})
	if !configurable {
		addRateBtn.Disable()
	}
	// Grille de cartes : autant de colonnes que la largeur le permet.
	var ratesList fyne.CanvasObject = servicesWrapText(T("services_no_rates"))
	rateCards := []fyne.CanvasObject{}
	for _, r := range nav.Rates {
		rate := r
		unit := T("services_rate_prepaid")
		modeColor := servicesBlue
		if rate.Mode == "hourly" {
			unit = T("services_rate_hourly_mode")
			modeColor = servicesOrange
		}
		price := formatEUR(float64(rate.Cents) / 100)
		if rate.Mode == "hourly" {
			price += " " + T("services_rate_hourly")
		}
		timing, timingColor := servicesRateTiming(rate.Mode, rate.PayTiming)
		delBtn := servicesSmallButton(T("services_rate_delete_btn"), theme.DeleteIcon(), false, func() {
			dialog.ShowConfirm(T("services_rate_delete_btn"), TF("services_rate_delete_confirm", rate.Label), func(ok bool) {
				if !ok {
					return
				}
				go func() {
					err := deleteCustomerServiceRate(getCustomerSessionToken(), rate.ID)
					fyne.Do(func() {
						if err != nil {
							if !onSessionError(err, relaunchSilent) {
								dialog.ShowError(err, mainWindow)
							}
							return
						}
						relaunchSilent(panelID)
					})
				}()
			}, mainWindow)
		})
		rateCards = append(rateCards, servicesRateCard(rate.Label, unit, modeColor, timing, timingColor, price, delBtn))
	}
	if len(rateCards) > 0 {
		ratesList = container.NewGridWrap(fyne.NewSize(servicesRateCardWidth, servicesRateCardHeight), rateCards...)
	}
	ratesCard := createSectionBox(container.NewVBox(
		container.NewBorder(nil, nil, servicesTitle(T("services_rates_title")), addRateBtn),
		widget.NewSeparator(),
		ratesList,
	), customerCardBorder, customerCardFill)

	// ── Prestations ──
	workList := container.NewVBox()
	if len(nav.Work) == 0 {
		workList.Add(servicesWrapText(T("services_no_work")))
	}
	for i, w := range nav.Work {
		work := w
		if i > 0 {
			workList.Add(widget.NewSeparator())
		}
		stateText, stateColor := servicesWorkState(work.State)
		badges := container.NewHBox(servicesPill(stateText, stateColor))
		if work.State != "cancelled" {
			payText, payColor := servicesPaymentBadge(work)
			badges.Add(servicesPill(payText, payColor))
		}
		actions := container.NewHBox()
		for _, a := range servicesWorkActions(work, nav.Available) {
			act := a
			switch act.kind {
			case "open":
				actions.Add(servicesSmallButton(T("services_open_link_btn"), theme.ComputerIcon(), true, func() {
					_ = openBrowserCrossPlatform(work.CheckoutURL)
				}))
				actions.Add(servicesSmallButton(T("services_copy_link_btn"), theme.ContentCopyIcon(), false, func() {
					fyneApp.Clipboard().SetContent(work.CheckoutURL)
				}))
			default:
				icon := theme.CancelIcon()
				switch act.action {
				case "checkout":
					icon = theme.MailSendIcon()
				case "finish":
					icon = theme.MediaStopIcon()
				}
				actions.Add(servicesSmallButton(T(act.label), icon, act.action == "checkout", func() {
					serviceWorkAction(work.ID, act.action, panelID, relaunch)
				}))
			}
		}
		left := container.NewVBox(
			container.NewHBox(servicesTitle(work.Label), container.NewCenter(badges)),
			servicesMutedText(formatCustomerDateUnix(work.CreatedAt)),
		)
		right := container.NewVBox(
			container.NewHBox(layout.NewSpacer(), servicesTitle(formatEUR(float64(work.AmountCents)/100))),
			actions,
		)
		workList.Add(container.NewBorder(nil, nil, nil, right, left))
	}
	workCard := createSectionBox(container.NewVBox(
		servicesTitle(T("services_work_title")),
		widget.NewSeparator(),
		workList,
	), customerCardBorder, customerCardFill)

	return container.NewVBox(setupCard, ratesCard, workCard)
}

const (
	servicesRateCardWidth  = 250
	servicesRateCardHeight = 132
)

// servicesRateTiming décrit le moment du paiement d'un tarif.
func servicesRateTiming(mode, payTiming string) (string, color.NRGBA) {
	switch {
	case payTiming == "end":
		return T("services_timing_end"), servicesSlate
	case mode == "hourly":
		return T("services_timing_hold"), servicesGreen
	}
	return T("services_timing_start"), servicesGreen
}

// servicesPaymentBadge résume l'état du paiement d'une prestation.
func servicesPaymentBadge(work customerServiceWork) (string, color.NRGBA) {
	switch {
	case work.Paid:
		return T("services_paid"), servicesGreen
	case work.held() && work.Authorized:
		return TF("services_hold_ok", formatEUR(float64(work.HoldCents)/100)), servicesGreen
	case work.held() && work.State == "finished":
		return T("services_hold_released"), servicesSlate
	case work.held():
		return T("services_hold_pending"), servicesOrange
	case work.PayTiming == "end" && work.State != "finished":
		return T("services_due_end"), servicesBlue
	}
	return T("services_unpaid"), servicesOrange
}

type servicesWorkButton struct{ kind, action, label string }

// servicesWorkActions liste les actions possibles sur une prestation, selon
// son mode, le moment du paiement et l'état de l'empreinte (comme le site).
func servicesWorkActions(work customerServiceWork, available bool) []servicesWorkButton {
	var out []servicesWorkButton
	held := work.held()
	live := work.State == "prepared" || work.State == "open"
	if work.CheckoutURL != "" && !work.Paid && !(held && (work.Authorized || work.State != "prepared")) && work.State != "cancelled" {
		out = append(out, servicesWorkButton{kind: "open"})
	}
	if !work.Paid && available && work.CheckoutURL == "" {
		if work.PayTiming == "start" && work.State == "prepared" && !(held && work.Authorized) {
			label := "services_checkout_btn"
			if held {
				label = "services_hold_checkout_btn"
			}
			out = append(out, servicesWorkButton{action: "checkout", label: label})
		}
		if work.PayTiming != "start" && work.State == "finished" {
			out = append(out, servicesWorkButton{action: "checkout", label: "services_checkout_btn"})
		}
	}
	if !work.Paid && available && held && work.State == "finished" && work.Authorized {
		out = append(out, servicesWorkButton{action: "checkout", label: "services_capture_btn"})
	}
	started := work.PayTiming == "end" || work.Paid
	if held {
		started = work.Authorized
	}
	if live && started {
		out = append(out, servicesWorkButton{action: "finish", label: "services_finish_btn"})
	}
	if live && !work.Paid && (held || work.CheckoutURL == "") {
		label := "services_cancel_btn"
		if held && (work.Authorized || work.CheckoutURL != "") {
			label = "services_release_btn"
		}
		out = append(out, servicesWorkButton{action: "cancel", label: label})
	}
	return out
}

// servicesRateCard est une carte du catalogue : intitulé, mode, moment du
// paiement, prix, suppression.
func servicesRateCard(label, unit string, modeColor color.NRGBA, timing string, timingColor color.NRGBA, price string, delBtn *widget.Button) fyne.CanvasObject {
	name := servicesTitle(label)
	name.Truncation = fyne.TextTruncateEllipsis
	amount := canvas.NewText(price, color.White)
	amount.TextSize = theme.TextSize() + 6
	amount.TextStyle = fyne.TextStyle{Bold: true}
	body := container.NewBorder(
		container.NewVBox(name, container.New(layout.NewCustomPaddedLayout(0, 0, theme.InnerPadding(), 0), container.NewHBox(servicesPill(unit, modeColor), servicesPill(timing, timingColor)))),
		container.NewHBox(layout.NewSpacer(), delBtn),
		nil, nil,
		container.New(layout.NewCustomPaddedLayout(0, 0, theme.InnerPadding(), 0), amount),
	)
	return createCardBox(body, color.NRGBA{R: 50, G: 120, B: 200, A: 150}, color.NRGBA{R: 18, G: 27, B: 46, A: 255})
}

// servicesLockedReason explique pourquoi Stripe et l'activation sont grisés.
func servicesLockedReason(activeLicense bool) string {
	if !activeLicense {
		return T("services_no_license")
	}
	return T("services_step_locked")
}
