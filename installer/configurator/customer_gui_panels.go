package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
)

// Version des CGV vente, identique au web (TERMS_VERSION). À aligner si le
// serveur la fait évoluer (mailer.CurrentTermsVersion).
const customerTermsVersion = "2026-09-27"

// asyncFetchPanel charge des données puis construit le contenu, avec gestion
// homogène de l'expiration de session et du réessai.
func asyncFetchPanel(panelID int, relaunch func(int), fetch func(token string) (fyne.CanvasObject, error)) fyne.CanvasObject {
	box := container.NewMax()
	var load func()
	load = func() {
		box.Objects = []fyne.CanvasObject{container.NewCenter(
			widget.NewLabelWithStyle(T("loading_dashboard"), fyne.TextAlignCenter, fyne.TextStyle{Italic: true}),
		)}
		box.Refresh()
		go func() {
			token := getCustomerSessionToken()
			content, err := fetch(token)
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						box.Objects = []fyne.CanvasObject{customerLoginPanel(panelID, relaunch, T("customer_session_expired"))}
						box.Refresh()
						return
					}
					retry := widget.NewButton(T("refresh_btn"), func() { load() })
					box.Objects = []fyne.CanvasObject{container.NewCenter(container.NewVBox(
						widget.NewLabelWithStyle(err.Error(), fyne.TextAlignCenter, fyne.TextStyle{Bold: true}),
						retry,
					))}
					box.Refresh()
					return
				}
				box.Objects = []fyne.CanvasObject{NewPageVScroll(content)}
				box.Refresh()
			})
		}()
	}
	load()
	return box
}

func saveBytesDialog(data []byte, defaultName string) {
	saveDialog := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
		if err != nil || w == nil {
			return
		}
		defer w.Close()
		if _, err := w.Write(data); err != nil {
			dialog.ShowError(err, mainWindow)
			return
		}
		dialog.ShowInformation(T("download_saved_title"), TF("download_saved_msg", w.URI().Name()), mainWindow)
	}, mainWindow)
	saveDialog.SetFileName(defaultName)
	saveDialog.Show()
}

func folderNameMap(folders []customerFolder) map[string]string {
	names := map[string]string{}
	for _, f := range folders {
		names[f.FolderID] = f.Name
	}
	return names
}

func sortedFolderOptions(folders []customerFolder) ([]string, map[string]string) {
	byID := map[string]string{}
	labels := []string{}
	tree := customerFoldersToDeviceFolders(folders)
	for _, f := range folders {
		label := getFolderBreadcrumbPath(f.FolderID, tree) + "  (" + f.FolderID + ")"
		byID[label] = f.FolderID
		labels = append(labels, label)
	}
	sort.Strings(labels)
	return labels, byID
}

// buildTeamMemberRow rend une ligne membre (e-mail, statut, dossiers,
// actions renvoyer/dossiers/révoquer) pour l'explorateur d'équipe.
func buildTeamMemberRow(member customerTeamMember, names map[string]string, folders []customerFolder, panelID int, relaunch func(int)) fyne.CanvasObject {
	folderNames := []string{}
	for _, id := range member.FolderIDs {
		if n, ok := names[id]; ok {
			folderNames = append(folderNames, n)
		} else {
			folderNames = append(folderNames, id)
		}
	}
	foldersLabel := strings.Join(folderNames, ", ")
	if foldersLabel == "" {
		foldersLabel = T("team_all_folders")
	}
	row := container.NewVBox(
		container.NewHBox(
			widget.NewLabelWithStyle(member.Email, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			layout.NewSpacer(),
			widget.NewLabel(member.Status),
		),
		widget.NewLabel(TF("team_member_line", member.LicenseID, foldersLabel)),
	)
	actions := []fyne.CanvasObject{}
	if member.Status != "active" {
		resendBtn := widget.NewButton(T("team_resend_btn"), func() {
			go func() {
				err := resendTeamInvitation(getCustomerSessionToken(), member.MemberID)
				fyne.Do(func() {
					if err != nil {
						if isCustomerSessionExpired(err) {
							clearCustomerSession()
							relaunch(panelID)
							return
						}
						dialog.ShowError(err, mainWindow)
						return
					}
					dialog.ShowInformation(T("team_resend_btn"), T("team_resend_ok"), mainWindow)
				})
			}()
		})
		actions = append(actions, resendBtn)
	}
	foldersBtn := widget.NewButton(T("team_folders_btn"), func() {
		openTeamFoldersDialog(member, panelID, relaunch)
	})
	revokeBtn := widget.NewButton(T("team_revoke_btn"), func() {
		dialog.ShowConfirm(T("team_revoke_btn"), TF("team_revoke_confirm", member.Email), func(ok bool) {
			if !ok {
				return
			}
			go func() {
				err := revokeTeamMember(getCustomerSessionToken(), member.MemberID)
				fyne.Do(func() {
					if err != nil {
						if isCustomerSessionExpired(err) {
							clearCustomerSession()
						}
						dialog.ShowError(err, mainWindow)
						return
					}
					relaunch(panelID)
				})
			}()
		}, mainWindow)
	})
	actions = append(actions, foldersBtn, revokeBtn)
	row.Add(container.NewHBox(actions...))
	return createCardBox(row, customerCardBorder, customerCardFill)
}

// teamPanel reproduit la gestion d'équipe web : invitations, membres,
// dossiers autorisés et équipes rejointes.
func teamPanel(panelID int, relaunch func(int)) fyne.CanvasObject {
	return asyncFetchPanel(panelID, relaunch, func(token string) (fyne.CanvasObject, error) {
		team, err := getCustomerTeam(token)
		if err != nil {
			return nil, err
		}
		folders, err := listCustomerTeamFolders(token, team.Licenses)
		if err != nil {
			return nil, err
		}
		names := folderNameMap(folders)

		licBox := container.NewVBox()
		licOptions := []string{}
		licByLabel := map[string]string{}
		for _, lic := range team.Licenses {
			licBox.Add(widget.NewLabel(TF("team_license_line", lic.LicenseID, lic.Plan, lic.Used, lic.Capacity)))
			if lic.Enabled && lic.Used < lic.Capacity {
				label := fmt.Sprintf("%s (%s)", lic.LicenseID, lic.Plan)
				licOptions = append(licOptions, label)
				licByLabel[label] = lic.LicenseID
			}
		}
		if len(team.Licenses) == 0 {
			licBox.Add(widget.NewLabel(T("team_no_licenses")))
		}
		licCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("team_licenses_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			licBox,
		), customerCardBorder, customerCardFill)

		memberFolders := customerFoldersToDeviceFolders(folders)
		currentMemberFolderID := ""
		memberSearchQuery := ""
		membersBox := container.NewVBox()
		membersScroll := NewSmoothVScroll(membersBox)
		membersScroll.SetMinSize(fyne.NewSize(400, 220))

		memberSearchEntry := widget.NewEntry()
		memberSearchEntry.SetPlaceHolder(T("search_members_placeholder"))

		memberBreadcrumbsBox := container.NewHBox()
		memberTreeBox := container.NewVBox()

		memberCollapsed := map[string]bool{}
		for _, id := range strings.Split(fyneApp.Preferences().StringWithFallback("team_tree_collapsed", ""), ",") {
			if id != "" {
				memberCollapsed[id] = true
			}
		}
		saveMemberCollapsed := func() {
			ids := []string{}
			for id := range memberCollapsed {
				ids = append(ids, id)
			}
			fyneApp.Preferences().SetString("team_tree_collapsed", strings.Join(ids, ","))
		}
		memberCollapseKey := func(folderID string) string {
			if folderID == "" {
				return "ROOT"
			}
			return folderID
		}

		countMembersInTree := func(fID string) int {
			return len(filterMembersByFolder(team.Members, fID, memberFolders))
		}

		var selectMemberFolder func(string)
		var renderMemberTree func()

		filterAndRenderMembers := func() {
			membersBox.Objects = nil
			shown := 0
			for _, m := range filterMembersByFolder(team.Members, currentMemberFolderID, memberFolders) {
				if memberSearchQuery != "" {
					if !strings.Contains(strings.ToLower(m.Email), memberSearchQuery) &&
						!strings.Contains(strings.ToLower(m.LicenseID), memberSearchQuery) &&
						!strings.Contains(strings.ToLower(m.Status), memberSearchQuery) {
						continue
					}
				}
				membersBox.Add(buildTeamMemberRow(m, names, folders, panelID, relaunch))
				shown++
			}
			if shown == 0 {
				membersBox.Add(widget.NewLabel(T("team_no_members")))
			}
			membersBox.Refresh()
			membersScroll.Refresh()
			membersScroll.ScrollToTop()
		}

		memberSearchEntry.OnChanged = func(text string) {
			memberSearchQuery = strings.ToLower(strings.TrimSpace(text))
			filterAndRenderMembers()
		}

		updateMemberBreadcrumbs := func() {
			memberBreadcrumbsBox.Objects = nil

			rootBtn := widget.NewButton(T("breadcrumb_root"), func() {
				selectMemberFolder("")
			})
			if currentMemberFolderID == "" {
				rootBtn.Importance = widget.HighImportance
			} else {
				rootBtn.Importance = widget.MediumImportance
			}
			memberBreadcrumbsBox.Add(rootBtn)

			if currentMemberFolderID != "" {
				ancestors := getFolderAncestors(currentMemberFolderID, memberFolders)
				for i, a := range ancestors {
					sep := widget.NewLabelWithStyle("  ➔  ", fyne.TextAlignCenter, fyne.TextStyle{Bold: true})
					memberBreadcrumbsBox.Add(sep)
					ancID := a.FolderID
					ancName := a.Name
					isCurrent := (i == len(ancestors)-1)
					if isCurrent {
						curBtn := widget.NewButton("📁 "+ancName, nil)
						curBtn.Importance = widget.HighImportance
						curBtn.Disable()
						memberBreadcrumbsBox.Add(curBtn)
					} else {
						crumbBtn := widget.NewButton("📁 "+ancName, func() {
							selectMemberFolder(ancID)
						})
						crumbBtn.Importance = widget.MediumImportance
						memberBreadcrumbsBox.Add(crumbBtn)
					}
				}
			}
			memberBreadcrumbsBox.Refresh()
		}

		addMemberTreeRow := func(id, label string, icon fyne.Resource, depth int, hasChildren bool) {
			row := container.NewHBox()
			if depth > 0 {
				row.Add(widget.NewLabel(strings.Repeat("  ", depth)))
			}
			if hasChildren {
				glyph := "▾"
				if memberCollapsed[memberCollapseKey(id)] {
					glyph = "▸"
				}
				toggleID := id
				toggleBtn := widget.NewButton(glyph, func() {
					key := memberCollapseKey(toggleID)
					if memberCollapsed[key] {
						delete(memberCollapsed, key)
					} else {
						memberCollapsed[key] = true
					}
					saveMemberCollapsed()
					renderMemberTree()
				})
				row.Add(toggleBtn)
			} else {
				row.Add(widget.NewLabel("   "))
			}
			navID := id
			navBtn := widget.NewButtonWithIcon(label, icon, func() {
				selectMemberFolder(navID)
			})
			navBtn.Alignment = widget.ButtonAlignLeading
			if currentMemberFolderID == id {
				navBtn.Importance = widget.HighImportance
			} else {
				navBtn.Importance = widget.MediumImportance
			}
			row.Add(navBtn)
			memberTreeBox.Add(row)
		}

		renderMemberTree = func() {
			memberTreeBox.Objects = nil
			topFolders := getDirectChildFolders("", memberFolders)
			addMemberTreeRow("", fmt.Sprintf("%s (%d)", T("folder_root"), countMembersInTree("")), fleetTreeIcon("root"), 0, len(topFolders) > 0)
			if !memberCollapsed[memberCollapseKey("")] {
				var addLevel func(parentID string, depth int)
				addLevel = func(parentID string, depth int) {
					for _, f := range getDirectChildFolders(parentID, memberFolders) {
						children := getDirectChildFolders(f.FolderID, memberFolders)
						addMemberTreeRow(f.FolderID, fmt.Sprintf("%s (%d)", f.Name, countMembersInTree(f.FolderID)), fleetTreeIcon("folder"), depth, len(children) > 0)
						if len(children) > 0 && !memberCollapsed[memberCollapseKey(f.FolderID)] {
							addLevel(f.FolderID, depth+1)
						}
					}
				}
				addLevel("", 1)
			}
			memberTreeBox.Refresh()
		}

		selectMemberFolder = func(fID string) {
			currentMemberFolderID = fID
			updateMemberBreadcrumbs()
			renderMemberTree()
			filterAndRenderMembers()
		}

		updateMemberBreadcrumbs()
		renderMemberTree()
		filterAndRenderMembers()

		memberBreadcrumbsScroll := NewSmoothHScroll(memberBreadcrumbsBox)
		memberBreadcrumbsScroll.SetMinSize(fyne.NewSize(0, 42))
		memberTreePane := container.NewBorder(
			container.NewVBox(
				widget.NewLabelWithStyle(T("team_tree_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				widget.NewSeparator(),
			),
			nil, nil, nil,
			NewSmoothVScroll(memberTreeBox),
		)
		memberSplit := container.NewHSplit(memberTreePane, membersScroll)
		memberSplit.Offset = 0.3

		membersCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("team_members_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			memberSearchEntry,
			memberBreadcrumbsScroll,
			memberSplit,
		), customerCardBorder, customerCardFill)

		inviteCard := createCardBox(teamInviteForm(licOptions, licByLabel, folders, panelID, relaunch), customerCardBorder, customerCardFill)

		joinedBox := container.NewVBox()
		if len(team.Memberships) == 0 {
			joinedBox.Add(widget.NewLabel(T("team_no_memberships")))
		}
		for _, ms := range team.Memberships {
			joinedBox.Add(createCardBox(
				container.NewVBox(widget.NewLabel(TF("team_membership_line", ms.LicenseID, ms.Status))),
				customerCardBorder, customerCardFill,
			))
		}
		joinedCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("team_joined_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			joinedBox,
		), customerCardBorder, customerCardFill)

		return container.NewVBox(licCard, membersCard, inviteCard, joinedCard), nil
	})
}

func teamInviteForm(licOptions []string, licByLabel map[string]string, folders []customerFolder, panelID int, relaunch func(int)) fyne.CanvasObject {
	form := container.NewVBox(
		widget.NewLabelWithStyle(T("team_invite_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
	)
	if len(licOptions) == 0 {
		form.Add(widget.NewLabel(T("team_invite_no_capacity")))
		return form
	}
	licSelect := widget.NewSelect(licOptions, nil)
	emailEntry := widget.NewEntry()
	emailEntry.SetPlaceHolder(T("email_placeholder"))
	byID := map[string]string{}
	folderCheck := widget.NewCheckGroup(nil, nil)
	licSelect.OnChanged = func(label string) {
		var labels []string
		labels, byID = sortedFolderOptions(teamFoldersForLicense(folders, licByLabel[label]))
		folderCheck.Options = labels
		folderCheck.SetSelected(nil)
		folderCheck.Refresh()
	}
	licSelect.SetSelected(licOptions[0])
	msg := widget.NewLabel("")
	msg.Wrapping = fyne.TextWrapWord
	submit := widget.NewButton(T("team_invite_btn"), func() {
		licenseID := licByLabel[licSelect.Selected]
		email := strings.ToLower(strings.TrimSpace(emailEntry.Text))
		if licenseID == "" || email == "" {
			msg.SetText(T("login_err_empty"))
			return
		}
		selected := []string{}
		for _, label := range folderCheck.Selected {
			selected = append(selected, byID[label])
		}
		msg.SetText(T("login_checking"))
		go func() {
			text, err := inviteTeamMember(getCustomerSessionToken(), licenseID, email, selected)
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					msg.SetText(err.Error())
					return
				}
				msg.SetText(text)
				emailEntry.SetText("")
				relaunch(panelID)
			})
		}()
	})
	submit.Importance = widget.HighImportance
	form.Add(widget.NewLabel(T("team_license_label")))
	form.Add(licSelect)
	form.Add(widget.NewLabel(T("email_label")))
	form.Add(emailEntry)
	form.Add(widget.NewLabel(T("team_folders_label")))
	form.Add(folderCheck)
	form.Add(msg)
	form.Add(submit)
	return form
}

// teamFoldersDialogContent construit le contenu du dialogue « Dossiers »
// (extrait pour test headless : un VScroll sans taille min écrase la liste).
func teamFoldersDialogContent(member customerTeamMember, folders []customerFolder) (fyne.CanvasObject, *widget.CheckGroup, map[string]string) {
	labels, byID := sortedFolderOptions(teamFoldersForLicense(folders, member.LicenseID))
	known := map[string]bool{}
	for _, id := range byID {
		known[id] = true
	}
	// Existing grants must remain visible and checked even when the folder
	// no longer belongs to the current catalog. Never silently revoke them.
	for _, id := range member.FolderIDs {
		if !known[id] {
			label := TF("team_folder_unavailable", id)
			labels = append(labels, label)
			byID[label] = id
			known[id] = true
		}
	}
	check := widget.NewCheckGroup(labels, nil)
	initial := []string{}
	for label, id := range byID {
		for _, have := range member.FolderIDs {
			if have == id {
				initial = append(initial, label)
			}
		}
	}
	check.SetSelected(initial)
	scroll := NewSmoothVScroll(check)
	// Sans taille min, le dialogue se réduit à la MinSize du scroll (32px)
	// et la liste est inutilisable.
	scroll.SetMinSize(fyne.NewSize(460, 240))
	content := container.NewVBox(
		widget.NewLabel(TF("team_folders_dialog_sub", member.Email)),
		scroll,
	)
	return content, check, byID
}

func openTeamFoldersDialog(member customerTeamMember, panelID int, relaunch func(int)) {
	token := getCustomerSessionToken()
	go func() {
		folders, err := listCustomerFolders(token, member.LicenseID)
		fyne.Do(func() {
			if token == "" || token != getCustomerSessionToken() {
				return
			}
			if err != nil {
				if isCustomerSessionExpired(err) {
					clearCustomerSession()
					relaunch(panelID)
					return
				}
				dialog.ShowError(err, mainWindow)
				return
			}
			showTeamFoldersDialog(member, folders, panelID, relaunch)
		})
	}()
}

func showTeamFoldersDialog(member customerTeamMember, folders []customerFolder, panelID int, relaunch func(int)) {
	content, check, byID := teamFoldersDialogContent(member, folders)
	dialog.ShowCustomConfirm(T("team_folders_btn"), T("dialog_save_btn"), T("dialog_cancel_btn"), content, func(ok bool) {
		if !ok {
			return
		}
		selected := []string{}
		for _, label := range check.Selected {
			selected = append(selected, byID[label])
		}
		go func() {
			err := updateTeamMemberFolders(getCustomerSessionToken(), member.MemberID, selected)
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				relaunch(panelID)
			})
		}()
	}, mainWindow)
}

// licensesPanel liste les licences et leur renouvellement.
func licensesPanel(panelID int, relaunch func(int)) fyne.CanvasObject {
	return asyncCustomerPanel(panelID, relaunch, func(dash *customerDashboard) fyne.CanvasObject {
		box := container.NewVBox()
		if len(dash.Licenses) == 0 {
			box.Add(widget.NewLabel(T("licenses_empty")))
			return box
		}
		for _, lic := range dash.Licenses {
			l := lic
			card := container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(l.LicenseID, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(licenseStatusLabel(l.Status)),
				),
				widget.NewLabel(TF("license_detail_line", formatCustomerDateRFC3339(l.CreatedAt), formatCustomerDateRFC3339(l.ExpiresAt), l.MaxConnections)),
			)
			if l.PendingRenewal {
				pending := widget.NewLabel(T("license_pending_renewal"))
				pending.Importance = widget.WarningImportance
				card.Add(pending)
			} else if l.Renewable {
				renewBtn := widget.NewButton(T("license_renew_btn"), func() {
					openRenewDialog(l.LicenseID, panelID, relaunch)
				})
				card.Add(renewBtn)
			}
			box.Add(createCardBox(card, customerCardBorder, customerCardFill))
		}
		return box
	})
}

var renewMethodOptions = []struct {
	value string
	key   string
}{
	{"stripe", "pay_method_stripe"},
	{"bank_transfer", "pay_method_bank"},
	{"crypto_btc", "pay_method_btc"},
	{"crypto_xrp", "pay_method_xrp"},
}

func openRenewDialog(licenseID string, panelID int, relaunch func(int)) {
	labels := []string{}
	byLabel := map[string]string{}
	for _, opt := range renewMethodOptions {
		labels = append(labels, T(opt.key))
		byLabel[T(opt.key)] = opt.value
	}
	methodSelect := widget.NewSelect(labels, nil)
	methodSelect.SetSelected(labels[0])
	termsCheck := widget.NewCheck(TF("renew_terms_label", customerTermsVersion), nil)
	termsLink := widget.NewButton(T("renew_terms_link"), func() {
		_ = openBrowserCrossPlatform("https://relaisdesk.fr/cgv.html")
	})
	immediateCheck := widget.NewCheck(T("renew_immediate_label"), nil)
	msg := widget.NewLabel("")
	msg.Wrapping = fyne.TextWrapWord
	content := container.NewVBox(
		widget.NewLabel(TF("renew_dialog_sub", licenseID)),
		methodSelect, termsCheck, termsLink, immediateCheck, msg,
	)
	dialog.ShowCustomConfirm(T("license_renew_btn"), T("dialog_confirm_btn"), T("dialog_cancel_btn"), content, func(ok bool) {
		if !ok {
			return
		}
		if !termsCheck.Checked {
			dialog.ShowError(fmt.Errorf("%s", T("renew_terms_required")), mainWindow)
			return
		}
		method := byLabel[methodSelect.Selected]
		go func() {
			res, err := renewLicense(getCustomerSessionToken(), licenseID, method, customerTermsVersion, immediateCheck.Checked)
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				switch {
				case res.CheckoutURL != "":
					_ = openBrowserCrossPlatform(res.CheckoutURL)
					dialog.ShowInformation(T("license_renew_btn"), TF("renew_order_created", res.OrderID), mainWindow)
					relaunch(panelID)
				case res.IBAN != "":
					dialog.ShowInformation(T("pay_method_bank"), TF("renew_bank_details",
						res.Beneficiary, res.IBAN, res.BIC, formatEUR(res.Amount), res.Reference), mainWindow)
					relaunch(panelID)
				case res.CryptoAddress != "":
					dialog.ShowInformation(T("renew_crypto_title"), TF("renew_crypto_details",
						res.CryptoAsset, res.CryptoAmount, res.CryptoAddress, res.OrderID), mainWindow)
					relaunch(panelID)
				default:
					dialog.ShowInformation(T("license_renew_btn"), TF("renew_order_created", res.OrderID), mainWindow)
					relaunch(panelID)
				}
			})
		}()
	}, mainWindow)
}

// billingPanel liste commandes, factures (PDF/CII) et abonnements.
func billingPanel(panelID int, relaunch func(int)) fyne.CanvasObject {
	return asyncCustomerPanel(panelID, relaunch, func(dash *customerDashboard) fyne.CanvasObject {
		ordersBox := container.NewVBox()
		if len(dash.Orders) == 0 {
			ordersBox.Add(widget.NewLabel(T("orders_empty")))
		}
		for _, o := range dash.Orders {
			order := o
			ordersBox.Add(createCardBox(container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(order.OrderID, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(order.Status),
				),
				widget.NewLabel(TF("order_detail_line", order.Plan, order.Technicians, formatEUR(order.Price), order.PaymentMethod, formatCustomerDateRFC3339(order.CreatedAt))),
			), customerCardBorder, customerCardFill))
		}
		ordersCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("orders_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			ordersBox,
		), customerCardBorder, customerCardFill)

		invoicesBox := container.NewVBox()
		if len(dash.Invoices) == 0 {
			invoicesBox.Add(widget.NewLabel(T("invoices_empty")))
		}
		for _, inv := range dash.Invoices {
			invoice := inv
			pdfBtn := widget.NewButton(T("invoice_pdf_btn"), func() {
				go func() {
					data, err := downloadInvoicePDF(getCustomerSessionToken(), invoice.InvoiceNumber)
					fyne.Do(func() {
						if err != nil {
							dialog.ShowError(err, mainWindow)
							return
						}
						saveBytesDialog(data, "facture-"+invoice.InvoiceNumber+".pdf")
					})
				}()
			})
			ciiBtn := widget.NewButton(T("invoice_cii_btn"), func() {
				go func() {
					data, err := downloadInvoiceCII(getCustomerSessionToken(), invoice.InvoiceNumber)
					fyne.Do(func() {
						if err != nil {
							dialog.ShowError(err, mainWindow)
							return
						}
						saveBytesDialog(data, "facture-"+invoice.InvoiceNumber+".xml")
					})
				}()
			})
			invoicesBox.Add(createCardBox(container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(invoice.InvoiceNumber, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(invoice.Status),
				),
				widget.NewLabel(TF("invoice_detail_line", formatEUR(invoice.AmountTTC), formatCustomerDateRFC3339(invoice.CreatedAt))),
				container.NewHBox(pdfBtn, ciiBtn),
			), customerCardBorder, customerCardFill))
		}
		invoicesCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("invoices_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			invoicesBox,
		), customerCardBorder, customerCardFill)

		subsBox := container.NewVBox()
		if len(dash.Subscriptions) == 0 {
			subsBox.Add(widget.NewLabel(T("subscriptions_empty")))
		}
		for _, sub := range dash.Subscriptions {
			s := sub
			portalBtn := widget.NewButton(T("billing_portal_btn"), func() {
				go func() {
					portalURL, err := openBillingPortal(getCustomerSessionToken(), s.ID)
					fyne.Do(func() {
						if err != nil {
							if isCustomerSessionExpired(err) {
								clearCustomerSession()
								relaunch(panelID)
								return
							}
							dialog.ShowError(err, mainWindow)
							return
						}
						if _, err := url.ParseRequestURI(portalURL); err != nil || !strings.HasPrefix(portalURL, "https://") {
							dialog.ShowError(fmt.Errorf("%s", T("billing_portal_invalid")), mainWindow)
							return
						}
						_ = openBrowserCrossPlatform(portalURL)
					})
				}()
			})
			subsBox.Add(createCardBox(container.NewVBox(
				widget.NewLabelWithStyle(fmt.Sprintf("%s — %d technicien(s)", s.Plan, s.Technicians), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
				portalBtn,
			), customerCardBorder, customerCardFill))
		}
		subsCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("subscriptions_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			subsBox,
		), customerCardBorder, customerCardFill)

		return container.NewVBox(ordersCard, invoicesCard, subsCard)
	})
}

// historyPanel reproduit l'historique web : création, démarrage, clôture,
// annulation et export CSV.
func historyPanel(panelID int, relaunch func(int)) fyne.CanvasObject {
	return asyncFetchPanel(panelID, relaunch, func(token string) (fyne.CanvasObject, error) {
		dash, err := getCustomerDashboard(token)
		if err != nil {
			return nil, err
		}
		items, err := listCustomerInterventions(token)
		if err != nil {
			return nil, err
		}
		toolbar := container.NewHBox()
		if len(dash.Licenses) > 0 {
			createBtn := widget.NewButton(T("history_create_btn"), func() {
				openInterventionCreateDialog(dash.Licenses, panelID, relaunch)
			})
			toolbar.Add(createBtn)
		}
		exportBtn := widget.NewButton(T("history_export_btn"), func() {
			go func() {
				data, err := exportCustomerInterventionsCSV(getCustomerSessionToken())
				fyne.Do(func() {
					if err != nil {
						if isCustomerSessionExpired(err) {
							clearCustomerSession()
							relaunch(panelID)
							return
						}
						dialog.ShowError(err, mainWindow)
						return
					}
					saveBytesDialog(data, "interventions-relaisdesk.csv")
				})
			}()
		})
		toolbar.Add(exportBtn)

		list := container.NewVBox()
		if len(items) == 0 {
			list.Add(widget.NewLabel(T("history_empty")))
		}
		for _, it := range items {
			item := it
			dates := formatInterventionDates(item)
			row := container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(item.Title, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(item.Status),
				),
				widget.NewLabel(TF("history_item_line", item.InterventionID, item.ClientReference, dates)),
			)
			if item.Summary != "" {
				summary := widget.NewLabel(item.Summary)
				summary.Wrapping = fyne.TextWrapWord
				row.Add(summary)
			}
			actions := []fyne.CanvasObject{}
			switch item.Status {
			case "planned", "client_ready":
				actions = append(actions, historyActionButton(T("history_start_btn"), item, "start", panelID, relaunch))
				actions = append(actions, historyActionButton(T("history_cancel_btn"), item, "cancel", panelID, relaunch))
			case "in_progress":
				completeBtn := widget.NewButton(T("history_complete_btn"), func() {
					openInterventionCompleteDialog(item, panelID, relaunch)
				})
				actions = append(actions, completeBtn)
				actions = append(actions, historyActionButton(T("history_cancel_btn"), item, "cancel", panelID, relaunch))
			}
			if len(actions) > 0 {
				row.Add(container.NewHBox(actions...))
			}
			list.Add(createCardBox(row, customerCardBorder, customerCardFill))
		}
		return container.NewVBox(toolbar, list), nil
	})
}

func formatInterventionDates(item customerInterventionView) string {
	start := "—"
	if item.StartedAt != nil && *item.StartedAt != "" {
		start = formatCustomerDateRFC3339(*item.StartedAt)
	}
	end := "—"
	if item.EndedAt != nil && *item.EndedAt != "" {
		end = formatCustomerDateRFC3339(*item.EndedAt)
	}
	if item.DurationMinutes != nil {
		return TF("history_dates_line", start, end, *item.DurationMinutes)
	}
	return TF("history_dates_line", start, end, 0)
}

func historyActionButton(label string, item customerInterventionView, action string, panelID int, relaunch func(int)) *widget.Button {
	return widget.NewButton(label, func() {
		go func() {
			_, err := runCustomerInterventionAction(getCustomerSessionToken(), item.InterventionID, action, "", "", "")
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				relaunch(panelID)
			})
		}()
	})
}

func openInterventionCreateDialog(licenses []customerLicenseView, panelID int, relaunch func(int)) {
	options := []string{}
	for _, lic := range licenses {
		options = append(options, lic.LicenseID)
	}
	licSelect := widget.NewSelect(options, nil)
	licSelect.SetSelected(options[0])
	refEntry := widget.NewEntry()
	refEntry.SetPlaceHolder(T("history_ref_placeholder"))
	titleEntry := widget.NewEntry()
	titleEntry.SetPlaceHolder(T("history_title_placeholder"))
	content := container.NewVBox(
		widget.NewLabel(T("team_license_label")),
		licSelect,
		widget.NewLabel(T("history_ref_label")),
		refEntry,
		widget.NewLabel(T("history_title_label")),
		titleEntry,
	)
	dialog.ShowCustomConfirm(T("history_create_btn"), T("dialog_confirm_btn"), T("dialog_cancel_btn"), content, func(ok bool) {
		if !ok {
			return
		}
		if strings.TrimSpace(titleEntry.Text) == "" {
			return
		}
		go func() {
			_, err := createCustomerIntervention(getCustomerSessionToken(), licSelect.Selected, strings.TrimSpace(refEntry.Text), strings.TrimSpace(titleEntry.Text))
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				relaunch(panelID)
			})
		}()
	}, mainWindow)
}

func openInterventionCompleteDialog(item customerInterventionView, panelID int, relaunch func(int)) {
	summaryEntry := widget.NewMultiLineEntry()
	summaryEntry.SetPlaceHolder(T("history_summary_placeholder"))
	content := container.NewVBox(
		widget.NewLabel(TF("history_complete_sub", item.Title)),
		summaryEntry,
	)
	dialog.ShowCustomConfirm(T("history_complete_btn"), T("dialog_confirm_btn"), T("dialog_cancel_btn"), content, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			_, err := runCustomerInterventionAction(getCustomerSessionToken(), item.InterventionID, "complete", item.ClientReference, item.Title, strings.TrimSpace(summaryEntry.Text))
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				relaunch(panelID)
			})
		}()
	}, mainWindow)
}

// servicesPanel reproduit les prestations web : marchand Stripe, conditions,
// catalogue et encaissements.
// servicesPanel affiche le catalogue de tarifs et les prestations.
// relaunchSilent (sans écran de chargement) sert aux ajouts/suppressions de
// tarifs ; les autres actions gardent le rechargement classique.
func servicesPanel(panelID int, relaunch func(int), relaunchSilent func(int)) fyne.CanvasObject {
	return asyncFetchPanel(panelID, relaunch, func(token string) (fyne.CanvasObject, error) {
		nav, err := getCustomerServiceBilling(token)
		if err != nil {
			return nil, err
		}
		if !nav.Available {
			return container.NewCenter(widget.NewLabel(T("services_unavailable"))), nil
		}
		merchantRows := container.NewVBox()
		if nav.Merchant.AccountID == "" {
			merchantRows.Add(widget.NewLabel(T("services_no_account")))
			onboardBtn := widget.NewButton(T("services_onboard_btn"), func() {
				go func() {
					linkURL, err := startCustomerServiceOnboarding(getCustomerSessionToken())
					fyne.Do(func() {
						if err != nil {
							if isCustomerSessionExpired(err) {
								clearCustomerSession()
								relaunch(panelID)
								return
							}
							showErrorWithLinks(err, mainWindow)
							return
						}
						if linkURL != "" {
							_ = openBrowserCrossPlatform(linkURL)
						}
						relaunch(panelID)
					})
				}()
			})
			merchantRows.Add(onboardBtn)
		} else {
			merchantRows.Add(widget.NewLabel(TF("services_account_line", nav.Merchant.AccountID)))
			enabledCheck := widget.NewCheck(T("services_enabled_label"), nil)
			enabledCheck.Checked = nav.Merchant.Enabled
			enabledCheck.OnChanged = func(on bool) {
				go func() {
					err := setCustomerServiceEnabled(getCustomerSessionToken(), on)
					fyne.Do(func() {
						if err != nil {
							enabledCheck.SetChecked(!on)
							showErrorWithLinks(err, mainWindow)
						}
					})
				}()
			}
			merchantRows.Add(enabledCheck)
		}
		merchantCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("services_merchant_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			merchantRows,
		), customerCardBorder, customerCardFill)

		termsRows := container.NewVBox()
		if nav.Terms.AcceptedAt > 0 {
			termsRows.Add(widget.NewLabel(TF("services_terms_accepted", formatCustomerDateUnix(nav.Terms.AcceptedAt))))
		} else {
			termsRows.Add(widget.NewLabel(TF("services_terms_pending", nav.Terms.Version)))
			acceptBtn := widget.NewButton(T("services_terms_accept_btn"), func() {
				go func() {
					err := acceptCustomerServiceTerms(getCustomerSessionToken(), nav.Terms.Version, nav.Terms.SHA256)
					fyne.Do(func() {
						if err != nil {
							if isCustomerSessionExpired(err) {
								clearCustomerSession()
								relaunch(panelID)
								return
							}
							dialog.ShowError(err, mainWindow)
							return
						}
						relaunch(panelID)
					})
				}()
			})
			termsRows.Add(acceptBtn)
		}
		if nav.Terms.URL != "" {
			termsURL := nav.Terms.URL
			readBtn := widget.NewButton(T("services_terms_read_btn"), func() {
				_ = openBrowserCrossPlatform(termsURL)
			})
			termsRows.Add(readBtn)
		}
		termsCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("services_terms_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			termsRows,
		), customerCardBorder, customerCardFill)

		ratesBox := container.NewVBox()
		if len(nav.Rates) == 0 {
			ratesBox.Add(widget.NewLabel(T("services_no_rates")))
		}
		for _, r := range nav.Rates {
			rate := r
			unit := T("services_rate_prepaid")
			if rate.Mode == "hourly" {
				unit = T("services_rate_hourly")
			}
			delBtn := widget.NewButton(T("services_rate_delete_btn"), func() {
				dialog.ShowConfirm(T("services_rate_delete_btn"), TF("services_rate_delete_confirm", rate.Label), func(ok bool) {
					if !ok {
						return
					}
					go func() {
						err := deleteCustomerServiceRate(getCustomerSessionToken(), rate.ID)
						fyne.Do(func() {
							if err != nil {
								if isCustomerSessionExpired(err) {
									clearCustomerSession()
									relaunchSilent(panelID)
									return
								}
								dialog.ShowError(err, mainWindow)
								return
							}
							relaunchSilent(panelID)
						})
					}()
				}, mainWindow)
			})
			ratesBox.Add(createCardBox(container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(rate.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(formatEUR(float64(rate.Cents)/100)+" "+unit),
				),
				delBtn,
			), customerCardBorder, customerCardFill))
		}
		addRateBtn := widget.NewButton(T("services_rate_add_btn"), func() {
			openServiceRateDialog(panelID, relaunchSilent)
		})
		ratesBox.Add(addRateBtn)
		ratesCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("services_rates_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			ratesBox,
		), customerCardBorder, customerCardFill)

		workBox := container.NewVBox()
		if len(nav.Work) == 0 {
			workBox.Add(widget.NewLabel(T("services_no_work")))
		}
		for _, w := range nav.Work {
			work := w
			paidLabel := T("services_unpaid")
			if work.Paid {
				paidLabel = T("services_paid")
			}
			row := container.NewVBox(
				container.NewHBox(
					widget.NewLabelWithStyle(work.Label, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
					layout.NewSpacer(),
					widget.NewLabel(work.State+" — "+paidLabel),
				),
				widget.NewLabel(TF("services_work_line", formatEUR(float64(work.AmountCents)/100), formatCustomerDateUnix(work.CreatedAt))),
			)
			actions := []fyne.CanvasObject{}
			canCheckout := !work.Paid && nav.Available && ((work.Mode == "prepaid" && work.State == "prepared") || (work.Mode == "hourly" && work.State == "finished"))
			if work.CheckoutURL != "" {
				link := work.CheckoutURL
				openBtn := widget.NewButton(T("services_open_link_btn"), func() {
					_ = openBrowserCrossPlatform(link)
				})
				copyBtn := widget.NewButton(T("services_copy_link_btn"), func() {
					fyneApp.Clipboard().SetContent(link)
				})
				actions = append(actions, openBtn, copyBtn)
			} else if canCheckout {
				checkoutBtn := widget.NewButton(T("services_checkout_btn"), func() {
					serviceWorkAction(work.ID, "checkout", panelID, relaunch)
				})
				actions = append(actions, checkoutBtn)
			}
			if !work.Paid && work.CheckoutURL == "" && work.State != "cancelled" {
				if work.Mode == "hourly" && work.State != "finished" {
					finishBtn := widget.NewButton(T("services_finish_btn"), func() {
						serviceWorkAction(work.ID, "finish", panelID, relaunch)
					})
					cancelBtn := widget.NewButton(T("services_cancel_btn"), func() {
						serviceWorkAction(work.ID, "cancel", panelID, relaunch)
					})
					actions = append(actions, finishBtn, cancelBtn)
				} else if work.State == "prepared" {
					cancelBtn := widget.NewButton(T("services_cancel_btn"), func() {
						serviceWorkAction(work.ID, "cancel", panelID, relaunch)
					})
					actions = append(actions, cancelBtn)
				}
			}
			if len(actions) > 0 {
				row.Add(container.NewHBox(actions...))
			}
			workBox.Add(createCardBox(row, customerCardBorder, customerCardFill))
		}
		workCard := createCardBox(container.NewVBox(
			widget.NewLabelWithStyle(T("services_work_title"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
			workBox,
		), customerCardBorder, customerCardFill)

		return container.NewVBox(merchantCard, termsCard, ratesCard, workCard), nil
	})
}

func serviceWorkAction(workID, action string, panelID int, relaunch func(int)) {
	go func() {
		_, err := runCustomerServiceWork(getCustomerSessionToken(), workID, action)
		fyne.Do(func() {
			if err != nil {
				if isCustomerSessionExpired(err) {
					clearCustomerSession()
					relaunch(panelID)
					return
				}
				dialog.ShowError(err, mainWindow)
				return
			}
			relaunch(panelID)
		})
	}()
}

func openServiceRateDialog(panelID int, relaunch func(int)) {
	labelEntry := widget.NewEntry()
	labelEntry.SetPlaceHolder(T("services_rate_label_placeholder"))
	modeSelect := widget.NewSelect([]string{T("services_rate_prepaid"), T("services_rate_hourly")}, nil)
	modeSelect.SetSelected(T("services_rate_prepaid"))
	amountEntry := widget.NewEntry()
	amountEntry.SetPlaceHolder("25.00")
	content := container.NewVBox(
		widget.NewLabel(T("services_rate_label_label")),
		labelEntry,
		widget.NewLabel(T("services_rate_mode_label")),
		modeSelect,
		widget.NewLabel(T("services_rate_amount_label")),
		amountEntry,
	)
	dialog.ShowCustomConfirm(T("services_rate_add_btn"), T("dialog_confirm_btn"), T("dialog_cancel_btn"), content, func(ok bool) {
		if !ok {
			return
		}
		label := strings.TrimSpace(labelEntry.Text)
		if label == "" {
			return
		}
		mode := "prepaid"
		if modeSelect.Selected == T("services_rate_hourly") {
			mode = "hourly"
		}
		var euros float64
		if _, err := fmt.Sscanf(strings.ReplaceAll(strings.TrimSpace(amountEntry.Text), ",", "."), "%f", &euros); err != nil || euros <= 0 {
			dialog.ShowError(fmt.Errorf("%s", T("services_rate_amount_invalid")), mainWindow)
			return
		}
		go func() {
			_, err := createCustomerServiceRate(getCustomerSessionToken(), label, mode, int64(euros*100+0.5))
			fyne.Do(func() {
				if err != nil {
					if isCustomerSessionExpired(err) {
						clearCustomerSession()
						relaunch(panelID)
						return
					}
					dialog.ShowError(err, mainWindow)
					return
				}
				relaunch(panelID)
			})
		}()
	}, mainWindow)
}
