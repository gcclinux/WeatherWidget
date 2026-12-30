//go:build linux

package uitk

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"

	"weatherwidget/assets"
	"weatherwidget/internal/config"
	"weatherwidget/internal/geolocation"
	"weatherwidget/internal/qrcode"
	"weatherwidget/internal/weather/remoteapi"
)

// ewwAPIKeyLen is the expected length of an EasyWeatherWidget API key (UUID v4).
const ewwAPIKeyLen = 36

// generateClientReferenceID creates a random UUID v4 string (e.g. "f169fecc-de0c-4de1-b8c8-4ec3701b671c")
// to be used as a unique client_reference_id for Stripe payment links.
func generateClientReferenceID() string {
	var uuid [16]byte
	_, _ = rand.Read(uuid[:])
	uuid[6] = (uuid[6] & 0x0f) | 0x40
	uuid[8] = (uuid[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16])
}

func openURL(urlStr string) {
	_ = exec.Command("xdg-open", urlStr).Start()
}

// showSettingsDialog opens the GTK settings dialog for WeatherWidget.
// Not transient for the main window (which is a positioned desktop widget).
func showSettingsDialog(m *manager) {
	dlg, err := gtk.DialogNew()
	if err != nil {
		return
	}
	dlg.SetTitle(m.t("settings.title"))
	// Don't set transient-for — the main window is a positioned desktop widget
	// and making the dialog transient causes them to move together.
	dlg.SetModal(false)
	// Default size is a starting point only; each tab's content is wrapped in a
	// scrolled window (see appendScrolledPage below) so the dialog's minimum
	// height stays small and the user can freely drag it smaller to fit shorter
	// screens. The action buttons (Save/Cancel) therefore always stay visible.
	dlg.SetDefaultSize(600, 800)
	dlg.SetResizable(true)
	dlg.SetPosition(gtk.WIN_POS_CENTER)

	box, _ := dlg.GetContentArea()
	box.SetSpacing(8)
	box.SetMarginTop(12)
	box.SetMarginBottom(4)
	box.SetMarginStart(12)
	box.SetMarginEnd(12)

	// ── Notebook (tabs) ───────────────────────────────────────────────────
	nb, _ := gtk.NotebookNew()

	// appendScrolledPage wraps a tab's content in a vertically-scrolling window
	// before adding it to the notebook. This keeps the notebook's (and thus the
	// dialog's) minimum height small so the window can be dragged shorter than
	// the tallest tab's natural height; overflow scrolls instead of forcing the
	// whole dialog taller than the screen.
	appendScrolledPage := func(content gtk.IWidget, label *gtk.Label) {
		sc, _ := gtk.ScrolledWindowNew(nil, nil)
		sc.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
		// Propagate natural width so tabs aren't horizontally clipped, and allow
		// the content to request its natural height (the scrolled window still
		// permits shrinking below it).
		sc.SetPropagateNaturalWidth(true)
		sc.Add(content)
		nb.AppendPage(sc, label)
	}

	var getCities func() []config.CityConfig
	var unlockLocations func()
	var unlockPollution func()

	// --- API / Provider tab ---
	providerBox, triggerProFromBanner, selectFreeFromBanner := buildProviderTab(m, dlg, func() []config.CityConfig {
		if getCities != nil {
			return getCities()
		}
		if len(m.cfg.Cities) > 0 {
			return m.cfg.Cities
		}
		return config.DefaultCities()
	}, func() {
		if unlockLocations != nil {
			unlockLocations()
		}
		// Air Quality & Pollution is Pro-only; unlockPollution no-ops when the
		// newly saved config isn't Pro, so it's safe to always call here.
		if unlockPollution != nil {
			unlockPollution()
		}
	})
	providerLabel, _ := gtk.LabelNew(m.t("settings.tab.provider"))
	// Tab order mirrors the Windows UI: Locations, Display, Data Settings,
	// Ticker Settings, Data Provider, Language, About. The provider page is
	// appended after the ticker tab below.
	const (
		pageLocations = 0
		pageProvider  = 4
	)

	// --- Locations tab ---
	cities := make([]config.CityConfig, len(m.cfg.Cities))
	copy(cities, m.cfg.Cities)
	if len(cities) == 0 {
		cities = config.DefaultCities()
	}
	var locationsBox *gtk.Box
	locationsBox, getCities, unlockLocations = buildLocationsTab(m, dlg, cities, func() {
		nb.SetCurrentPage(pageProvider)
	}, func() {
		triggerProFromBanner()
		nb.SetCurrentPage(pageProvider)
	}, func() {
		selectFreeFromBanner()
		nb.SetCurrentPage(pageProvider)
	})
	locationsLabel, _ := gtk.LabelNew(m.t("settings.tab.locations"))
	appendScrolledPage(locationsBox, locationsLabel)

	// --- Appearance tab ---
	var refreshGridMetrics func()
	var refreshTickerState func()
	appearanceBox, opacityScale, noBgCheck, iconThemeCombo, getViewMode, getFontSizes, applyPlacement, getTimeDateFormat := buildAppearanceTab(m, func() {
		if refreshGridMetrics != nil {
			refreshGridMetrics()
		}
		if refreshTickerState != nil {
			refreshTickerState()
		}
	})
	appearanceLabel, _ := gtk.LabelNew(m.t("settings.tab.appearance"))
	appendScrolledPage(appearanceBox, appearanceLabel)

	// --- Data Settings tab ---
	widgetBox, getDisplayFields, getPollutionFields, getTempUnit, getWindUnit, unlockPollutionFn := buildWidgetTab(m, getViewMode, func(refresh func()) {
		refreshGridMetrics = refresh
	})
	widgetLabel, _ := gtk.LabelNew(m.t("settings.tab.widget"))
	appendScrolledPage(widgetBox, widgetLabel)

	// --- Ticker Settings tab ---
	tickerBox, applyTickerFields, unlockTickerFn := buildTickerTab(m, getViewMode)
	refreshTickerState = unlockTickerFn
	unlockPollution = func() {
		unlockPollutionFn()
		unlockTickerFn()
	}
	tickerLabel, _ := gtk.LabelNew(m.t("settings.tab.ticker"))
	appendScrolledPage(tickerBox, tickerLabel)

	// --- Data Provider tab ---
	appendScrolledPage(providerBox, providerLabel)

	// --- Language tab ---
	selectedLocale := m.cfg.Locale
	if selectedLocale == "" {
		selectedLocale = "en-GB"
	}
	langBox, getLocale := buildLanguageTab(m, selectedLocale)
	langLabel, _ := gtk.LabelNew(m.t("settings.tab.language"))
	appendScrolledPage(langBox, langLabel)

	// --- About tab ---
	aboutBox, getTelemetryOptOut := buildAboutTab(m)
	aboutLabel, _ := gtk.LabelNew(m.t("settings.tab.about"))
	appendScrolledPage(aboutBox, aboutLabel)

	box.PackStart(nb, true, true, 0)

	// If no API is configured, open on "Data Provider"; otherwise on "Locations".
	if m.cfg.HasLicense() {
		nb.SetCurrentPage(pageLocations)
	} else {
		nb.SetCurrentPage(pageProvider)
	}

	// ── Action buttons ────────────────────────────────────────────────────
	dlg.AddButton(m.t("settings.save"), gtk.RESPONSE_OK)
	dlg.AddButton(m.t("settings.cancel"), gtk.RESPONSE_CANCEL)

	dlg.ShowAll()

	// Snapshot font sizes so Cancel can revert any live-preview changes.
	origCityTime := m.fontSizeCityTime
	origTempIcon := m.fontSizeTempIcon
	origConditions := m.fontSizeConditions

	// saving is set to true while onSettingsSave (and any rebuildPanels it
	// triggers) is running. This prevents a WM delete-event that can fire as a
	// side-effect of the main window being destroyed/recreated from being
	// misinterpreted as the user closing the settings dialog.
	saving := false

	// closeDialog performs a clean close: reverts font-size previews and
	// destroys the dialog. Only called when the user explicitly cancels.
	closeDialog := func() {
		m.SetFontSizes(origCityTime, origTempIcon, origConditions)
		dlg.Destroy()
	}

	// Use a signal-based response handler so Save keeps the dialog open.
	// Only Cancel (or the window X button) dismisses it.
	dlg.Connect("response", func(_ *gtk.Dialog, resp gtk.ResponseType) {
		if resp == gtk.ResponseType(gtk.RESPONSE_OK) {
			// Save: apply settings and keep the dialog open.
			opacity := int(opacityScale.GetValue())
			opacity = snapOpacity(opacity)
			noBackground := noBgCheck.GetActive()

			newCfg := *m.cfg
			newCfg.Opacity = opacity
			newCfg.NoBackground = noBackground
			// Window decorations are always hidden; persist the flag for consistency.
			newCfg.NoBorder = true
			newCfg.Cities = getCities() // collect current city list from the locations tab
			if len(newCfg.Cities) == 0 {
				newCfg.Cities = config.DefaultCities()
			}
			newCfg.Locale = getLocale()                                      // collect selected language
			newCfg.DisplayFields = getDisplayFields()                        // collect panel visibility
			newCfg.PollutionFields = applyTickerFields(getPollutionFields()) // collect pollution + ticker settings
			newCfg.TemperatureUnit = getTempUnit()                           // collect temperature unit
			newCfg.WindSpeedUnit = getWindUnit()                             // collect wind speed unit
			newCfg.IconTheme = config.NormalizeIconTheme(config.IconTheme(iconThemeCombo.GetActiveID()))
			newCfg.ViewMode = config.NormalizeViewMode(getViewMode()) // collect selected view mode
			newCfg.TimeFormat, newCfg.DateFormat = getTimeDateFormat()
			newCfg.TelemetryOptOut = getTelemetryOptOut()
			applyPlacement(&newCfg)

			fs := getFontSizes()
			newCfg.FontSizeCityTime = fs.cityTime
			newCfg.FontSizeTempIcon = fs.tempIcon
			newCfg.FontSizeConditions = fs.conditions

			// Apply live before saving so the user sees the change immediately.
			m.SetOpacity(opacity)
			m.SetNoBackground(noBackground)

			// Guard against spurious delete-events that can fire while the
			// main window is being destroyed and recreated by rebuildPanels.
			saving = true
			_ = m.onSettingsSave(&newCfg)
			saving = false

			if newCfg.HasLicense() && unlockLocations != nil {
				unlockLocations()
			}
			// Unlock the Pro-only Air Quality & Pollution controls live if the
			// saved config is now Pro (no-op otherwise), so the section leaves
			// read-only mode without reopening Settings.
			if unlockPollution != nil {
				unlockPollution()
			}

			// After a successful save the font sizes are now committed; update
			// the snapshot so Cancel can only revert post-save live changes.
			origCityTime = m.fontSizeCityTime
			origTempIcon = m.fontSizeTempIcon
			origConditions = m.fontSizeConditions

			// Dialog stays open — do NOT call dlg.Destroy() here.
			return
		}

		// Cancel or window X button: revert previews and close.
		closeDialog()
	})

	// Intercept the WM delete-event (window X button / Alt+F4).
	// Return true to suppress the default destroy so we handle it ourselves.
	// Ignore the event entirely if it fires while a save is in progress —
	// rebuildPanels destroys/recreates the main window which can generate
	// spurious delete-events on unrelated windows.
	dlg.Connect("delete-event", func(_ *gtk.Dialog) bool {
		if saving {
			return true // suppress — this is a side-effect, not a user action
		}
		closeDialog()
		return true // we called Destroy() ourselves above
	})
}

// snapOpacity rounds to the nearest supported value: 25, 50, 75, or 100.
func snapOpacity(v int) int {
	switch {
	case v <= 37:
		return 25
	case v <= 62:
		return 50
	case v <= 87:
		return 75
	default:
		return 100
	}
}

// buildProviderTab creates the API / Provider settings tab.
func buildProviderTab(m *manager, parent *gtk.Dialog, getCities func() []config.CityConfig, onSaved func()) (*gtk.Box, func(), func()) {
	vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	vbox.SetMarginTop(8)
	vbox.SetMarginBottom(8)
	vbox.SetMarginStart(4)
	vbox.SetMarginEnd(4)

	// Provider selector.
	providerLabel, _ := gtk.LabelNew(m.t("settings.provider.label") + ":")
	providerLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(providerLabel, false, false, 0)

	providerCombo, _ := gtk.ComboBoxTextNew()
	providerCombo.AppendText("WeatherGateway (Pro)")
	providerCombo.AppendText("OpenWeatherMap (Free)")
	providerCombo.AppendText("Demo Mode")
	selectedProvider := 0
	if m.cfg.APIConfig != nil && m.cfg.APIConfig.Provider == "openweathermap" {
		selectedProvider = 1
	} else if m.cfg.APIConfig != nil && strings.EqualFold(strings.TrimSpace(m.cfg.APIConfig.APIKey), "free") {
		selectedProvider = 2
	}
	providerCombo.SetActive(selectedProvider)

	getApiBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.provider.getFreeApi"))

	providerRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	providerRow.PackStart(providerCombo, true, true, 0)
	providerRow.PackStart(getApiBtn, false, false, 0)
	vbox.PackStart(providerRow, false, false, 0)

	// API key entry + Check Connection button.
	apiKeyLabel, _ := gtk.LabelNew(m.t("settings.provider.apiKeyLabel") + ":")
	apiKeyLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(apiKeyLabel, false, false, 0)

	apiKeyRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	apiKeyEntry, _ := gtk.EntryNew()
	apiKeyEntry.SetPlaceholderText(m.t("settings.provider.apiKeyPlaceholder"))
	apiKeyEntry.SetVisibility(false)
	if m.cfg.APIConfig != nil {
		apiKeyEntry.SetText(m.cfg.APIConfig.APIKey)
	}
	apiKeyEntry.SetSensitive(selectedProvider != 2)
	providerCombo.Connect("changed", func() {
		if providerCombo.GetActive() == 2 {
			apiKeyEntry.SetText("free")
			apiKeyEntry.SetSensitive(false)
		} else {
			apiKeyEntry.SetSensitive(true)
		}
	})
	apiKeyRow.PackStart(apiKeyEntry, true, true, 0)

	toggleKeyBtn, _ := gtk.ButtonNewFromIconName("view-reveal-symbolic", gtk.ICON_SIZE_BUTTON)
	toggleKeyBtn.SetTooltipText("Show API Key")
	apiKeyRow.PackStart(toggleKeyBtn, false, false, 0)

	checkConnBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.provider.checkConnection"))
	apiKeyRow.PackStart(checkConnBtn, false, false, 0)
	vbox.PackStart(apiKeyRow, false, false, 0)

	checkConnBtn.Connect("clicked", func() {
		provIdx := providerCombo.GetActive()
		providerValue := "easyweatherwidget"
		providerName := "WeatherGateway"
		if provIdx == 1 {
			providerValue = "openweathermap"
			providerName = "OpenWeatherMap"
		}
		apiKey, _ := apiKeyEntry.GetText()
		apiKey = strings.TrimSpace(apiKey)
		if apiKey == "" {
			showErrorDialog(parent, m.t("settings.provider.apiKeyEmpty"))
			return
		}

		checkConnBtn.SetSensitive(false)
		checkConnBtn.SetLabel(m.t("settings.provider.checkingConnection"))

		go func() {
			adapter := remoteapi.NewRemoteAPIAdapter(providerValue, apiKey)
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			err := adapter.TestConnection(ctx)

			runOnUI(func() {
				checkConnBtn.SetSensitive(true)
				checkConnBtn.SetLabel(m.t("settings.provider.checkConnection"))
				if err != nil {
					showErrorDialog(parent, fmt.Sprintf(m.t("settings.provider.connectionFailedMsg"), providerName, err))
				} else {
					showInfoDialog(parent, fmt.Sprintf(m.t("settings.provider.connectionSuccessMsg"), providerName))
				}
			})
		}()
	})

	// Activation card row — shown when a Pro API key is active or just generated.
	// Left side: API key activation card. Right side: Android import QR code.
	activationRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 10)

	activationFrame, _ := gtk.FrameNew("")
	activationBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	activationBox.SetMarginTop(6)
	activationBox.SetMarginBottom(6)
	activationBox.SetMarginStart(6)
	activationBox.SetMarginEnd(6)

	activationKeyLabel, _ := gtk.LabelNew("")
	activationKeyLabel.SetHAlign(gtk.ALIGN_START)

	activationMsgLabel, _ := gtk.LabelNew("")
	activationMsgLabel.SetHAlign(gtk.ALIGN_START)
	activationMsgLabel.SetLineWrap(true)

	activationBox.PackStart(activationKeyLabel, false, false, 0)
	activationBox.PackStart(activationMsgLabel, false, false, 0)
	activationFrame.Add(activationBox)

	qrFrame, _ := gtk.FrameNew("")
	qrFrame.SetTooltipText("Scan with the Android app to import locale, cities, and API key.")
	qrBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	qrBox.SetMarginTop(6)
	qrBox.SetMarginBottom(6)
	qrBox.SetMarginStart(6)
	qrBox.SetMarginEnd(6)

	qrImage, _ := gtk.ImageNew()
	qrImage.SetSizeRequest(108, 108)
	qrCaption, _ := gtk.LabelNew("Scan to import")
	qrCaption.SetHAlign(gtk.ALIGN_CENTER)

	qrBox.PackStart(qrImage, false, false, 0)
	qrBox.PackStart(qrCaption, false, false, 0)
	qrFrame.Add(qrBox)

	activationRow.PackStart(activationFrame, true, true, 0)
	activationRow.PackStart(qrFrame, false, false, 0)

	activationKey := ""
	activationShown := false
	updateQRCode := func() {
		key := strings.TrimSpace(activationKey)
		if key == "" {
			qrImage.Clear()
			return
		}
		pngBytes, err := qrcode.GeneratePNG(m.cfg.Locale, m.cfg.Cities, key, 116)
		if err != nil {
			log.Printf("settings: generate import qr code: %v", err)
			return
		}
		loader, err := gdk.PixbufLoaderNew()
		if err != nil {
			return
		}
		if _, err := loader.Write(pngBytes); err != nil {
			_ = loader.Close()
			return
		}
		if err := loader.Close(); err != nil {
			return
		}
		if pb, err := loader.GetPixbuf(); err == nil && pb != nil {
			qrImage.SetFromPixbuf(pb)
		}
	}
	updateActivationKey := func() {
		key := activationKey
		if !apiKeyEntry.GetVisibility() {
			key = strings.Map(func(char rune) rune {
				if char == '-' {
					return char
				}
				return '•'
			}, key)
		}
		activationKeyLabel.SetMarkup(fmt.Sprintf("<tt>%s</tt>", glib.MarkupEscapeText(key)))
		if activationShown {
			updateQRCode()
		}
	}
	toggleKeyBtn.Connect("clicked", func() {
		visible := !apiKeyEntry.GetVisibility()
		apiKeyEntry.SetVisibility(visible)
		icon, tooltip := "view-reveal-symbolic", "Show API Key"
		if visible {
			icon, tooltip = "view-conceal-symbolic", "Hide API Key"
		}
		image, _ := gtk.ImageNewFromIconName(icon, gtk.ICON_SIZE_BUTTON)
		toggleKeyBtn.SetImage(image)
		toggleKeyBtn.SetTooltipText(tooltip)
		updateActivationKey()
	})
	apiKeyEntry.Connect("changed", func() {
		if activationShown {
			activationKey, _ = apiKeyEntry.GetText()
			updateActivationKey()
		}
	})

	showActivationCard := func(key string) {
		activationFrame.SetLabel(m.t("settings.provider.apiKeyActivation.title"))
		activationKey = key
		activationShown = true
		updateActivationKey()
		activationMsgLabel.SetText(m.t("settings.provider.apiKeyActivation.message"))
		activationRow.ShowAll()
	}

	activationRow.Hide()

	if m.cfg.APIConfig != nil && m.cfg.APIConfig.Provider == "easyweatherwidget" && len(m.cfg.APIConfig.APIKey) == ewwAPIKeyLen {
		showActivationCard(m.cfg.APIConfig.APIKey)
	}

	updateGetApiBtn := func() {
		provIdx := providerCombo.GetActive()
		if provIdx == 0 { // WeatherGateway (Pro)
			getApiBtn.SetLabel(m.t("settings.provider.getProApi"))
		} else { // OpenWeatherMap (Free)
			getApiBtn.SetLabel(m.t("settings.provider.getFreeApi"))
		}
	}
	updateGetApiBtn()

	providerCombo.Connect("changed", func() {
		updateGetApiBtn()
	})

	handleGetProAPI := func() {
		apiKey, _ := apiKeyEntry.GetText()
		currentKey := strings.TrimSpace(apiKey)

		clientRef := currentKey
		if len(currentKey) != ewwAPIKeyLen {
			clientRef = generateClientReferenceID()

			if m.cfg.APIConfig == nil {
				m.cfg.APIConfig = &config.APIConfig{}
			}
			m.cfg.APIConfig.Provider = "easyweatherwidget"
			m.cfg.APIConfig.APIKey = clientRef

			apiKeyEntry.SetText(clientRef)
		}

		showActivationCard(clientRef)

		openURL("https://buy.stripe.com/bJe3cvaJOa650fQ8cPdZ603?client_reference_id=" + clientRef)
	}

	getApiBtn.Connect("clicked", func() {
		provIdx := providerCombo.GetActive()
		if provIdx == 0 { // WeatherGateway (Pro)
			handleGetProAPI()
		} else {
			openURL("https://openweathermap.org/")
		}
	})

	// Refresh interval.
	intervalLabel, _ := gtk.LabelNew(m.t("settings.interval.title") + ":")
	intervalLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(intervalLabel, false, false, 0)

	intervalEntry, _ := gtk.EntryNew()
	intervalEntry.SetText(strconv.Itoa(m.cfg.RefreshInterval))
	vbox.PackStart(intervalEntry, false, false, 0)

	noteLabel, _ := gtk.LabelNew(m.t("settings.provider.note"))
	noteLabel.SetHAlign(gtk.ALIGN_START)
	noteLabel.SetLineWrap(true)
	vbox.PackStart(noteLabel, false, false, 0)

	vbox.PackStart(activationRow, false, false, 0)

	// Pro features note banner.
	providerProBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	providerProBoxSc, _ := providerProBox.GetStyleContext()
	providerProNoteCSS, _ := gtk.CssProviderNew()
	providerProNoteCSS.LoadFromData(`
.pro-note-box {
    border-radius: 8px;
    padding: 8px 12px;
    background: rgba(14, 165, 233, 0.1);
    border: 1px solid rgba(56, 189, 248, 0.35);
}
`)
	providerProBoxSc.AddProvider(providerProNoteCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	providerProBoxSc.AddClass("pro-note-box")

	providerProNote, _ := gtk.LabelNew("")
	providerProNote.SetMarkup(fmt.Sprintf("<span foreground='#38bdf8' font_size='9500'>%s</span>", glib.MarkupEscapeText(m.t("settings.provider.proFeaturesNote"))))
	providerProNote.SetHAlign(gtk.ALIGN_START)
	providerProNote.SetLineWrap(true)
	providerProBox.PackStart(providerProNote, true, true, 0)
	vbox.PackStart(providerProBox, false, false, 0)

	// Testing notice banner.
	providerTestBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	if providerTestBoxSc, err := providerTestBox.GetStyleContext(); err == nil {
		providerTestBoxSc.AddProvider(providerProNoteCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		providerTestBoxSc.AddClass("pro-note-box")
	}
	providerTestTitle, _ := gtk.LabelNew("")
	providerTestTitle.SetMarkup(fmt.Sprintf("<span foreground='#38bdf8' weight='bold' font_size='9500'>🧪 %s</span>", glib.MarkupEscapeText(m.t("settings.provider.testingNotice.title"))))
	providerTestTitle.SetHAlign(gtk.ALIGN_START)
	providerTestBox.PackStart(providerTestTitle, false, false, 0)

	providerTestMsg, _ := gtk.LabelNew("")
	providerTestMsg.SetMarkup(fmt.Sprintf("<span foreground='#38bdf8' font_size='9500'>%s</span>", glib.MarkupEscapeText(m.t("settings.provider.testingNotice.message"))))
	providerTestMsg.SetHAlign(gtk.ALIGN_START)
	providerTestMsg.SetLineWrap(true)
	providerTestBox.PackStart(providerTestMsg, true, true, 0)
	vbox.PackStart(providerTestBox, false, false, 0)

	// Save button (provider tab).
	saveAPIBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.save"))
	saveAPIBtn.Connect("clicked", func() {
		newCfg := *m.cfg
		provIdx := providerCombo.GetActive()
		if provIdx == 2 {
			// Demo Mode: reset to the 2 built-in demo cities, Health & Air Quality
			// view, Top-Left corner, and curated pollutant/profile preset.
			def := config.DefaultConfig()
			newCfg.APIConfig = &config.APIConfig{
				Provider: "easyweatherwidget",
				APIKey:   "free",
			}
			newCfg.DatabaseConfig = nil
			newCfg.Cities = config.DefaultCities()
			newCfg.RefreshInterval = 120
			newCfg.ViewMode = config.ViewModeHealth
			newCfg.CornerPosition = "top-left"
			newCfg.CustomX = nil
			newCfg.CustomY = nil
			newCfg.PollutionFields = def.PollutionFields
		} else {
			providerValue := "easyweatherwidget"
			if provIdx == 1 {
				providerValue = "openweathermap"
			}
			apiKey, _ := apiKeyEntry.GetText()
			newCfg.APIConfig = &config.APIConfig{
				Provider: providerValue,
				APIKey:   strings.TrimSpace(apiKey),
			}
			if getCities != nil {
				newCfg.Cities = getCities()
			}
			if len(newCfg.Cities) == 0 {
				newCfg.Cities = config.DefaultCities()
			}
			intervalStr, _ := intervalEntry.GetText()
			if v, err := strconv.Atoi(strings.TrimSpace(intervalStr)); err == nil && v >= 10 && v <= 120 {
				newCfg.RefreshInterval = v
			}
		}
		if err := m.onSettingsSave(&newCfg); err != nil {
			showErrorDialog(parent, fmt.Sprintf(m.t("error.settings.saveFailed"), err))
		} else if onSaved != nil {
			onSaved()
		}
	})
	vbox.PackStart(saveAPIBtn, false, false, 0)

	triggerPro := func() {
		providerCombo.SetActive(0)
		updateGetApiBtn()
		handleGetProAPI()
	}
	selectFree := func() {
		providerCombo.SetActive(1)
		updateGetApiBtn()
	}

	return vbox, triggerPro, selectFree
}

// buildAppearanceTab creates the Appearance settings tab.
func buildAppearanceTab(m *manager, onViewModeChanged ...func()) (*gtk.Box, *gtk.Scale, *gtk.CheckButton, *gtk.ComboBoxText, func() config.ViewMode, func() fontSizes, func(*config.Config), func() (config.TimeFormat, config.DateFormat)) {
	vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	vbox.SetMarginTop(8)
	vbox.SetMarginStart(4)
	vbox.SetMarginEnd(4)

	// ── View Mode ─────────────────────────────────────────────────────────
	viewModeSub, _ := gtk.LabelNew(m.t("settings.viewMode.subtitle"))
	viewModeSub.SetHAlign(gtk.ALIGN_START)
	viewModeSub.SetLineWrap(true)
	vbox.PackStart(viewModeSub, false, false, 0)

	viewModeRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 12)
	enhancedRadio, _ := gtk.RadioButtonNewWithLabelFromWidget(nil, m.t("settings.viewMode.enhanced"))
	simpleRadio, _ := gtk.RadioButtonNewWithLabelFromWidget(enhancedRadio, m.t("settings.viewMode.simple"))
	healthLabel := m.t("settings.viewMode.health")
	if healthLabel == "" || healthLabel == "settings.viewMode.health" {
		healthLabel = "Health & Air Quality"
	}
	healthRadio, _ := gtk.RadioButtonNewWithLabelFromWidget(enhancedRadio, healthLabel)
	allowHealth := m.cfg.AllowsHealthView()
	healthRadio.SetSensitive(allowHealth)
	if !allowHealth {
		healthRadio.SetTooltipText("Health & Air Quality view requires EasyAtmos Pro (or Demo mode).")
	}
	switch config.NormalizeViewMode(m.viewMode) {
	case config.ViewModeSimple:
		simpleRadio.SetActive(true)
	case config.ViewModeHealth:
		if allowHealth {
			healthRadio.SetActive(true)
		} else {
			enhancedRadio.SetActive(true)
		}
	default:
		enhancedRadio.SetActive(true)
	}
	viewModeRow.PackStart(enhancedRadio, false, false, 0)
	viewModeRow.PackStart(simpleRadio, false, false, 0)
	viewModeRow.PackStart(healthRadio, false, false, 0)
	vbox.PackStart(viewModeRow, false, false, 0)
	if len(onViewModeChanged) > 0 {
		simpleRadio.Connect("toggled", onViewModeChanged[0])
		healthRadio.Connect("toggled", onViewModeChanged[0])
	}

	viewModeSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(viewModeSep, false, false, 4)

	// Opacity slider.
	opacityLabel, _ := gtk.LabelNew(m.t("settings.transparency.title") + ":")
	opacityLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(opacityLabel, false, false, 0)

	opacitySubLabel, _ := gtk.LabelNew(m.t("settings.transparency.subtitle"))
	opacitySubLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(opacitySubLabel, false, false, 0)

	opacityScale, _ := gtk.ScaleNewWithRange(gtk.ORIENTATION_HORIZONTAL, 25, 100, 25)
	opacityScale.SetValue(float64(m.opacity))
	opacityScale.SetDrawValue(true)
	opacityScale.AddMark(25, gtk.POS_BOTTOM, "25%")
	opacityScale.AddMark(50, gtk.POS_BOTTOM, "50%")
	opacityScale.AddMark(75, gtk.POS_BOTTOM, "75%")
	opacityScale.AddMark(100, gtk.POS_BOTTOM, "100%")
	vbox.PackStart(opacityScale, false, false, 0)

	// No-background toggle.
	noBgCheck, _ := gtk.CheckButtonNewWithLabel(m.t("settings.noBackground.checkbox"))
	noBgCheck.SetActive(m.noBackground)
	noBgCheck.Connect("toggled", func() {
		if noBgCheck.GetActive() {
			opacityScale.SetSensitive(false)
		} else {
			opacityScale.SetSensitive(true)
		}
	})
	vbox.PackStart(noBgCheck, false, false, 0)

	bgNote, _ := gtk.LabelNew(m.t("settings.noBackground.note"))
	bgNote.SetHAlign(gtk.ALIGN_START)
	bgNote.SetLineWrap(true)
	vbox.PackStart(bgNote, false, false, 0)

	// ── Weather Icons ────────────────────────────────────────────────────────
	iconSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(iconSep, false, false, 4)

	iconSubtitle, _ := gtk.LabelNew(m.t("settings.icons.subtitle"))
	iconSubtitle.SetHAlign(gtk.ALIGN_START)
	iconSubtitle.SetLineWrap(true)
	vbox.PackStart(iconSubtitle, false, false, 0)

	iconCombo, _ := gtk.ComboBoxTextNew()
	iconCombo.Append("new", m.t("settings.icons.new"))
	iconCombo.Append("original", m.t("settings.icons.original"))

	currentIconTheme := config.NormalizeIconTheme(m.cfg.IconTheme)
	if currentIconTheme == config.IconThemeOriginal {
		iconCombo.SetActiveID("original")
	} else {
		iconCombo.SetActiveID("new")
	}
	vbox.PackStart(iconCombo, false, false, 0)

	// ── Widget Position ─────────────────────────────────────────────────────
	posSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(posSep, false, false, 4)

	posTitle, _ := gtk.LabelNew(m.t("settings.position.title"))
	posTitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(posTitle, false, false, 0)

	posSubtitle, _ := gtk.LabelNew(m.t("settings.position.subtitle"))
	posSubtitle.SetHAlign(gtk.ALIGN_START)
	posSubtitle.SetLineWrap(true)
	vbox.PackStart(posSubtitle, false, false, 0)

	cornerCombo, _ := gtk.ComboBoxTextNew()
	cornerCombo.Append("top-left", m.t("settings.position.topLeft"))
	cornerCombo.Append("top-right", m.t("settings.position.topRight"))
	cornerCombo.Append("bottom-left", m.t("settings.position.bottomLeft"))
	cornerCombo.Append("bottom-right", m.t("settings.position.bottomRight"))
	cornerCombo.SetActiveID(m.cfg.CornerPosition)
	vbox.PackStart(cornerCombo, false, false, 0)

	monitorLabel, _ := gtk.LabelNew(m.t("settings.monitor.label"))
	monitorLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(monitorLabel, false, false, 0)
	monitorCombo, _ := gtk.ComboBoxTextNew()
	if display, err := gdk.DisplayGetDefault(); err == nil && display != nil {
		for index := 0; index < display.GetNMonitors(); index++ {
			monitorCombo.Append(strconv.Itoa(index), m.tFmt("settings.monitor.format", index+1))
		}
	}
	if !monitorCombo.SetActiveID(strconv.Itoa(m.cfg.MonitorIndex)) {
		monitorCombo.SetActive(0)
	}
	vbox.PackStart(monitorCombo, false, false, 0)
	placementChanged := false
	cornerCombo.Connect("changed", func() { placementChanged = true })
	monitorCombo.Connect("changed", func() { placementChanged = true })
	applyPlacement := func(cfg *config.Config) {
		if !placementChanged {
			return
		}
		cfg.CornerPosition = cornerCombo.GetActiveID()
		cfg.MonitorIndex, _ = strconv.Atoi(monitorCombo.GetActiveID())
		cfg.CustomX, cfg.CustomY = nil, nil
		placementChanged = false
	}

	// Current position from config or window.
	var curX, curY int
	if m.cfg.CustomX != nil && m.cfg.CustomY != nil {
		curX, curY = *m.cfg.CustomX, *m.cfg.CustomY
	} else {
		curX, curY = m.win.GetPosition()
	}

	// X/Y entry fields + Apply button.
	posRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)

	xLabel, _ := gtk.LabelNew("X:")
	posRow.PackStart(xLabel, false, false, 0)

	xEntry, _ := gtk.EntryNew()
	xEntry.SetText(strconv.Itoa(curX))
	xEntry.SetWidthChars(6)
	posRow.PackStart(xEntry, false, false, 0)

	yLabel, _ := gtk.LabelNew("Y:")
	posRow.PackStart(yLabel, false, false, 0)

	yEntry, _ := gtk.EntryNew()
	yEntry.SetText(strconv.Itoa(curY))
	yEntry.SetWidthChars(6)
	posRow.PackStart(yEntry, false, false, 0)

	// Arrow nudge buttons (10px per click) — inline with X/Y fields.
	const nudge = 10

	leftBtn, _ := gtk.ButtonNewWithLabel("◀")
	upBtn, _ := gtk.ButtonNewWithLabel("▲")
	downBtn, _ := gtk.ButtonNewWithLabel("▼")
	rightBtn, _ := gtk.ButtonNewWithLabel("▶")

	posRow.PackStart(leftBtn, false, false, 0)
	posRow.PackStart(upBtn, false, false, 0)
	posRow.PackStart(downBtn, false, false, 0)
	posRow.PackStart(rightBtn, false, false, 0)

	applyPosBtn, _ := gtk.ButtonNewWithLabel("Apply")
	posRow.PackStart(applyPosBtn, false, false, 0)

	vbox.PackStart(posRow, false, false, 0)

	// moveAndSave repositions the widget, updates entries, and persists.
	moveAndSave := func(x, y int) {
		placementChanged = false
		m.movePosition(x, y)
		m.saveCustomPosition(x, y)
		// Update entry fields to reflect new position.
		xEntry.SetText(strconv.Itoa(x))
		yEntry.SetText(strconv.Itoa(y))
	}

	applyPosBtn.Connect("clicked", func() {
		xText, _ := xEntry.GetText()
		yText, _ := yEntry.GetText()
		x, _ := strconv.Atoi(strings.TrimSpace(xText))
		y, _ := strconv.Atoi(strings.TrimSpace(yText))
		moveAndSave(x, y)
	})
	leftBtn.Connect("clicked", func() {
		xText, _ := xEntry.GetText()
		yText, _ := yEntry.GetText()
		x, _ := strconv.Atoi(strings.TrimSpace(xText))
		y, _ := strconv.Atoi(strings.TrimSpace(yText))
		moveAndSave(x-nudge, y)
	})
	rightBtn.Connect("clicked", func() {
		xText, _ := xEntry.GetText()
		yText, _ := yEntry.GetText()
		x, _ := strconv.Atoi(strings.TrimSpace(xText))
		y, _ := strconv.Atoi(strings.TrimSpace(yText))
		moveAndSave(x+nudge, y)
	})
	upBtn.Connect("clicked", func() {
		xText, _ := xEntry.GetText()
		yText, _ := yEntry.GetText()
		x, _ := strconv.Atoi(strings.TrimSpace(xText))
		y, _ := strconv.Atoi(strings.TrimSpace(yText))
		moveAndSave(x, y-nudge)
	})
	downBtn.Connect("clicked", func() {
		xText, _ := xEntry.GetText()
		yText, _ := yEntry.GetText()
		x, _ := strconv.Atoi(strings.TrimSpace(xText))
		y, _ := strconv.Atoi(strings.TrimSpace(yText))
		moveAndSave(x, y+nudge)
	})

	getViewMode := func() config.ViewMode {
		if simpleRadio.GetActive() {
			return config.ViewModeSimple
		}
		if healthRadio.GetActive() && m.cfg.AllowsHealthView() {
			return config.ViewModeHealth
		}
		return config.ViewModeEnhanced
	}

	// ── Font Size ─────────────────────────────────────────────────────────
	// Moved here from the About tab so it sits with the other appearance
	// controls, directly below the Widget Position section.
	fontSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(fontSep, false, false, 4)

	fontSubtitle, _ := gtk.LabelNew(m.t("settings.fontSize.subtitle"))
	fontSubtitle.SetHAlign(gtk.ALIGN_START)
	fontSubtitle.SetLineWrap(true)
	vbox.PackStart(fontSubtitle, false, false, 0)

	// Live values — kept in sync as the user clicks ▲ / ▼.
	curCityTime := m.fontSizeCityTime
	curTempIcon := m.fontSizeTempIcon
	curConditions := m.fontSizeConditions

	// applyLive fires SetFontSizes so the widget updates immediately.
	applyLive := func() {
		m.SetFontSizes(curCityTime, curTempIcon, curConditions)
	}

	// buildFontRow creates one labelled row: label — ▼ — Npx — ▲
	buildFontRow := func(labelKey string, initial, minVal, maxVal int, onChange func(int)) (*gtk.Box, func() int) {
		row, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)

		lbl, _ := gtk.LabelNew(m.t(labelKey))
		lbl.SetHAlign(gtk.ALIGN_START)
		lbl.SetHExpand(true)
		row.PackStart(lbl, true, true, 0)

		val := initial
		sizeLbl, _ := gtk.LabelNew(strconv.Itoa(val) + "px")
		sizeLbl.SetWidthChars(5)

		decBtn, _ := gtk.ButtonNewWithLabel("▼")
		incBtn, _ := gtk.ButtonNewWithLabel("▲")

		refresh := func() {
			sizeLbl.SetText(strconv.Itoa(val) + "px")
			onChange(val)
		}

		decBtn.Connect("clicked", func() {
			if val > minVal {
				val--
				refresh()
			}
		})
		incBtn.Connect("clicked", func() {
			if val < maxVal {
				val++
				refresh()
			}
		})

		row.PackStart(decBtn, false, false, 0)
		row.PackStart(sizeLbl, false, false, 0)
		row.PackStart(incBtn, false, false, 0)

		return row, func() int { return val }
	}

	// Font size controls in a styled frame.
	fontFrame, _ := gtk.FrameNew("")
	fontFrame.SetShadowType(gtk.SHADOW_ETCHED_IN)

	fontBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
	fontBox.SetMarginTop(12)
	fontBox.SetMarginBottom(12)
	fontBox.SetMarginStart(16)
	fontBox.SetMarginEnd(16)

	rowCT, getCityTime := buildFontRow(
		"settings.fontSize.cityTime",
		curCityTime, 8, 48,
		func(v int) { curCityTime = v; applyLive() },
	)
	fontBox.PackStart(rowCT, false, false, 0)

	rowTI, getTempIconSize := buildFontRow(
		"settings.fontSize.tempIcon",
		curTempIcon, 10, 72,
		func(v int) { curTempIcon = v; applyLive() },
	)
	fontBox.PackStart(rowTI, false, false, 0)

	rowCond, getConditionsSize := buildFontRow(
		"settings.fontSize.conditions",
		curConditions, 6, 36,
		func(v int) { curConditions = v; applyLive() },
	)
	fontBox.PackStart(rowCond, false, false, 0)

	fontFrame.Add(fontBox)
	vbox.PackStart(fontFrame, false, false, 0)

	getFontSizes := func() fontSizes {
		return fontSizes{
			cityTime:   getCityTime(),
			tempIcon:   getTempIconSize(),
			conditions: getConditionsSize(),
		}
	}

	// ── Time & Date Format ────────────────────────────────────────────────
	fmtSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(fmtSep, false, false, 4)

	timeFmtLabel, _ := gtk.LabelNew(m.t("settings.timeFormat.title") + ":")
	timeFmtLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(timeFmtLabel, false, false, 0)

	timeFmtSub, _ := gtk.LabelNew(m.t("settings.timeFormat.subtitle"))
	timeFmtSub.SetHAlign(gtk.ALIGN_START)
	timeFmtSub.SetLineWrap(true)
	vbox.PackStart(timeFmtSub, false, false, 0)

	timeFmtCombo, _ := gtk.ComboBoxTextNew()
	timeFmtCombo.Append(string(config.TimeFormat24h), m.t("settings.timeFormat.24h"))
	timeFmtCombo.Append(string(config.TimeFormat12h), m.t("settings.timeFormat.12h"))
	timeFmtCombo.SetActiveID(string(config.NormalizeTimeFormat(m.cfg.TimeFormat)))
	vbox.PackStart(timeFmtCombo, false, false, 0)

	dateFmtLabel, _ := gtk.LabelNew(m.t("settings.dateFormat.title") + ":")
	dateFmtLabel.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(dateFmtLabel, false, false, 0)

	dateFmtSub, _ := gtk.LabelNew(m.t("settings.dateFormat.subtitle"))
	dateFmtSub.SetHAlign(gtk.ALIGN_START)
	dateFmtSub.SetLineWrap(true)
	vbox.PackStart(dateFmtSub, false, false, 0)

	dateFmtCombo, _ := gtk.ComboBoxTextNew()
	dateFmtCombo.Append("locale", m.t("settings.dateFormat.locale"))
	dateFmtCombo.Append(string(config.DateFormatDMY), m.t("settings.dateFormat.dmy"))
	dateFmtCombo.Append(string(config.DateFormatMDY), m.t("settings.dateFormat.mdy"))
	dateFmtCombo.Append(string(config.DateFormatYMD), m.t("settings.dateFormat.ymd"))
	dateFmtCombo.Append(string(config.DateFormatYMDHyphen), m.t("settings.dateFormat.ymdHyphen"))
	dateFmtCombo.Append(string(config.DateFormatDMYDot), m.t("settings.dateFormat.dmyDot"))
	curDateFmt := string(config.NormalizeDateFormat(m.cfg.DateFormat))
	if curDateFmt == "" {
		curDateFmt = "locale"
	}
	dateFmtCombo.SetActiveID(curDateFmt)
	vbox.PackStart(dateFmtCombo, false, false, 0)

	getTimeDateFormat := func() (config.TimeFormat, config.DateFormat) {
		tf := config.NormalizeTimeFormat(config.TimeFormat(timeFmtCombo.GetActiveID()))
		dfID := dateFmtCombo.GetActiveID()
		if dfID == "locale" {
			dfID = ""
		}
		df := config.NormalizeDateFormat(config.DateFormat(dfID))
		return tf, df
	}

	return vbox, opacityScale, noBgCheck, iconCombo, getViewMode, getFontSizes, applyPlacement, getTimeDateFormat
}

// showErrorDialog shows a simple error message dialog.
func showErrorDialog(parent *gtk.Dialog, msg string) {
	ed := gtk.MessageDialogNew(parent, gtk.DIALOG_MODAL, gtk.MESSAGE_ERROR, gtk.BUTTONS_OK, "%s", msg)
	ed.Run()
	ed.Destroy()
}

// showInfoDialog shows a simple info message dialog.
func showInfoDialog(parent *gtk.Dialog, msg string) {
	id := gtk.MessageDialogNew(parent, gtk.DIALOG_MODAL, gtk.MESSAGE_INFO, gtk.BUTTONS_OK, "%s", msg)
	id.Run()
	id.Destroy()
}

// showProUpgradeDialog displays an eye-candy modal dialog highlighting the benefits of Pro tier.
func showProUpgradeDialog(parent *gtk.Dialog, m *manager, onGoToProvider func()) {
	dlg, err := gtk.DialogNew()
	if err != nil {
		return
	}
	dlg.SetTransientFor(parent)
	dlg.SetModal(true)
	dlg.SetTitle(m.t("dialog.pro.title"))
	dlg.SetDefaultSize(480, -1)
	dlg.SetResizable(false)

	contentArea, err := dlg.GetContentArea()
	if err != nil {
		return
	}

	mainBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 14)
	mainBox.SetMarginTop(18)
	mainBox.SetMarginBottom(18)
	mainBox.SetMarginStart(20)
	mainBox.SetMarginEnd(20)

	// CSS for eye-candy styling
	proCSS := `
.pro-header-badge {
    border-radius: 20px;
    padding: 4px 14px;
    background: linear-gradient(135deg, #f59e0b, #d97706);
    color: #ffffff;
    font-weight: bold;
    font-size: 11px;
}
.pro-feature-item {
    background: rgba(30, 41, 59, 0.75);
    border: 1px solid rgba(255, 255, 255, 0.08);
    border-radius: 10px;
    padding: 10px 14px;
    transition: all 0.15s ease-in-out;
}
.pro-feature-item:hover {
    background: rgba(51, 65, 85, 0.85);
    border-color: rgba(56, 189, 248, 0.35);
}
.pro-cta-button {
    background: linear-gradient(135deg, #0284c7, #0369a1);
    color: #ffffff;
    font-weight: bold;
    font-size: 13px;
    border-radius: 8px;
    padding: 10px 18px;
    border: none;
}
.pro-cta-button:hover {
    background: linear-gradient(135deg, #0ea5e9, #0284c7);
}
.pro-dismiss-button {
    background: rgba(255, 255, 255, 0.06);
    color: #94a3b8;
    border-radius: 8px;
    padding: 10px 16px;
    border: 1px solid rgba(255, 255, 255, 0.1);
}
.pro-dismiss-button:hover {
    background: rgba(255, 255, 255, 0.12);
    color: #f8fafc;
}
`
	cssProvider, _ := gtk.CssProviderNew()
	cssProvider.LoadFromData(proCSS)

	// Top Badge & Title Box
	headerBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
	headerBox.SetHAlign(gtk.ALIGN_CENTER)

	badgeLbl, _ := gtk.LabelNew("⭐ PRO UPGRADE")
	badgeSc, _ := badgeLbl.GetStyleContext()
	badgeSc.AddProvider(cssProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	badgeSc.AddClass("pro-header-badge")
	headerBox.PackStart(badgeLbl, false, false, 0)

	titleLbl, _ := gtk.LabelNew("")
	titleLbl.SetMarkup(fmt.Sprintf("<span font_size='15000' font_weight='bold' foreground='#38bdf8'>%s</span>", glib.MarkupEscapeText(m.t("dialog.pro.title"))))
	titleLbl.SetHAlign(gtk.ALIGN_CENTER)
	headerBox.PackStart(titleLbl, false, false, 0)

	subtitleLbl, _ := gtk.LabelNew("")
	subtitleLbl.SetMarkup(fmt.Sprintf("<span font_size='9500' foreground='#94a3b8'>%s</span>", glib.MarkupEscapeText(m.t("dialog.pro.subtitle"))))
	subtitleLbl.SetLineWrap(true)
	subtitleLbl.SetHAlign(gtk.ALIGN_CENTER)
	subtitleLbl.SetJustify(gtk.JUSTIFY_CENTER)
	headerBox.PackStart(subtitleLbl, false, false, 0)

	mainBox.PackStart(headerBox, false, false, 0)

	// Features list
	featuresBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	features := []struct {
		icon  string
		title string
		desc  string
	}{
		{"🏙️", m.t("dialog.pro.feature1"), m.t("dialog.pro.feature1_desc")},
		{"⚡", m.t("dialog.pro.feature2"), m.t("dialog.pro.feature2_desc")},
		{"📊", m.t("dialog.pro.feature3"), m.t("dialog.pro.feature3_desc")},
	}

	for _, f := range features {
		fBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 12)
		fSc, _ := fBox.GetStyleContext()
		fSc.AddProvider(cssProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		fSc.AddClass("pro-feature-item")

		iconLbl, _ := gtk.LabelNew("")
		iconLbl.SetMarkup(fmt.Sprintf("<span font_size='16000'>%s</span>", f.icon))
		fBox.PackStart(iconLbl, false, false, 0)

		textVBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
		fTitle, _ := gtk.LabelNew("")
		fTitle.SetMarkup(fmt.Sprintf("<span font_weight='bold' font_size='10500' foreground='#f8fafc'>%s</span>", glib.MarkupEscapeText(f.title)))
		fTitle.SetHAlign(gtk.ALIGN_START)
		textVBox.PackStart(fTitle, false, false, 0)

		fDesc, _ := gtk.LabelNew("")
		fDesc.SetMarkup(fmt.Sprintf("<span font_size='8500' foreground='#cbd5e1'>%s</span>", glib.MarkupEscapeText(f.desc)))
		fDesc.SetHAlign(gtk.ALIGN_START)
		fDesc.SetLineWrap(true)
		textVBox.PackStart(fDesc, false, false, 0)

		fBox.PackStart(textVBox, true, true, 0)
		featuresBox.PackStart(fBox, false, false, 0)
	}

	mainBox.PackStart(featuresBox, false, false, 0)

	// Action buttons
	btnBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 10)
	btnBox.SetHAlign(gtk.ALIGN_FILL)
	btnBox.SetMarginTop(8)

	dismissBtn, _ := gtk.ButtonNewWithLabel(m.t("dialog.pro.dismiss"))
	dismissSc, _ := dismissBtn.GetStyleContext()
	dismissSc.AddProvider(cssProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	dismissSc.AddClass("pro-dismiss-button")
	dismissBtn.Connect("clicked", func() {
		dlg.Destroy()
	})
	btnBox.PackStart(dismissBtn, true, true, 0)

	ctaBtn, _ := gtk.ButtonNew()
	ctaBtn.SetLabel("🚀  " + m.t("dialog.pro.cta"))
	ctaSc, _ := ctaBtn.GetStyleContext()
	ctaSc.AddProvider(cssProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	ctaSc.AddClass("pro-cta-button")
	ctaBtn.Connect("clicked", func() {
		dlg.Destroy()
		if onGoToProvider != nil {
			onGoToProvider()
		}
	})
	btnBox.PackStart(ctaBtn, true, true, 0)

	mainBox.PackStart(btnBox, false, false, 0)

	contentArea.Add(mainBox)
	dlg.ShowAll()
}

// fontSizes holds the three live font size values threaded through the Widget tab.
type fontSizes struct {
	cityTime   int
	tempIcon   int
	conditions int
}

// buildWidgetTab creates the Widget tab for controlling panel element visibility,
// pollution metrics, temperature unit, and wind speed unit.
// Returns the tab box, a getDisplayFields() func, a getPollutionFields() func,
// a getTempUnit() func, a getWindUnit() func, and an unlockPollution() func that
// re-enables the Pro-only Air Quality & Pollution controls once the config
// becomes Pro (so the user doesn't have to reopen Settings after activating a
// Pro key).
func buildWidgetTab(m *manager, getViewMode func() config.ViewMode, registerRefresh func(func())) (*gtk.Box, func() *config.DisplayFields, func() *config.PollutionFields, func() config.TemperatureUnit, func() config.WindSpeedUnit, func()) {
	vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 12)
	vbox.SetMarginTop(12)
	vbox.SetMarginStart(8)
	vbox.SetMarginEnd(8)

	// ── Panel Display ─────────────────────────────────────────────────────
	displayTitle, _ := gtk.LabelNew("")
	displayTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.display.title")) + "</b>")
	displayTitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(displayTitle, false, false, 0)

	displaySubtitle, _ := gtk.LabelNew(m.t("settings.display.subtitle"))
	displaySubtitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(displaySubtitle, false, false, 0)

	df := m.cfg.GetDisplayFields()

	// Grid Content selector: what the 6-tile metrics grid shows.
	gridModeTitle, _ := gtk.LabelNew("")
	gridModeTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.gridMode.title")) + "</b>")
	gridModeTitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(gridModeTitle, false, false, 0)

	gridModeHint, _ := gtk.LabelNew(m.t("settings.gridMode.subtitle"))
	gridModeHint.SetHAlign(gtk.ALIGN_START)
	gridModeHint.SetLineWrap(true)
	gridModeHint.SetXAlign(0)
	vbox.PackStart(gridModeHint, false, false, 0)

	gridModeCombo, _ := gtk.ComboBoxTextNew()
	gridModeCombo.Append("live", m.t("settings.gridMode.live"))
	gridModeCombo.Append("today", m.t("settings.gridMode.today"))
	gridModeCombo.Append("tomorrow", m.t("settings.gridMode.tomorrow"))
	gridModeCombo.SetActiveID(config.NormalizeGridMode(df.GridMode))
	gridModeCombo.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(gridModeCombo, false, false, 0)

	weatherMetricsTitle, _ := gtk.LabelNew("")
	weatherMetricsTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.display.weatherMetrics")) + "</b>")
	weatherMetricsTitle.SetHAlign(gtk.ALIGN_START)
	weatherMetricsHeading, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 12)
	weatherMetricsHeading.PackStart(weatherMetricsTitle, false, false, 0)
	gridMetricCount, _ := gtk.LabelNew("")
	gridMetricCount.SetNoShowAll(true)
	gridMetricCount.SetTooltipText(m.t("settings.gridMode.metricLimit"))
	weatherMetricsHeading.PackStart(gridMetricCount, false, false, 0)
	vbox.PackStart(weatherMetricsHeading, false, false, 0)

	// 4-column grid of checkboxes matching the screenshot layout.
	grid, _ := gtk.GridNew()
	grid.SetRowSpacing(8)
	grid.SetColumnSpacing(16)
	grid.SetMarginStart(4)

	chkCity, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.city"))
	chkCity.SetActive(df.ShowCity)
	grid.Attach(chkCity, 0, 0, 1, 1)

	chkIcon, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.icon"))
	chkIcon.SetActive(df.ShowIcon)
	grid.Attach(chkIcon, 1, 0, 1, 1)

	chkTemp, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.temp"))
	chkTemp.SetActive(df.ShowTemp)
	grid.Attach(chkTemp, 2, 0, 1, 1)

	chkDesc, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.desc"))
	chkDesc.SetActive(df.ShowDesc)
	grid.Attach(chkDesc, 3, 0, 1, 1)

	chkHumidity, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.humidity"))
	chkHumidity.SetActive(df.ShowHumidity)
	grid.Attach(chkHumidity, 0, 1, 1, 1)

	chkWind, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.wind"))
	chkWind.SetActive(df.ShowWind)
	grid.Attach(chkWind, 1, 1, 1, 1)

	chkTime, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.time"))
	chkTime.SetActive(df.ShowTime)
	grid.Attach(chkTime, 2, 1, 1, 1)

	chkDate, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.date"))
	chkDate.SetActive(df.ShowDate)
	grid.Attach(chkDate, 3, 1, 1, 1)

	chkWindGust, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.windGust"))
	chkWindGust.SetActive(df.ShowWindGust)
	grid.Attach(chkWindGust, 0, 2, 1, 1)

	chkDewPoint, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.dewPoint"))
	chkDewPoint.SetActive(df.ShowDewPoint)
	grid.Attach(chkDewPoint, 1, 2, 1, 1)

	chkPressure, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.pressure"))
	chkPressure.SetActive(df.ShowPressure)
	grid.Attach(chkPressure, 2, 2, 1, 1)

	chkUVIndex, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.uvIndex"))
	chkUVIndex.SetActive(df.ShowUVIndex)
	grid.Attach(chkUVIndex, 3, 2, 1, 1)

	chkSunrise, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.sunrise"))
	chkSunrise.SetActive(df.ShowSunrise)
	grid.Attach(chkSunrise, 0, 3, 1, 1)

	chkSunset, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.sunset"))
	chkSunset.SetActive(df.ShowSunset)
	grid.Attach(chkSunset, 1, 3, 1, 1)

	chkClouds, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.clouds"))
	chkClouds.SetActive(df.ShowClouds)
	grid.Attach(chkClouds, 2, 3, 1, 1)

	chkVisibility, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.visibility"))
	chkVisibility.SetActive(df.ShowVisibility)
	grid.Attach(chkVisibility, 3, 3, 1, 1)

	chkPrecipRate, _ := gtk.CheckButtonNewWithLabel(m.t("settings.display.precipRate"))
	chkPrecipRate.SetActive(df.ShowPrecipRate)
	grid.Attach(chkPrecipRate, 0, 4, 1, 1)

	// The live-metric toggles only apply to the Real-Time grid; forecast modes
	// show a fixed set of six forecast tiles.
	liveMetricChecks := []*gtk.CheckButton{
		chkHumidity, chkWind, chkWindGust, chkDewPoint, chkPressure, chkUVIndex,
		chkSunrise, chkSunset, chkClouds, chkVisibility, chkPrecipRate,
	}
	metricCSS, _ := gtk.CssProviderNew()
	if err := metricCSS.LoadFromData(`
		checkbutton.grid-metric { background-color: alpha(#38bdf8, 0.12); border: 1px solid alpha(#38bdf8, 0.35); border-radius: 4px; padding: 3px; }
		checkbutton.grid-metric-overflow { border-color: #e5a900; }
	`); err != nil {
		log.Printf("settings: could not style grid metrics: %v", err)
	}
	metricLabels := []string{
		m.t("settings.display.humidity"), m.t("settings.display.wind"),
		m.t("settings.display.windGust"), m.t("settings.display.dewPoint"),
		m.t("settings.display.pressure"), m.t("settings.display.uvIndex"),
		m.t("settings.display.sunrise"), m.t("settings.display.sunset"),
		m.t("settings.display.clouds"), m.t("settings.display.visibility"),
		m.t("settings.display.precipRate"),
	}
	for _, c := range liveMetricChecks {
		sc, _ := c.GetStyleContext()
		sc.AddProvider(metricCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		sc.AddClass("grid-metric")
	}
	var windRadios []*gtk.RadioButton
	var refreshPollutionLimit func()
	basicDisplayChecks := []*gtk.CheckButton{chkCity, chkIcon, chkTemp, chkDesc, chkTime, chkDate}
	updateLiveMetricSensitivity := func() {
		isHealth := getViewMode() == config.ViewModeHealth
		healthTip := ""
		if isHealth {
			healthTip = "Not used in Health & Air Quality view."
		}
		gridModeCombo.SetSensitive(!isHealth)
		gridModeCombo.SetTooltipText(healthTip)
		for _, c := range basicDisplayChecks {
			c.SetSensitive(!isHealth)
			c.SetTooltipText(healthTip)
		}
		for _, rb := range windRadios {
			rb.SetSensitive(!isHealth)
			rb.SetTooltipText(healthTip)
		}
		live := gridModeCombo.GetActiveID() == "live"
		limited := !isHealth && live && getViewMode() == config.ViewModeEnhanced
		count := 0
		for _, c := range liveMetricChecks {
			if c.GetActive() {
				count++
			}
		}
		gridMetricCount.SetText(fmt.Sprintf("%d / %d", count, maxMetricTiles))
		gridMetricCount.SetVisible(limited)
		selected := 0
		for i, c := range liveMetricChecks {
			if c.GetActive() {
				selected++
			}
			overflow := limited && c.GetActive() && selected > maxMetricTiles
			unavailable := limited && !c.GetActive() && count >= maxMetricTiles
			c.SetSensitive(!isHealth && live && !unavailable)
			sc, _ := c.GetStyleContext()
			sc.RemoveClass("grid-metric-overflow")
			c.SetLabel(metricLabels[i])
			c.SetTooltipText("")
			if isHealth {
				c.SetTooltipText(healthTip)
			} else if overflow {
				sc.AddClass("grid-metric-overflow")
				c.SetLabel(metricLabels[i] + " !")
				c.SetTooltipText(m.t("settings.gridMode.metricOverflow"))
			} else if unavailable {
				c.SetTooltipText(m.t("settings.gridMode.metricLimit"))
			}
		}
		if refreshPollutionLimit != nil {
			refreshPollutionLimit()
		}
	}
	gridModeCombo.Connect("changed", updateLiveMetricSensitivity)
	for _, c := range liveMetricChecks {
		c.Connect("toggled", updateLiveMetricSensitivity)
	}
	registerRefresh(updateLiveMetricSensitivity)
	updateLiveMetricSensitivity()

	vbox.PackStart(grid, false, false, 0)

	// ── Pollution ─────────────────────────────────────────────────────────
	sepPollution, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sepPollution, false, false, 4)

	pollutionTitle, _ := gtk.LabelNew("")
	pollutionTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.pollution.title")) + "</b>")
	pollutionTitle.SetHAlign(gtk.ALIGN_START)
	pollutionHeading, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 12)
	pollutionHeading.PackStart(pollutionTitle, false, false, 0)
	pollutionMetricCount, _ := gtk.LabelNew("")
	pollutionMetricCount.SetNoShowAll(true)
	pollutionMetricCount.SetTooltipText("The Health & Air Quality grid displays up to six selected pollutants. Deselect one to choose another.")
	pollutionHeading.PackStart(pollutionMetricCount, false, false, 0)
	vbox.PackStart(pollutionHeading, false, false, 0)

	pollutionSubtitle, _ := gtk.LabelNew(m.t("settings.pollution.subtitle"))
	pollutionSubtitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(pollutionSubtitle, false, false, 0)

	pf := m.cfg.GetPollutionFields()
	isPro := m.cfg.IsPro()

	gridPollution, _ := gtk.GridNew()
	gridPollution.SetRowSpacing(8)
	gridPollution.SetColumnSpacing(16)
	gridPollution.SetMarginStart(4)

	// AQI leads the group (canonical order: AQI first). The nine checkboxes
	// fill a 4-column grid: row 0 = AQI,CO,NO,NO2; row 1 = O3,SO2,NH3,PM25;
	// row 2 = PM10.
	chkAQI, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.aqi"))
	chkAQI.SetActive(pf.ShowAQI)
	chkAQI.SetSensitive(isPro)
	gridPollution.Attach(chkAQI, 0, 0, 1, 1)

	chkCO, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.co"))
	chkCO.SetActive(pf.ShowCO)
	chkCO.SetSensitive(isPro)
	gridPollution.Attach(chkCO, 1, 0, 1, 1)

	chkNO, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.no"))
	chkNO.SetActive(pf.ShowNO)
	chkNO.SetSensitive(isPro)
	gridPollution.Attach(chkNO, 2, 0, 1, 1)

	chkNO2, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.no2"))
	chkNO2.SetActive(pf.ShowNO2)
	chkNO2.SetSensitive(isPro)
	gridPollution.Attach(chkNO2, 3, 0, 1, 1)

	chkO3, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.o3"))
	chkO3.SetActive(pf.ShowO3)
	chkO3.SetSensitive(isPro)
	gridPollution.Attach(chkO3, 0, 1, 1, 1)

	chkSO2, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.so2"))
	chkSO2.SetActive(pf.ShowSO2)
	chkSO2.SetSensitive(isPro)
	gridPollution.Attach(chkSO2, 1, 1, 1, 1)

	chkNH3, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.nh3"))
	chkNH3.SetActive(pf.ShowNH3)
	chkNH3.SetSensitive(isPro)
	gridPollution.Attach(chkNH3, 2, 1, 1, 1)

	chkPM25, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.pm2_5"))
	chkPM25.SetActive(pf.ShowPM25)
	chkPM25.SetSensitive(isPro)
	gridPollution.Attach(chkPM25, 3, 1, 1, 1)

	chkPM10, _ := gtk.CheckButtonNewWithLabel(m.t("settings.pollution.pm10"))
	chkPM10.SetActive(pf.ShowPM10)
	chkPM10.SetSensitive(isPro)
	gridPollution.Attach(chkPM10, 0, 2, 1, 1)

	vbox.PackStart(gridPollution, false, false, 0)

	// The enhanced card is a single row of pollutant columns and gets too wide
	// beyond maxEnhancedPollutants. The Health & Air Quality view has no such
	// limit, so when the user switches Health -> Enhanced with more selected,
	// keep the first maxEnhancedPollutants (canonical order) and untick the rest.
	pollutionChecks := []*gtk.CheckButton{chkAQI, chkCO, chkNO, chkNO2, chkO3, chkSO2, chkNH3, chkPM25, chkPM10}
	lastViewMode := getViewMode()
	trimPollutionsForEnhanced := func() {
		mode := getViewMode()
		prev := lastViewMode
		lastViewMode = mode
		if prev != config.ViewModeHealth || mode != config.ViewModeEnhanced {
			return
		}
		kept := 0
		for _, c := range pollutionChecks {
			if !c.GetActive() {
				continue
			}
			kept++
			if kept > maxEnhancedPollutants {
				c.SetActive(false)
			}
		}
	}
	registerRefresh(func() {
		trimPollutionsForEnhanced()
		updateLiveMetricSensitivity()
	})

	pollutionProBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	pollutionProBoxSc, _ := pollutionProBox.GetStyleContext()
	pollutionProNoteCSS, _ := gtk.CssProviderNew()
	_ = pollutionProNoteCSS.LoadFromData(`
.pro-note-box {
    border-radius: 8px;
    padding: 8px 12px;
    background: rgba(14, 165, 233, 0.1);
    border: 1px solid rgba(56, 189, 248, 0.35);
}
`)
	pollutionProBoxSc.AddProvider(pollutionProNoteCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	pollutionProBoxSc.AddClass("pro-note-box")

	pollutionProNote, _ := gtk.LabelNew("")
	pollutionProNote.SetMarkup(fmt.Sprintf("<span foreground='#38bdf8' font_size='9500'>%s</span>", glib.MarkupEscapeText(m.t("settings.pollution.proNote"))))
	pollutionProNote.SetHAlign(gtk.ALIGN_START)
	pollutionProNote.SetLineWrap(true)
	pollutionProBox.PackStart(pollutionProNote, true, true, 0)
	vbox.PackStart(pollutionProBox, false, false, 0)

	// getDisplayFields starts from the saved fields so settings not edited in
	// this tab (e.g. the Today/Tomorrow forecast tile toggles) survive a Save.
	getDisplayFields := func() *config.DisplayFields {
		out := *m.cfg.GetDisplayFields()
		out.ShowCity = chkCity.GetActive()
		out.ShowIcon = chkIcon.GetActive()
		out.ShowTemp = chkTemp.GetActive()
		out.ShowDesc = chkDesc.GetActive()
		out.ShowHumidity = chkHumidity.GetActive()
		out.ShowWind = chkWind.GetActive()
		out.ShowTime = chkTime.GetActive()
		out.ShowDate = chkDate.GetActive()
		out.ShowWindGust = chkWindGust.GetActive()
		out.ShowDewPoint = chkDewPoint.GetActive()
		out.ShowPressure = chkPressure.GetActive()
		out.ShowUVIndex = chkUVIndex.GetActive()
		out.ShowSunrise = chkSunrise.GetActive()
		out.ShowSunset = chkSunset.GetActive()
		out.ShowClouds = chkClouds.GetActive()
		out.ShowVisibility = chkVisibility.GetActive()
		out.ShowPrecipRate = chkPrecipRate.GetActive()
		out.GridMode = config.NormalizeGridMode(gridModeCombo.GetActiveID())
		return &out
	}

	// unlockPollution re-enables every Pro-only Air Quality & Pollution control.
	// It mirrors unlockLocations in the Locations tab: when the user activates a
	// Pro key (e.g. after Check Connection + Save on the Data Provider tab) the
	// section is switched out of its read-only state live, without needing to
	// close and reopen the Settings dialog. It is a no-op when the config is not
	// Pro, since Air Quality & Pollution is a Pro-only feature.
	// 8 individual pollutants (excluding AQI) share the same 6/6 grid styling
	// and limit as Weather Metrics when Health & Air Quality view is selected.
	pollMetricChecks := []*gtk.CheckButton{
		chkCO, chkNO, chkNO2, chkO3, chkSO2, chkNH3, chkPM25, chkPM10,
	}
	pollMetricLabels := []string{
		m.t("settings.pollution.co"), m.t("settings.pollution.no"),
		m.t("settings.pollution.no2"), m.t("settings.pollution.o3"),
		m.t("settings.pollution.so2"), m.t("settings.pollution.nh3"),
		m.t("settings.pollution.pm2_5"), m.t("settings.pollution.pm10"),
	}
	for _, c := range pollMetricChecks {
		sc, _ := c.GetStyleContext()
		sc.AddProvider(metricCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		sc.AddClass("grid-metric")
	}

	updatePollutionMetricSensitivity := func() {
		pro := m.cfg.IsPro()
		isHealth := getViewMode() == config.ViewModeHealth
		chkAQI.SetSensitive(pro)
		count := 0
		for _, c := range pollMetricChecks {
			if c.GetActive() {
				count++
			}
		}
		pollutionMetricCount.SetText(fmt.Sprintf("%d / %d", count, maxMetricTiles))
		pollutionMetricCount.SetVisible(isHealth)
		selected := 0
		for i, c := range pollMetricChecks {
			if c.GetActive() {
				selected++
			}
			overflow := isHealth && c.GetActive() && selected > maxMetricTiles
			unavailable := isHealth && !c.GetActive() && count >= maxMetricTiles
			c.SetSensitive(pro && !unavailable)
			sc, _ := c.GetStyleContext()
			sc.RemoveClass("grid-metric-overflow")
			c.SetLabel(pollMetricLabels[i])
			c.SetTooltipText("")
			if overflow {
				sc.AddClass("grid-metric-overflow")
				c.SetLabel(pollMetricLabels[i] + " !")
				c.SetTooltipText("Selected, but not displayed in the Health & Air Quality 6-tile grid.")
			} else if unavailable {
				c.SetTooltipText("The Health & Air Quality grid displays up to six selected pollutants. Deselect one to choose another.")
			}
		}
	}
	refreshPollutionLimit = updatePollutionMetricSensitivity
	for _, c := range pollMetricChecks {
		c.Connect("toggled", updatePollutionMetricSensitivity)
	}
	updatePollutionMetricSensitivity()

	unlockPollution := func() {
		updatePollutionMetricSensitivity()
	}

	// getPollutionFields starts from the saved fields so the ticker settings
	// (owned by the Ticker tab) are preserved.
	getPollutionFields := func() *config.PollutionFields {
		out := *m.cfg.GetPollutionFields()
		out.ShowAQI = chkAQI.GetActive()
		out.ShowCO = chkCO.GetActive()
		out.ShowNO = chkNO.GetActive()
		out.ShowNO2 = chkNO2.GetActive()
		out.ShowO3 = chkO3.GetActive()
		out.ShowSO2 = chkSO2.GetActive()
		out.ShowNH3 = chkNH3.GetActive()
		out.ShowPM25 = chkPM25.GetActive()
		out.ShowPM10 = chkPM10.GetActive()
		return &out
	}

	// ── Temperature Unit ──────────────────────────────────────────────────
	sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep, false, false, 4)

	tempTitle, _ := gtk.LabelNew("")
	tempTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.temperature.title")) + "</b>")
	tempTitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(tempTitle, false, false, 0)

	tempSubtitle, _ := gtk.LabelNew(m.t("settings.temperature.subtitle"))
	tempSubtitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(tempSubtitle, false, false, 0)

	hbox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 16)
	celsiusBtn, _ := gtk.RadioButtonNewWithLabel(nil, m.t("settings.temperature.celsius"))
	fahBtn, _ := gtk.RadioButtonNewWithLabelFromWidget(celsiusBtn, m.t("settings.temperature.fahrenheit"))
	kelvinBtn, _ := gtk.RadioButtonNewWithLabelFromWidget(celsiusBtn, m.t("settings.temperature.kelvin"))
	switch m.cfg.TemperatureUnit {
	case config.TemperatureUnitFahrenheit:
		fahBtn.SetActive(true)
	case config.TemperatureUnitKelvin:
		kelvinBtn.SetActive(true)
	default:
		celsiusBtn.SetActive(true)
	}
	hbox.PackStart(celsiusBtn, false, false, 0)
	hbox.PackStart(fahBtn, false, false, 0)
	hbox.PackStart(kelvinBtn, false, false, 0)
	vbox.PackStart(hbox, false, false, 0)

	// ── Wind Speed Unit ──────────────────────────────────────────────────
	sep2, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep2, false, false, 4)

	windTitle, _ := gtk.LabelNew("")
	windTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.windspeed.title")) + "</b>")
	windTitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(windTitle, false, false, 0)

	windSubtitle, _ := gtk.LabelNew(m.t("settings.windspeed.subtitle"))
	windSubtitle.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(windSubtitle, false, false, 0)

	hboxWind, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 16)
	kmhBtn, _ := gtk.RadioButtonNewWithLabel(nil, "km/h")
	mphBtn, _ := gtk.RadioButtonNewWithLabelFromWidget(kmhBtn, "mph")
	knotsBtn, _ := gtk.RadioButtonNewWithLabelFromWidget(kmhBtn, "knots")
	switch m.cfg.WindSpeedUnit {
	case config.WindSpeedUnitMph:
		mphBtn.SetActive(true)
	case config.WindSpeedUnitKnots:
		knotsBtn.SetActive(true)
	default:
		kmhBtn.SetActive(true)
	}
	hboxWind.PackStart(kmhBtn, false, false, 0)
	hboxWind.PackStart(mphBtn, false, false, 0)
	hboxWind.PackStart(knotsBtn, false, false, 0)
	vbox.PackStart(hboxWind, false, false, 0)
	windRadios = []*gtk.RadioButton{kmhBtn, mphBtn, knotsBtn}
	updateLiveMetricSensitivity()

	getTempUnit := func() config.TemperatureUnit {
		if fahBtn.GetActive() {
			return config.TemperatureUnitFahrenheit
		}
		if kelvinBtn.GetActive() {
			return config.TemperatureUnitKelvin
		}
		return config.TemperatureUnitCelsius
	}

	getWindUnit := func() config.WindSpeedUnit {
		if mphBtn.GetActive() {
			return config.WindSpeedUnitMph
		}
		if knotsBtn.GetActive() {
			return config.WindSpeedUnitKnots
		}
		return config.WindSpeedUnitKmh
	}

	return vbox, getDisplayFields, getPollutionFields, getTempUnit, getWindUnit, unlockPollution
}

// buildLocationsTab builds the city management tab.
// Returns the tab widget and a getCities() func that returns the current list
// at the time of calling (used by the Save button in showSettingsDialog).
func buildLocationsTab(m *manager, dlg *gtk.Dialog, initialCities []config.CityConfig, onGoToProvider func(), onGetPro func(), onSelectFree func()) (*gtk.Box, func() []config.CityConfig, func()) {
	cities := make([]config.CityConfig, len(initialCities))
	copy(cities, initialCities)
	if len(cities) == 0 {
		cities = config.DefaultCities()
	}

	hasLicense := m.cfg.HasLicense() && !strings.EqualFold(m.cfg.APIKeyValue(), "free")

	outer, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	outer.SetMarginTop(8)
	outer.SetMarginStart(4)
	outer.SetMarginEnd(4)

	var bannerBox *gtk.Box
	// ── Demo Mode Banner (when no API key is configured) ─────────────────
	if !hasLicense {
		bannerCSS := `
.demo-banner-box {
    border-radius: 10px;
    padding: 10px 14px;
    background: rgba(245, 158, 11, 0.14);
    border: 1.5px solid rgba(245, 158, 11, 0.55);
}
.demo-pro-btn {
    background: linear-gradient(135deg, #0284c7, #0369a1);
    color: #ffffff;
    font-weight: bold;
    border-radius: 6px;
    padding: 6px 10px;
}
.demo-free-btn {
    border-radius: 6px;
    padding: 6px 10px;
}
`
		bannerProvider, _ := gtk.CssProviderNew()
		bannerProvider.LoadFromData(bannerCSS)

		bannerBox, _ = gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
		bannerSc, _ := bannerBox.GetStyleContext()
		bannerSc.AddProvider(bannerProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		bannerSc.AddClass("demo-banner-box")

		bannerTitle, _ := gtk.LabelNew("")
		bannerTitle.SetMarkup(fmt.Sprintf("<span font_weight='bold' foreground='#fbbf24'>%s</span>", glib.MarkupEscapeText(m.t("settings.locations.demoBanner.title"))))
		bannerTitle.SetHAlign(gtk.ALIGN_START)
		bannerTitle.SetLineWrap(true)
		bannerBox.PackStart(bannerTitle, false, false, 0)

		bannerSub, _ := gtk.LabelNew(m.t("settings.locations.demoBanner.subtitle"))
		bannerSub.SetHAlign(gtk.ALIGN_START)
		bannerSub.SetLineWrap(true)
		bannerBox.PackStart(bannerSub, false, false, 0)

		btnRow, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 6)
		proBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.locations.demoBanner.proBtn"))
		proBtnSc, _ := proBtn.GetStyleContext()
		proBtnSc.AddProvider(bannerProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		proBtnSc.AddClass("demo-pro-btn")
		proBtn.Connect("clicked", func() {
			if onGetPro != nil {
				onGetPro()
			}
		})

		freeBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.locations.demoBanner.freeBtn"))
		freeBtnSc, _ := freeBtn.GetStyleContext()
		freeBtnSc.AddProvider(bannerProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		freeBtnSc.AddClass("demo-free-btn")
		freeBtn.Connect("clicked", func() {
			if onSelectFree != nil {
				onSelectFree()
			}
		})

		btnRow.PackStart(proBtn, true, true, 0)
		btnRow.PackStart(freeBtn, true, true, 0)
		bannerBox.PackStart(btnRow, false, false, 0)

		outer.PackStart(bannerBox, false, false, 0)
	}

	// ── Saved Cities section ──────────────────────────────────────────────
	savedTitle, _ := gtk.LabelNew("")
	savedTitle.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.locations.savedTitle")) + "</b>")
	savedTitle.SetHAlign(gtk.ALIGN_START)
	outer.PackStart(savedTitle, false, false, 0)

	subTitle, _ := gtk.LabelNew(m.t("settings.locations.savedSubtitle"))
	subTitle.SetHAlign(gtk.ALIGN_START)
	outer.PackStart(subTitle, false, false, 0)

	// Scrollable city list. It expands to take the free vertical space of the
	// tab, and the 220px minimum fits five rows (up/down/delete buttons make
	// each ~40px) so the scrollbar is only a fallback on very small windows.
	scroll, _ := gtk.ScrolledWindowNew(nil, nil)
	scroll.SetPolicy(gtk.POLICY_NEVER, gtk.POLICY_AUTOMATIC)
	scroll.SetSizeRequest(-1, 220)

	listBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	scroll.Add(listBox)
	scroll.SetVExpand(true)
	outer.PackStart(scroll, true, true, 0)

	// refreshList rebuilds the city rows from the current cities slice.
	var refreshList func()
	refreshList = func() {
		// Remove all existing rows.
		listBox.GetChildren().Foreach(func(item interface{}) {
			if w, ok := item.(gtk.IWidget); ok {
				listBox.Remove(w)
			}
		})

		for i := range cities {
			idx := i
			city := cities[i]

			row, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
			row.SetMarginStart(4)
			row.SetMarginEnd(4)

			// City label.
			lbl, _ := gtk.LabelNew(fmt.Sprintf("<b>%s, %s</b>", city.Name, city.Region))
			lbl.SetUseMarkup(true)
			lbl.SetHAlign(gtk.ALIGN_START)
			lbl.SetHExpand(true)
			row.PackStart(lbl, true, true, 0)

			if hasLicense {
				upBtn, _ := gtk.ButtonNewWithLabel("↑")
				upBtn.SetSensitive(idx > 0)
				upBtn.Connect("clicked", func() {
					if idx > 0 {
						cities[idx], cities[idx-1] = cities[idx-1], cities[idx]
						refreshList()
					}
				})
				row.PackStart(upBtn, false, false, 0)

				// Move Down button.
				downBtn, _ := gtk.ButtonNewWithLabel("↓")
				downBtn.SetSensitive(idx < len(cities)-1)
				downBtn.Connect("clicked", func() {
					if idx < len(cities)-1 {
						cities[idx], cities[idx+1] = cities[idx+1], cities[idx]
						refreshList()
					}
				})
				row.PackStart(downBtn, false, false, 0)

				// Delete button.
				delBtn, _ := gtk.ButtonNewWithLabel("🗑")
				delBtn.SetSensitive(len(cities) > 1)
				delBtn.Connect("clicked", func() {
					result, err := config.RemoveCity(cities, idx, nil)
					if err != nil {
						showErrorDialog(dlg, err.Error())
						return
					}
					cities = result
					refreshList()
				})
				row.PackStart(delBtn, false, false, 0)
			}

			listBox.PackStart(row, false, false, 0)

			// Separator between rows.
			if idx < len(cities)-1 {
				sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
				listBox.PackStart(sep, false, false, 0)
			}
		}
		listBox.ShowAll()
	}
	refreshList()

	// ── Add New City section ──────────────────────────────────────────────
	// Frame wrapping the Add New City controls for a nicer, bordered look.
	// The frame's label acts as the section title, so no separate bold title
	// label is needed inside.
	addFrame, _ := gtk.FrameNew(m.t("settings.locations.addTitle"))
	addFrame.SetLabelAlign(0.02, 0.5)

	// Inner vertical box holds the grid, status label and button. Margins give
	// the contents breathing room inside the frame border.
	addBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 8)
	addBox.SetMarginTop(8)
	addBox.SetMarginBottom(8)
	addBox.SetMarginStart(8)
	addBox.SetMarginEnd(8)
	addFrame.Add(addBox)
	outer.PackStart(addFrame, false, false, 0)

	grid, _ := gtk.GridNew()
	grid.SetRowSpacing(6)
	grid.SetColumnSpacing(8)
	grid.SetMarginStart(4)

	makeLabel := func(text string) *gtk.Label {
		l, _ := gtk.LabelNew(text)
		l.SetHAlign(gtk.ALIGN_END)
		return l
	}

	// Name row with Search API button.
	nameLabel := makeLabel(m.t("settings.locations.nameLabel"))
	nameEntry, _ := gtk.EntryNew()
	nameEntry.SetPlaceholderText(m.t("settings.locations.namePlaceholder"))
	nameEntry.SetHExpand(true)
	searchBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.locations.searchBtn"))
	locateBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.locations.locateBtn"))
	nameRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 4)
	nameRow.SetHExpand(true)
	nameRow.PackStart(nameEntry, true, true, 0)
	nameRow.PackStart(locateBtn, false, false, 0)
	nameRow.PackStart(searchBtn, false, false, 0)
	grid.Attach(nameLabel, 0, 0, 1, 1)
	grid.Attach(nameRow, 1, 0, 1, 1)

	// Region, Country row.
	regionLabel := makeLabel(m.t("settings.locations.regionLabel"))
	regionEntry, _ := gtk.EntryNew()
	regionEntry.SetPlaceholderText(m.t("settings.locations.regionPlaceholder"))
	regionEntry.SetHExpand(true)
	grid.Attach(regionLabel, 0, 1, 1, 1)
	grid.Attach(regionEntry, 1, 1, 1, 1)

	// Coordinates row.
	coordLabel := makeLabel(m.t("settings.locations.coordLabel"))
	coordBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 4)
	latEntry, _ := gtk.EntryNew()
	latEntry.SetPlaceholderText(m.t("settings.locations.latPlaceholder"))
	latEntry.SetHExpand(true)
	lonEntry, _ := gtk.EntryNew()
	lonEntry.SetPlaceholderText(m.t("settings.locations.lonPlaceholder"))
	lonEntry.SetHExpand(true)
	coordBox.PackStart(latEntry, true, true, 0)
	coordBox.PackStart(lonEntry, true, true, 0)
	grid.Attach(coordLabel, 0, 2, 1, 1)
	grid.Attach(coordBox, 1, 2, 1, 1)

	// Timezone row.
	tzLabel := makeLabel(m.t("settings.locations.tzLabel"))
	tzEntry, _ := gtk.EntryNew()
	tzEntry.SetPlaceholderText(m.t("settings.locations.tzPlaceholder"))
	tzEntry.SetHExpand(true)
	grid.Attach(tzLabel, 0, 3, 1, 1)
	grid.Attach(tzEntry, 1, 3, 1, 1)

	addBox.PackStart(grid, false, false, 0)

	// Coordinates and timezone are populated by Auto-Fill; keep them read-only.
	latEntry.SetEditable(false)
	lonEntry.SetEditable(false)
	tzEntry.SetEditable(false)

	if !hasLicense {
		nameEntry.SetSensitive(false)
		regionEntry.SetSensitive(false)
		latEntry.SetSensitive(false)
		lonEntry.SetSensitive(false)
		tzEntry.SetSensitive(false)
		searchBtn.SetSensitive(false)
		locateBtn.SetSensitive(false)
	}

	// Status label for search feedback.
	statusLbl, _ := gtk.LabelNew("")
	statusLbl.SetHAlign(gtk.ALIGN_START)
	addBox.PackStart(statusLbl, false, false, 0)

	// Add City button (disabled until Auto-Fill completes all fields).
	btnBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 0)
	addBtn, _ := gtk.ButtonNewWithLabel(m.t("settings.locations.addBtn"))
	addBtn.SetHAlign(gtk.ALIGN_END)
	addBtn.SetSensitive(false)
	btnBox.PackEnd(addBtn, false, false, 0)
	addBox.PackStart(btnBox, false, false, 0)

	cityAutoFilled := false
	suppressEntryChange := false
	searchGeneration := 0
	dialogOpen := true
	locationCtx, cancelLocation := context.WithCancel(context.Background())
	dlg.Connect("destroy", func() {
		dialogOpen = false
		cancelLocation()
	})

	updateAddBtnState := func() {
		n, _ := nameEntry.GetText()
		r, _ := regionEntry.GetText()
		la, _ := latEntry.GetText()
		lo, _ := lonEntry.GetText()
		tz, _ := tzEntry.GetText()
		ready := hasLicense && cityAutoFilled &&
			strings.TrimSpace(n) != "" &&
			strings.TrimSpace(r) != "" &&
			strings.TrimSpace(la) != "" &&
			strings.TrimSpace(lo) != "" &&
			strings.TrimSpace(tz) != ""
		addBtn.SetSensitive(ready)
	}

	unlockLocations := func() {
		hasLicense = m.cfg.HasLicense() && !strings.EqualFold(m.cfg.APIKeyValue(), "free")
		if bannerBox != nil {
			if hasLicense {
				bannerBox.Hide()
			} else {
				bannerBox.Show()
			}
		}
		if !hasLicense {
			cities = config.DefaultCities()
		}
		nameEntry.SetSensitive(hasLicense)
		regionEntry.SetSensitive(hasLicense)
		searchBtn.SetSensitive(hasLicense)
		locateBtn.SetSensitive(hasLicense)
		refreshList()
		updateAddBtnState()
	}

	onManualFieldEdit := func() {
		if suppressEntryChange {
			return
		}
		searchGeneration++
		if cityAutoFilled {
			cityAutoFilled = false
			suppressEntryChange = true
			latEntry.SetText("")
			lonEntry.SetText("")
			tzEntry.SetText("")
			statusLbl.SetText("")
			suppressEntryChange = false
		}
		updateAddBtnState()
	}
	clearCityDetails := func() {
		cityAutoFilled = false
		latEntry.SetText("")
		lonEntry.SetText("")
		tzEntry.SetText("")
		updateAddBtnState()
	}
	nameEntry.Connect("changed", onManualFieldEdit)
	regionEntry.Connect("changed", onManualFieldEdit)

	// Pressing Enter in the city name field triggers Auto-Fill.
	nameEntry.Connect("activate", func() {
		if hasLicense {
			searchBtn.Clicked()
		}
	})

	locateBtn.Connect("clicked", func() {
		if !hasLicense {
			showErrorDialog(dlg, m.t("error.settings.licenseRequired"))
			return
		}
		confirm := gtk.MessageDialogNew(dlg, gtk.DIALOG_MODAL, gtk.MESSAGE_QUESTION, gtk.BUTTONS_YES_NO, "%s", m.t("settings.locations.locatePrivacy"))
		response := confirm.Run()
		confirm.Destroy()
		if response != gtk.RESPONSE_YES {
			return
		}
		searchGeneration++
		generation := searchGeneration
		clearCityDetails()
		statusLbl.SetText(m.t("settings.locations.searching"))
		locateBtn.SetSensitive(false)
		go func() {
			ctx, cancel := context.WithTimeout(locationCtx, 45*time.Second)
			defer cancel()
			result, err := geolocation.Locate(ctx)
			runOnUI(func() {
				if !dialogOpen {
					return
				}
				locateBtn.SetSensitive(hasLicense)
				if generation != searchGeneration {
					return
				}
				if err != nil {
					statusLbl.SetText(fmt.Sprintf(m.t("settings.locations.locateFailed"), err))
					return
				}
				city := result.City
				suppressEntryChange = true
				nameEntry.SetText(city.Name)
				regionEntry.SetText(city.Region)
				latEntry.SetText(strconv.FormatFloat(city.Latitude, 'f', -1, 64))
				lonEntry.SetText(strconv.FormatFloat(city.Longitude, 'f', -1, 64))
				tzEntry.SetText(city.Timezone)
				suppressEntryChange = false
				cityAutoFilled = true
				updateAddBtnState()
				if result.IP {
					statusLbl.SetText(m.t("settings.locations.locateIP"))
				} else {
					statusLbl.SetText("✓ " + city.Name + ", " + city.Region)
				}
			})
		}()
	})

	// Auto-Fill button handler.
	searchBtn.Connect("clicked", func() {
		if !hasLicense {
			showErrorDialog(dlg, m.t("error.settings.licenseRequired"))
			return
		}
		name, _ := nameEntry.GetText()
		name = strings.TrimSpace(name)
		if name == "" {
			showErrorDialog(dlg, m.t("error.settings.cityNameRequiredSearch"))
			return
		}
		apiKey := ""
		if m.cfg.APIConfig != nil {
			apiKey = m.cfg.APIConfig.APIKey
		}
		if apiKey == "" {
			showErrorDialog(dlg, m.t("error.settings.apiKeyRequired"))
			return
		}

		provider := "easyweatherwidget"
		if m.cfg.APIConfig != nil && m.cfg.APIConfig.Provider != "" {
			provider = m.cfg.APIConfig.Provider
		}

		searchGeneration++
		generation := searchGeneration
		clearCityDetails()
		statusLbl.SetText(m.t("settings.locations.searching"))
		searchBtn.SetSensitive(false)

		region, _ := regionEntry.GetText()
		region = strings.TrimSpace(region)

		go func() {
			defer runOnUI(func() {
				if dialogOpen {
					searchBtn.SetSensitive(hasLicense)
				}
			})

			if provider == "easyweatherwidget" && region == "" {
				runOnUI(func() {
					if dialogOpen && generation == searchGeneration {
						statusLbl.SetText(m.t("error.settings.regionRequiredEww"))
					}
				})
				return
			}

			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()

			adapter := remoteapi.NewRemoteAPIAdapter(provider, apiKey)
			city, err := adapter.SearchCity(ctx, name, region)
			if err != nil {
				var se *remoteapi.CitySearchError
				if errors.As(err, &se) && se.Kind == remoteapi.SearchErrRequest {
					reqErr := se.Err
					runOnUI(func() {
						if dialogOpen && generation == searchGeneration {
							statusLbl.SetText(fmt.Sprintf(m.t("error.settings.searchFailed"), reqErr))
						}
					})
					return
				}
				n := name
				runOnUI(func() {
					if dialogOpen && generation == searchGeneration {
						statusLbl.SetText(fmt.Sprintf(m.t("error.settings.noCityFound"), n))
					}
				})
				return
			}

			foundTZ := city.Timezone
			if foundTZ == "" {
				foundTZ = lookupTimezone(city.Latitude, city.Longitude)
			}
			// Do not silently default to UTC: a wrong timezone shows a wrong
			// clock. Leave it empty so Add City stays disabled and the user is told.
			fName, fRegion, fTZ := city.Name, city.Region, foundTZ
			fLat, fLon := city.Latitude, city.Longitude
			runOnUI(func() {
				if !dialogOpen || generation != searchGeneration {
					return
				}
				suppressEntryChange = true
				nameEntry.SetText(fName)
				regionEntry.SetText(fRegion)
				latEntry.SetText(fmt.Sprintf("%f", fLat))
				lonEntry.SetText(fmt.Sprintf("%f", fLon))
				tzEntry.SetText(fTZ)
				suppressEntryChange = false
				cityAutoFilled = true
				updateAddBtnState()
				if fTZ == "" {
					statusLbl.SetText("⚠ " + fName + ", " + fRegion + ": could not determine timezone, city cannot be added")
					return
				}
				statusLbl.SetText("✓ " + fName + ", " + fRegion)
			})
		}()
	})

	addBtn.Connect("clicked", func() {
		if !hasLicense {
			showErrorDialog(dlg, m.t("error.settings.licenseRequired"))
			return
		}
		name, _ := nameEntry.GetText()
		name = strings.TrimSpace(name)
		if name == "" {
			showErrorDialog(dlg, m.t("error.settings.cityNameRequired"))
			return
		}
		region, _ := regionEntry.GetText()
		tzStr, _ := tzEntry.GetText()
		latStr, _ := latEntry.GetText()
		lonStr, _ := lonEntry.GetText()

		newCity := config.CityConfig{
			Name:     name,
			Region:   strings.TrimSpace(region),
			Timezone: strings.TrimSpace(tzStr),
		}
		if lat, err := strconv.ParseFloat(strings.TrimSpace(latStr), 64); err == nil {
			newCity.Latitude = lat
		}
		if lon, err := strconv.ParseFloat(strings.TrimSpace(lonStr), 64); err == nil {
			newCity.Longitude = lon
		}

		maxCities := config.MaxCitiesFree
		if m.cfg.IsPro() {
			maxCities = config.MaxCitiesPro
		}
		if !m.cfg.IsPro() && len(cities) >= config.MaxCitiesFree {
			showProUpgradeDialog(dlg, m, onGoToProvider)
			return
		}
		var tFunc config.TranslateFunc
		if m.lm != nil {
			tFunc = m.lm.T
		}
		result, err := config.AddCityWithLimit(cities, newCity, maxCities, tFunc)
		if err != nil {
			if !m.cfg.IsPro() && len(cities) >= config.MaxCitiesFree {
				showProUpgradeDialog(dlg, m, onGoToProvider)
			} else {
				showErrorDialog(dlg, err.Error())
			}
			return
		}
		cities = result
		searchGeneration++

		// Clear the form and disable Add City until next Auto-Fill.
		suppressEntryChange = true
		nameEntry.SetText("")
		regionEntry.SetText("")
		latEntry.SetText("")
		lonEntry.SetText("")
		tzEntry.SetText("")
		suppressEntryChange = false
		cityAutoFilled = false
		updateAddBtnState()
		statusLbl.SetText("")

		refreshList()
	})

	return outer, func() []config.CityConfig {
		return cities
	}, unlockLocations
}

// lookupTimezone finds the IANA timezone for the given coordinates, with a
// nearby-ring fallback for small/coastal places. Returns "" if unknown.
func lookupTimezone(lat, lon float64) string {
	return gtkLookupTimezone(lat, lon)
}

// gtkLocaleInfo holds display data for a single language option in GTK settings.
type gtkLocaleInfo struct {
	code       string // e.g. "en-GB"
	nativeName string // "English"
	subName    string // "English"
	flagFile   string // "icons/flags/en-GB.png"
}

// gtkLocaleData is the 2-column ordered list of supported languages.
var gtkLocaleData = []gtkLocaleInfo{
	{"en-GB", "English", "English", "icons/flags/en-GB.png"},
	{"es-ES", "Español", "Spanish", "icons/flags/es-ES.png"},
	{"fr-FR", "Français", "French", "icons/flags/fr-FR.png"},
	{"de-DE", "Deutsch", "German", "icons/flags/de-DE.png"},
	{"it-IT", "Italiano", "Italian", "icons/flags/it-IT.png"},
	{"pt-BR", "Português", "Português (BR)", "icons/flags/pt-BR.png"},
	{"nl-NL", "Nederlands", "Dutch", "icons/flags/nl-NL.png"},
	{"pl-PL", "Polski", "Polish", "icons/flags/pl-PL.png"},
	{"tr-TR", "Türkçe", "Turkish", "icons/flags/tr-TR.png"},
	{"ta-IN", "தமிழ்", "Tamil", "icons/flags/ta-IN.png"},
	{"ja-JP", "日本語", "Japanese", "icons/flags/ja-JP.png"},
	{"zh-CN", "中文", "Chinese", "icons/flags/zh-CN.png"},
}

// buildLanguageTab builds the language selection tab.
// Returns the tab widget and a getLocale() function that returns the currently
// selected locale code at call time (used by the Save button).
func buildLanguageTab(m *manager, initialLocale string) (*gtk.Box, func() string) {
	selected := initialLocale
	if selected == "" {
		selected = "en-GB"
	}

	outer, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 10)
	outer.SetMarginTop(12)
	outer.SetMarginStart(12)
	outer.SetMarginEnd(12)
	outer.SetMarginBottom(12)

	// ── Top Header Row ─────────────────────────────────────────
	headerBox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)

	titleLeft, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	globeLbl, _ := gtk.LabelNew("")
	globeLbl.SetMarkup("<span font_size='14000' foreground='#38bdf8'>🌐</span>")
	titleLeft.PackStart(globeLbl, false, false, 0)

	titleLbl, _ := gtk.LabelNew("")
	titleLbl.SetMarkup(fmt.Sprintf("<span font_size='12500' font_weight='bold' foreground='#f8fafc'>%s</span>", glib.MarkupEscapeText(m.t("settings.language.title"))))
	titleLeft.PackStart(titleLbl, false, false, 0)
	headerBox.PackStart(titleLeft, false, false, 0)

	badgeLbl, _ := gtk.LabelNew(fmt.Sprintf("%d LANGUAGES", len(gtkLocaleData)))
	badgeSc, _ := badgeLbl.GetStyleContext()
	badgeSc.AddClass("lang-badge")
	headerBox.PackEnd(badgeLbl, false, false, 0)

	outer.PackStart(headerBox, false, false, 0)

	sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	outer.PackStart(sep, false, false, 4)

	// CSS for language buttons — badges and selection highlight.
	langCSS := `
.lang-pill {
    border-radius: 10px;
    padding: 6px 12px;
    border: 1.5px solid rgba(255, 255, 255, 0.08);
    background: rgba(30, 41, 59, 0.75);
    min-width: 175px;
    min-height: 48px;
    transition: all 0.15s ease-in-out;
}
.lang-pill:hover {
    background: rgba(51, 65, 85, 0.85);
    border-color: rgba(255, 255, 255, 0.25);
}
.lang-pill-selected {
    border: 2px solid #38bdf8;
    background: rgba(14, 165, 233, 0.18);
}
.lang-pill-selected:hover {
    background: rgba(14, 165, 233, 0.25);
    border-color: #38bdf8;
}
.lang-badge {
    border-radius: 12px;
    padding: 3px 10px;
    background: rgba(14, 165, 233, 0.15);
    border: 1px solid rgba(56, 189, 248, 0.4);
    color: #38bdf8;
    font-weight: bold;
    font-size: 11px;
}
`
	langProvider, _ := gtk.CssProviderNew()
	langProvider.LoadFromData(langCSS)

	// Apply CSS to badge
	badgeSc.AddProvider(langProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)

	// 2-column grid using a gtk.Grid.
	grid, _ := gtk.GridNew()
	grid.SetRowSpacing(8)
	grid.SetColumnSpacing(10)
	grid.SetHExpand(true)

	// Keep a reference to every button so we can toggle selection CSS.
	type btnRef struct {
		btn      *gtk.Button
		nameLbl  *gtk.Label
		checkLbl *gtk.Label
		code     string
		native   string
	}
	var buttons []btnRef

	var rebuildSelection func()

	for i, loc := range gtkLocaleData {
		loc := loc // capture
		col := i % 2
		row := i / 2

		btn, _ := gtk.ButtonNew()
		btn.SetRelief(gtk.RELIEF_NONE)
		btn.SetHExpand(true)

		// Inner horizontal layout
		hbox, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 10)
		hbox.SetMarginStart(4)
		hbox.SetMarginEnd(4)
		hbox.SetMarginTop(4)
		hbox.SetMarginBottom(4)

		// Flag image
		flagImg, _ := gtk.ImageNew()
		flagBytes, err := assets.Icons.ReadFile(loc.flagFile)
		if err == nil && len(flagBytes) > 0 {
			loader, err := gdk.PixbufLoaderNew()
			if err == nil {
				loader.Write(flagBytes)
				loader.Close()
				pb, err := loader.GetPixbuf()
				if err == nil && pb != nil {
					scaled, err := pb.ScaleSimple(34, 22, gdk.INTERP_BILINEAR)
					if err == nil && scaled != nil {
						flagImg.SetFromPixbuf(scaled)
					} else {
						flagImg.SetFromPixbuf(pb)
					}
				}
			}
		}
		hbox.PackStart(flagImg, false, false, 0)

		// Text vertical box
		vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 1)
		vbox.SetHAlign(gtk.ALIGN_START)

		nameLbl, _ := gtk.LabelNew("")
		nameLbl.SetHAlign(gtk.ALIGN_START)
		vbox.PackStart(nameLbl, false, false, 0)

		subLbl, _ := gtk.LabelNew("")
		subLbl.SetMarkup(fmt.Sprintf("<span font_size='8500' foreground='#94a3b8'>%s</span>", glib.MarkupEscapeText(loc.subName)))
		subLbl.SetHAlign(gtk.ALIGN_START)
		vbox.PackStart(subLbl, false, false, 0)

		hbox.PackStart(vbox, true, true, 0)

		// Checkmark label on right
		checkLbl, _ := gtk.LabelNew("")
		checkLbl.SetHAlign(gtk.ALIGN_END)
		hbox.PackEnd(checkLbl, false, false, 0)

		btn.Add(hbox)

		// Apply base CSS class.
		sc, _ := btn.GetStyleContext()
		sc.AddProvider(langProvider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		sc.AddClass("lang-pill")

		buttons = append(buttons, btnRef{
			btn:      btn,
			nameLbl:  nameLbl,
			checkLbl: checkLbl,
			code:     loc.code,
			native:   loc.nativeName,
		})

		btnCode := loc.code
		btn.Connect("clicked", func() {
			selected = btnCode
			rebuildSelection()
		})

		grid.Attach(btn, col, row, 1, 1)
	}

	// rebuildSelection updates the CSS selected class and label styles on all buttons.
	rebuildSelection = func() {
		for _, ref := range buttons {
			sc, _ := ref.btn.GetStyleContext()
			if ref.code == selected {
				sc.AddClass("lang-pill-selected")
				ref.nameLbl.SetMarkup(fmt.Sprintf("<span font_weight='bold' font_size='11000' foreground='#38bdf8'>%s</span>", glib.MarkupEscapeText(ref.native)))
				ref.checkLbl.SetMarkup("<span font_weight='bold' font_size='13000' foreground='#38bdf8'>✓</span>")
			} else {
				sc.RemoveClass("lang-pill-selected")
				ref.nameLbl.SetMarkup(fmt.Sprintf("<span font_weight='bold' font_size='11000' foreground='#f8fafc'>%s</span>", glib.MarkupEscapeText(ref.native)))
				ref.checkLbl.SetMarkup("")
			}
		}
	}
	rebuildSelection() // set initial selection

	outer.PackStart(grid, false, false, 0)

	return outer, func() string { return selected }
}

// buildAboutTab creates the About tab showing app info, telemetry opt-out, and links.
func buildAboutTab(m *manager) (*gtk.Box, func() bool) {
	vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 12)
	vbox.SetMarginTop(20)
	vbox.SetMarginStart(20)
	vbox.SetMarginEnd(20)

	// App name heading.
	appNameLbl, _ := gtk.LabelNew("")
	appNameLbl.SetMarkup("<span font_size='xx-large' font_weight='bold'>" + glib.MarkupEscapeText(m.t("settings.about.appName")) + "</span>")
	appNameLbl.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(appNameLbl, false, false, 0)

	// Version.
	versionLbl, _ := gtk.LabelNew("")
	// Strip markdown bold markers from the i18n string ("**Version:** 1.0.6" → "Version: 1.0.6").
	versionText := m.t("settings.about.version")
	versionText = strings.ReplaceAll(versionText, "**", "")
	versionLbl.SetText(versionText)
	versionLbl.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(versionLbl, false, false, 0)

	sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep, false, false, 4)

	// Description.
	descLbl, _ := gtk.LabelNew(m.t("settings.about.description"))
	descLbl.SetHAlign(gtk.ALIGN_START)
	descLbl.SetLineWrap(true)
	descLbl.SetMaxWidthChars(70)
	vbox.PackStart(descLbl, false, false, 0)

	sep2, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep2, false, false, 4)

	// Start-with-system toggle (moved here from the Data Provider tab).
	autostartCheck, _ := gtk.CheckButtonNewWithLabel(m.t("settings.startup.autostart"))
	autostartCheck.SetActive(isAutoStartEnabled())
	autostartCheck.Connect("toggled", func() {
		if err := setAutoStartEnabled(autostartCheck.GetActive()); err != nil {
			autostartCheck.SetActive(isAutoStartEnabled())
		}
	})
	vbox.PackStart(autostartCheck, false, false, 0)

	sep3, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep3, false, false, 4)

	// Anonymous telemetry opt-out section.
	telemetryTitleLbl, _ := gtk.LabelNew("")
	telemetryTitleLbl.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.about.telemetry.title")) + "</b>")
	telemetryTitleLbl.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(telemetryTitleLbl, false, false, 0)

	telemetryOptOutCheck, _ := gtk.CheckButtonNewWithLabel(m.t("settings.about.telemetry.optOut"))
	telemetryOptOutCheck.SetActive(m.cfg.TelemetryOptOut)
	vbox.PackStart(telemetryOptOutCheck, false, false, 0)

	telemetryDescLbl, _ := gtk.LabelNew(m.t("settings.about.telemetry.description"))
	telemetryDescLbl.SetHAlign(gtk.ALIGN_START)
	telemetryDescLbl.SetXAlign(0)
	telemetryDescLbl.SetLineWrap(true)
	telemetryDescLbl.SetMaxWidthChars(70)
	vbox.PackStart(telemetryDescLbl, false, false, 0)

	sep4, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(sep4, false, false, 4)

	// Links on a single horizontal row, shown by name only (no raw URLs).
	linksRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	linksRow.SetHAlign(gtk.ALIGN_START)
	links := []struct{ label, url string }{
		{m.t("settings.windows.website"), "https://easysmartapps.co.uk/weatherwidget"},
		{m.t("settings.windows.manual"), "https://easysmartapps.co.uk/weatherwidget-manual"},
		{m.t("settings.windows.environmental"), "https://easysmartapps.co.uk/weatherwidget-environmental"},
		{m.t("settings.windows.support"), "https://easysmartapps.co.uk/contact"},
		{"GitHub", "https://github.com/gcclinux/WeatherWidget"},
	}
	for i, l := range links {
		if i > 0 {
			dot, _ := gtk.LabelNew("•")
			linksRow.PackStart(dot, false, false, 0)
		}
		btn, _ := gtk.LinkButtonNewWithLabel(l.url, l.label)
		btn.SetTooltipText("")
		linksRow.PackStart(btn, false, false, 0)
	}
	vbox.PackStart(linksRow, false, false, 0)

	return vbox, func() bool { return telemetryOptOutCheck.GetActive() }
}

// buildTickerTab builds the Ticker Settings tab: enable switch, multi-select
// health profiles, alerts & news feed toggles and per-pollutant ticker toggles.
// The whole tab is Pro-only. It returns the tab, an apply func that writes the
// tab's state onto a PollutionFields value, and an unlock func that enables the
// controls live once a Pro key has been saved.
func buildTickerTab(m *manager, getViewMode func() config.ViewMode) (*gtk.Box, func(*config.PollutionFields) *config.PollutionFields, func()) {
	vbox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 10)
	vbox.SetMarginTop(12)
	vbox.SetMarginStart(8)
	vbox.SetMarginEnd(8)

	title, _ := gtk.LabelNew("")
	title.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.ticker.title")) + "</b>")
	title.SetHAlign(gtk.ALIGN_START)
	vbox.PackStart(title, false, false, 0)

	subtitle, _ := gtk.LabelNew(m.t("settings.ticker.subtitle"))
	subtitle.SetHAlign(gtk.ALIGN_START)
	subtitle.SetXAlign(0)
	subtitle.SetLineWrap(true)
	vbox.PackStart(subtitle, false, false, 0)

	// Use the raw saved fields: GetPollutionFields normalises TickerProfile and
	// would turn an explicit "none" (no profile) back into "everyday".
	pf := m.cfg.PollutionFields
	if pf == nil {
		pf = config.DefaultPollutionFields()
	}
	isPro := m.cfg.IsPro()

	newCheck := func(key string, active bool) *gtk.CheckButton {
		c, _ := gtk.CheckButtonNewWithLabel(m.t(key))
		c.SetActive(active)
		c.SetSensitive(isPro)
		return c
	}
	section := func(key string) {
		sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
		vbox.PackStart(sep, false, false, 4)
		lbl, _ := gtk.LabelNew("")
		lbl.SetMarkup("<b>" + glib.MarkupEscapeText(m.t(key)) + "</b>")
		lbl.SetHAlign(gtk.ALIGN_START)
		vbox.PackStart(lbl, false, false, 0)
	}
	newGrid := func() *gtk.Grid {
		g, _ := gtk.GridNew()
		g.SetRowSpacing(8)
		g.SetColumnSpacing(16)
		g.SetMarginStart(4)
		vbox.PackStart(g, false, false, 0)
		return g
	}

	chkEnable := newCheck("settings.ticker.enable", pf.ShowTicker)
	vbox.PackStart(chkEnable, false, false, 0)

	// Health profiles (multi-select; capped at 2 in Health & Air Quality view).
	profSep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	vbox.PackStart(profSep, false, false, 4)
	profHeaderRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 12)
	profTitleLbl, _ := gtk.LabelNew("")
	profTitleLbl.SetMarkup("<b>" + glib.MarkupEscapeText(m.t("settings.ticker.profilesTitle")) + "</b>")
	profTitleLbl.SetHAlign(gtk.ALIGN_START)
	healthProfCountLbl, _ := gtk.LabelNew("")
	healthProfCountLbl.SetNoShowAll(true)
	healthProfCountLbl.SetTooltipText("Health & Air Quality view displays up to 2 profiles. Deselect one to choose another.")
	profHeaderRow.PackStart(profTitleLbl, false, false, 0)
	profHeaderRow.PackStart(healthProfCountLbl, false, false, 0)
	vbox.PackStart(profHeaderRow, false, false, 0)
	selected := map[config.TickerProfile]bool{}
	for _, p := range pf.SelectedProfiles() {
		selected[p] = true
	}
	profileDefs := []struct {
		profile config.TickerProfile
		key     string
	}{
		{config.TickerProfileEveryday, "settings.pollution.profile.everyday"},
		{config.TickerProfileActive, "settings.pollution.profile.active"},
		{config.TickerProfileFamily, "settings.pollution.profile.family"},
		{config.TickerProfileSensitive, "settings.pollution.profile.sensitive"},
		{config.TickerProfileVentilation, "settings.pollution.profile.ventilation"},
	}
	profileChecks := make([]*gtk.CheckButton, len(profileDefs))
	gProfiles := newGrid()
	for i, d := range profileDefs {
		profileChecks[i] = newCheck(d.key, selected[d.profile])
		gProfiles.Attach(profileChecks[i], i%2, i/2, 1, 1)
	}

	// Alerts & news feed.
	section("settings.ticker.feedTitle")
	chkAlert := newCheck("settings.ticker.alert", pf.TickerAlert)
	chkToday := newCheck("settings.ticker.newsToday", pf.TickerNewsToday)
	chkPrecip := newCheck("settings.ticker.newsPrecip", pf.TickerNewsPrecip)
	chkTomorrow := newCheck("settings.ticker.newsTomorrow", pf.TickerNewsTomorrow)
	chkTips := newCheck("settings.ticker.weatherTips", pf.TickerWeatherTips)
	gFeed := newGrid()
	for i, c := range []*gtk.CheckButton{chkAlert, chkToday, chkPrecip, chkTomorrow, chkTips} {
		gFeed.Attach(c, i%2, i/2, 1, 1)
	}

	// Air quality & pollution metrics.
	section("settings.ticker.pollutantsTitle")
	chkAQI := newCheck("settings.pollution.aqi", pf.TickerAQI)
	chkPM25 := newCheck("settings.pollution.pm2_5", pf.TickerPM25)
	chkPM10 := newCheck("settings.pollution.pm10", pf.TickerPM10)
	chkO3 := newCheck("settings.pollution.o3", pf.TickerO3)
	chkNO2 := newCheck("settings.pollution.no2", pf.TickerNO2)
	chkSO2 := newCheck("settings.pollution.so2", pf.TickerSO2)
	chkCO := newCheck("settings.pollution.co", pf.TickerCO)
	chkNO := newCheck("settings.pollution.no", pf.TickerNO)
	chkNH3 := newCheck("settings.pollution.nh3", pf.TickerNH3)
	gPoll := newGrid()
	for i, c := range []*gtk.CheckButton{chkAQI, chkPM25, chkPM10, chkO3, chkNO2, chkSO2, chkCO, chkNO, chkNH3} {
		gPoll.Attach(c, i%2, i/2, 1, 1)
	}

	// Pro note.
	noteBox, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 4)
	noteCSS, _ := gtk.CssProviderNew()
	_ = noteCSS.LoadFromData(`
.pro-note-box {
    border-radius: 8px;
    padding: 8px 12px;
    background: rgba(14, 165, 233, 0.1);
    border: 1px solid rgba(56, 189, 248, 0.35);
}
`)
	if sc, err := noteBox.GetStyleContext(); err == nil {
		sc.AddProvider(noteCSS, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
		sc.AddClass("pro-note-box")
	}
	note, _ := gtk.LabelNew("")
	note.SetMarkup(fmt.Sprintf("<span foreground='#38bdf8' font_size='9500'>%s</span>", glib.MarkupEscapeText(m.t("settings.pollution.proRequired"))))
	note.SetHAlign(gtk.ALIGN_START)
	note.SetLineWrap(true)
	noteBox.PackStart(note, true, true, 0)
	vbox.PackStart(noteBox, false, false, 8)

	feedChecks := []*gtk.CheckButton{chkAlert, chkToday, chkPrecip, chkTomorrow, chkTips}
	pollChecks := []*gtk.CheckButton{chkAQI, chkPM25, chkPM10, chkO3, chkNO2, chkSO2, chkCO, chkNO, chkNH3}
	profileBaseLabels := make([]string, len(profileDefs))
	for i, d := range profileDefs {
		profileBaseLabels[i] = m.t(d.key)
	}

	unlock := func() {
		pro := m.cfg.IsPro()
		isHealth := getViewMode != nil && getViewMode() == config.ViewModeHealth
		healthTip := ""
		if isHealth {
			healthTip = "Not used in Health & Air Quality view."
		}

		chkEnable.SetSensitive(pro && !isHealth)
		chkEnable.SetTooltipText(healthTip)
		for _, c := range feedChecks {
			c.SetSensitive(pro && !isHealth)
			c.SetTooltipText(healthTip)
		}
		for _, c := range pollChecks {
			c.SetSensitive(pro && !isHealth)
			c.SetTooltipText(healthTip)
		}

		profCount := 0
		for _, c := range profileChecks {
			if c.GetActive() {
				profCount++
			}
		}
		healthProfCountLbl.SetText(fmt.Sprintf("%d / 2", profCount))
		healthProfCountLbl.SetVisible(isHealth)

		profSel := 0
		for i, c := range profileChecks {
			checked := c.GetActive()
			if checked {
				profSel++
			}
			overflow := isHealth && checked && profSel > 2
			atLimit := isHealth && !checked && profCount >= 2
			c.SetSensitive(pro && !atLimit)
			c.SetLabel(profileBaseLabels[i])
			c.SetTooltipText("")
			if overflow {
				c.SetLabel(profileBaseLabels[i] + " !")
				c.SetTooltipText("Selected, but Health & Air Quality view displays up to 2 profiles.")
			} else if atLimit {
				c.SetTooltipText("Health & Air Quality view displays up to 2 profiles. Deselect one to choose another.")
			}
		}
	}
	for _, c := range profileChecks {
		c.Connect("toggled", unlock)
	}
	unlock()

	apply := func(out *config.PollutionFields) *config.PollutionFields {
		res := *out
		res.ShowTicker = chkEnable.GetActive()
		res.ProfileEveryday = profileChecks[0].GetActive()
		res.ProfileActive = profileChecks[1].GetActive()
		res.ProfileFamily = profileChecks[2].GetActive()
		res.ProfileSensitive = profileChecks[3].GetActive()
		res.ProfileVentilation = profileChecks[4].GetActive()
		if res.ProfileEveryday || res.ProfileActive || res.ProfileFamily || res.ProfileSensitive || res.ProfileVentilation {
			res.TickerProfile = "custom"
		} else {
			res.TickerProfile = "none"
		}
		res.TickerAlert = chkAlert.GetActive()
		res.TickerNewsToday = chkToday.GetActive()
		res.TickerNewsPrecip = chkPrecip.GetActive()
		res.TickerNewsTomorrow = chkTomorrow.GetActive()
		res.TickerWeatherTips = chkTips.GetActive()
		res.TickerAQI = chkAQI.GetActive()
		res.TickerPM25 = chkPM25.GetActive()
		res.TickerPM10 = chkPM10.GetActive()
		res.TickerO3 = chkO3.GetActive()
		res.TickerNO2 = chkNO2.GetActive()
		res.TickerSO2 = chkSO2.GetActive()
		res.TickerCO = chkCO.GetActive()
		res.TickerNO = chkNO.GetActive()
		res.TickerNH3 = chkNH3.GetActive()
		return &res
	}
	return vbox, apply, unlock
}
