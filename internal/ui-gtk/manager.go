//go:build linux

// Package uitk implements a native GTK3 UI for WeatherWidget on Linux.
// It reuses all business-logic packages (config, weather, scheduler, i18n, etc.)
// and provides true per-widget background transparency via GTK's RGBA visual.
package uitk

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"

	"weatherwidget/internal/config"
	"weatherwidget/internal/guard"
	"weatherwidget/internal/i18n"
	"weatherwidget/internal/power"
	"weatherwidget/internal/scheduler"
	"weatherwidget/internal/telemetry"
	"weatherwidget/internal/weather"
	"weatherwidget/internal/weather/remoteapi"
)

// isBugCondition returns true when the runtime environment matches the
// confirmed XWayland window-positioning bug trigger:
//   - GDK is forced to the X11 backend (GDK_BACKEND=x11 or x11 is active), AND
//   - the desktop session is actually Wayland (WAYLAND_DISPLAY is set or
//     XDG_SESSION_TYPE == "wayland"), AND
//   - a custom window position is configured (customX / customY are non-nil).
//
// When this condition holds, all three X11 positioning mechanisms used by the
// app (WM_NORMAL_HINTS USPosition, _NET_MOVERESIZE_WINDOW, gtk.Window.Move via
// XWayland) are silently discarded by GNOME Mutter, and the window lands at
// the compositor-chosen position (0, 0) instead of the configured coordinates.
//
// This function is package-level so it can be called from tests without
// constructing a full manager.
func isBugCondition(gdkBackend, waylandDisplay, xdgSessionType string, customX, customY *int) bool {
	backendIsX11 := gdkBackend == "x11"
	sessionIsWayland := waylandDisplay != "" || xdgSessionType == "wayland"
	hasCustomPosition := customX != nil && customY != nil
	return backendIsX11 && sessionIsWayland && hasCustomPosition
}

// isWayland returns true when the current desktop session is a Wayland session.
// It checks the two canonical environment variables:
//   - WAYLAND_DISPLAY: set by the Wayland compositor (e.g. wayland-0)
//   - XDG_SESSION_TYPE: set by the login manager to "wayland" on Wayland sessions
func isWayland() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
}

// t returns the translated string for the given i18n key.
// Falls back to the key itself if no locale manager is set.
func (m *manager) t(key string) string {
	if m.lm != nil {
		return m.lm.T(key)
	}
	return key
}

// tFmt returns a translated string formatted with fmt.Sprintf-style args.
func (m *manager) tFmt(key string, args ...interface{}) string {
	tmpl := m.t(key)
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

// Run initialises GTK, sets up all application components, and starts the
// GTK main loop. It does not return until the application exits.
func Run(appDataDir string, openSettings bool) {
	ensureGDKBackend()

	gtk.Init(nil)

	// Install the centralized UI dispatcher on the main thread before any
	// worker goroutines start scheduling work. All cross-thread UI updates go
	// through runOnUI, which avoids the cgoCheckPointer stack-adjustment crash
	// that repeated glib.IdleAdd calls from worker goroutines triggered.
	InitUIDispatcher()

	m := newManager(appDataDir)
	if err := m.start(openSettings); err != nil {
		log.Fatalf("weatherwidget-gtk: %v", err)
	}

	gtk.Main()
}

// manager wires together all application components: config, weather, i18n,
// scheduler, UI windows, and the system tray.
type manager struct {
	appDataDir string
	cfgSvc     *config.ConfigService
	cfg        *config.Config
	lm         *i18n.LocaleManager
	weather    *weather.WeatherService
	sched      *scheduler.RefreshScheduler
	guard      *guard.SingleInstanceGuard

	win    *gtk.Window // main transparent widget window
	panels []panelView // active city panels (enhanced or simple, per viewMode)

	viewMode config.ViewMode // "enhanced" or "simple" layout

	noBackground bool   // whether panels show without background
	opacity      int    // 25 / 50 / 75 / 100
	css          string // current CSS applied to the window

	// Font sizes for the three widget sections (px). Zero means use default.
	fontSizeCityTime   int
	fontSizeTempIcon   int
	fontSizeConditions int

	positioned    bool
	useLayerShell bool
}

func newManager(appDataDir string) *manager {
	return &manager{appDataDir: appDataDir}
}

func (m *manager) start(openSettings bool) error {
	// Single-instance guard.
	g, err := guard.NewSingleInstanceGuard("WeatherWidget-GTK")
	if err != nil {
		return err
	}
	m.guard = g

	// Load config.
	m.cfgSvc = config.NewConfigService(m.appDataDir)
	log.Printf("config path: %s", m.cfgSvc.ConfigPath())
	cfg, err := m.cfgSvc.Load()
	if err != nil {
		cfg = config.DefaultConfig()
	}
	if strings.EqualFold(cfg.APIKeyValue(), "free") {
		cfg.Cities = config.DefaultCities()
	}
	m.cfg = cfg
	if cfg.CustomX != nil && cfg.CustomY != nil {
		log.Printf("config loaded: customX=%d customY=%d", *cfg.CustomX, *cfg.CustomY)
	} else {
		log.Printf("config loaded: no customX/customY (will use corner: %s)", cfg.CornerPosition)
	}
	m.opacity = cfg.Opacity
	if m.opacity == 0 {
		m.opacity = 100
	}
	m.noBackground = cfg.NoBackground
	m.viewMode = config.NormalizeViewMode(cfg.ViewMode)
	if m.viewMode == config.ViewModeHealth && !cfg.AllowsHealthView() {
		m.viewMode = config.ViewModeEnhanced
	}
	m.fontSizeCityTime = cfg.GetFontSizeCityTime()
	m.fontSizeTempIcon = cfg.GetFontSizeTempIcon()
	m.fontSizeConditions = cfg.GetFontSizeConditions()

	// Locale manager.
	lm, err := i18n.NewLocaleManager(i18n.LocaleFS)
	if err != nil {
		log.Printf("locale manager error: %v", err)
	} else {
		if cfg.Locale != "" {
			_ = lm.SetLocale(cfg.Locale)
		}
		m.lm = lm
	}

	// Weather provider + service.
	provider := m.buildProvider(cfg)
	m.weather = weather.NewWeatherService(provider)

	// Build main widget window.
	if err := m.buildWindow(); err != nil {
		return err
	}
	// Position is applied via "map-event" after the window is shown by the WM.

	// Setup system tray (best-effort).
	// Deferred via TimeoutAdd so the tray menu is created after gtk.Main()
	// is running. Building and attaching the AppIndicator menu before the
	// main loop starts means the menu widgets are never realized; when the
	// GNOME Shell SNI extension opens the menu it sees unrealized widgets
	// and renders a blank box. Running inside a timeout source guarantees the
	// main loop is active and GTK has processed at least one iteration, so
	// all menu item label widgets are properly realized before the indicator
	// is shown to the host.
	glib.TimeoutAdd(uint(500), func() bool {
		setupTray(m)
		return false // run once
	})

	// Scheduler — must be initialised before openSettings so that saving
	// from the settings dialog can call m.sched.SetInterval() safely.
	interval := time.Duration(cfg.RefreshInterval) * time.Minute
	m.sched = scheduler.NewRefreshScheduler(interval, m.weather)
	m.sched.SetCities(cfg.Cities)
	m.sched.SetOnUpdate(func(results []weather.WeatherResult) {
		// Dispatch through the centralized main-thread queue instead of calling
		// glib.IdleAdd from the scheduler goroutine (see uidispatch.go).
		r := results
		runOnUI(func() { m.handleWeatherUpdate(r) })
	})
	m.sched.SetOnError(func(city string, err error) {
		log.Printf("weather error for %s: %v", city, err)
	})
	m.sched.Start()
	go m.sendStartupTelemetry()

	if openSettings {
		m.openSettings()
	}

	// Listen for power-resume events.
	go func() {
		for range power.ResumeNotifier() {
			m.sched.FetchNow()
		}
	}()

	return nil
}

// buildWindow creates the transparent borderless main window and populates it
// with one cityPanel per configured city.
func (m *manager) buildWindow() error {
	win, err := gtk.WindowNew(gtk.WINDOW_TOPLEVEL)
	if err != nil {
		return err
	}
	m.win = win

	win.SetTitle("EasyAtmos")
	win.SetDecorated(false)
	win.SetSkipTaskbarHint(true)
	win.SetSkipPagerHint(true)
	win.SetKeepBelow(true) // stay behind all normal windows
	win.SetResizable(false)
	win.SetAppPaintable(true)
	if isDeepin() {
		// On Deepin (KWin) GTK does not pick an RGBA visual on its own, so the
		// window is opaque; request it explicitly before the window is realized.
		enableRGBA(win)
	}

	// Use NORMAL type — UTILITY and DIALOG types cause Mutter to own placement.
	// Positioning is achieved through USPosition hints + repeated XMoveWindow calls.
	win.SetTypeHint(gdk.WINDOW_TYPE_HINT_NORMAL)

	// Window decorations are always hidden — the widget is a frameless
	// desktop overlay, so only the weather content is ever visible.
	removeDecorations(win)

	// CSS provider — sets transparent window background and panel styles.
	m.applyCSS()

	// Panel container. Enhanced view stacks city cards vertically (one under
	// another); Simple view lays them out side-by-side (one column per city),
	// matching the classic layout.
	simple := m.viewMode == config.ViewModeSimple
	orientation := gtk.ORIENTATION_VERTICAL
	if simple {
		orientation = gtk.ORIENTATION_HORIZONTAL
	}
	vbox, err := gtk.BoxNew(orientation, 3)
	if err != nil {
		return err
	}
	vbox.SetName("panelbox")

	cities := m.cfg.Cities
	if len(cities) == 0 {
		cities = config.DefaultCities()
	}
	m.panels = make([]panelView, 0, len(cities))
	for _, city := range cities {
		var p panelView
		switch m.viewMode {
		case config.ViewModeSimple:
			sp, err := newSimpleCityPanel(city.Name, city.Region, city.Timezone, m.lm)
			if err != nil {
				log.Printf("failed to create simple panel for %s: %v", city.Name, err)
				continue
			}
			p = sp
		case config.ViewModeHealth:
			hp, err := newHealthCityPanel(city.Name, city.Region, city.Timezone, m.lm)
			if err != nil {
				log.Printf("failed to create health panel for %s: %v", city.Name, err)
				continue
			}
			p = hp
		default:
			ep, err := newCityPanel(city.Name, city.Region, city.Timezone, m.lm)
			if err != nil {
				log.Printf("failed to create panel for %s: %v", city.Name, err)
				continue
			}
			p = ep
		}
		p.setNoBackground(m.noBackground)
		p.setTintAlpha(panelAlpha(m.opacity, m.noBackground))
		p.applyDisplayFields(m.cfg.GetDisplayFields())
		p.applyPollutionRows(m.cfg.GetPollutionFields())
		p.setTimeDateFormat(m.cfg.TimeFormat, m.cfg.DateFormat)
		p.setIconSize(96)
		vbox.PackStart(p.rootBox(), false, false, 0)
		m.panels = append(m.panels, p)
	}

	win.Add(vbox)

	// Connect draw signal to paint the window background: fully transparent
	// window, then one rounded semi-transparent rectangle per card. Painting
	// the card background here (rather than only via CSS) guarantees a single,
	// uniform tint behind everything in the card — including the weather
	// icon's transparent PNG pixels — so the icon area matches the rest of the
	// card instead of revealing the desktop.
	// gotk3 resolves the instance to its most specific Go type (*gtk.Window),
	// so the callback's first arg must be *gtk.Window, not *gtk.Widget.
	win.Connect("draw", func(w *gtk.Window, cr *cairoContext) {
		paintTransparent(cr)
		m.paintCards(cr)
	})

	wayland := !isX11Backend()
	useLayerShell := wayland && layerShellBuilt && layerShellSupported()
	m.useLayerShell = useLayerShell
	log.Printf("GTK positioning: GDK_BACKEND=%q wayland=%t layer-shell=%t", os.Getenv("GDK_BACKEND"), wayland, useLayerShell)
	if wayland && !useLayerShell {
		log.Print("GTK positioning: native Wayland cannot place the widget; enable XWayland or use a layer-shell build")
	}

	// Compute target position once.
	var posX, posY int
	if m.cfg.CustomX != nil && m.cfg.CustomY != nil {
		posX, posY = *m.cfg.CustomX, *m.cfg.CustomY
	} else {
		pw, ph := m.panelSize()
		posX, posY = cornerToXY(m.cfg.CornerPosition, m.cfg.MonitorIndex, pw, ph)
	}

	// Set event mask before realize.
	win.SetEvents(int(gdk.BUTTON_PRESS_MASK | gdk.BUTTON_RELEASE_MASK | gdk.POINTER_MOTION_MASK))

	// layer-shell must be initialised before the window is realized.
	if useLayerShell {
		layerShellInit(win)
		anchorLeft, anchorTop, mX, mY := m.layerShellAnchorMargins(posX, posY)
		layerShellPosition(win, anchorLeft, anchorTop, mX, mY)
	}

	// Phase 1: realize → (X11 hints/move on X11 only) → move → show.
	win.Realize()
	if !wayland {
		x11SetPositionHint(win, posX, posY)
		x11MoveWindow(win, posX, posY)
	}
	m.applyPosition()

	switch {
	case useLayerShell:
		// Native Wayland via layer-shell: position is set through anchors +
		// margins (above). The compositor places the window on map; there is no
		// win.Move() dance to perform. Mark positioned once mapped.
		win.Connect("map-event", func(_ *gtk.Window, _ *gdk.Event) bool {
			glib.TimeoutAdd(100, func() bool {
				m.applyPosition()
				return false
			})
			m.positioned = true
			return false
		})
	case wayland:
		win.Move(posX, posY)
		win.Connect("map-event", func(_ *gtk.Window, _ *gdk.Event) bool {
			m.win.Move(posX, posY)
			m.positioned = true
			return false
		})
	default:
		// Phase 2 (X11 only): after map, force position with repeated XMoveWindow.
		win.Connect("map-event", func(_ *gtk.Window, _ *gdk.Event) bool {
			x11MoveWindow(m.win, posX, posY)
			glib.TimeoutAdd(100, func() bool {
				m.applyPosition()
				return false
			})
			glib.TimeoutAdd(400, func() bool {
				x, y := m.targetPosition()
				m.movePosition(x, y)
				x11NetMoveWindow(m.win, x, y)
				return false
			})
			glib.TimeoutAdd(1000, func() bool {
				m.applyPosition()
				m.positioned = true
				return false
			})
			return false
		})
	}

	// Drag-to-reposition: left-click drag moves the window.
	enableDrag(win, m.movePosition, func(x, y int) {
		m.saveCustomPosition(x, y)
	})
	if isX11Backend() {
		var configureGeneration uint64
		var previousWidth, previousHeight int
		var resized bool
		win.Connect("configure-event", func(_ *gtk.Window, event *gdk.Event) bool {
			configure := gdk.EventConfigureNewFromEvent(event)
			width, height := configure.Width(), configure.Height()
			if previousWidth > 0 && (width != previousWidth || height != previousHeight) {
				resized = true
			}
			previousWidth, previousHeight = width, height
			if !m.positioned {
				resized = false
				return false
			}
			configureGeneration++
			generation := configureGeneration
			glib.TimeoutAdd(250, func() bool {
				if generation != configureGeneration || m.win != win || !m.positioned {
					return false
				}
				if resized && m.cfg.CustomX == nil && m.cfg.CustomY == nil {
					resized = false
					m.applyPosition()
					return false
				}
				resized = false
				x, y := win.GetPosition()
				targetX, targetY := m.targetPosition()
				if x != targetX || y != targetY {
					m.saveCustomPosition(x, y)
				}
				return false
			})
			return false
		})
	}

	// Right-click context menu: provides access to Settings and Quit without
	// requiring a system tray icon (which needs an SNI host / GNOME extension).
	win.Connect("button-press-event", func(_ *gtk.Window, ev *gdk.Event) bool {
		btn := gdk.EventButtonNewFromEvent(ev)
		if btn.Button() != 3 {
			return false
		}
		menu, err := gtk.MenuNew()
		if err != nil {
			return false
		}
		refreshItem, _ := gtk.MenuItemNewWithLabel(m.t("tray.refresh"))
		refreshItem.Connect("activate", func() {
			runOnUI(func() { m.manualRefresh() })
		})
		menu.Append(refreshItem)

		settingsItem, _ := gtk.MenuItemNewWithLabel(m.t("tray.settings"))
		settingsItem.Connect("activate", func() {
			runOnUI(func() { m.openSettings() })
		})
		menu.Append(settingsItem)

		supportItem, _ := gtk.MenuItemNewWithLabel(m.t("tray.support"))
		supportItem.Connect("activate", func() {
			openURL("https://easysmartapps.co.uk/contact")
		})
		menu.Append(supportItem)

		sep, _ := gtk.SeparatorMenuItemNew()
		menu.Append(sep)

		quitItem, _ := gtk.MenuItemNewWithLabel(m.t("tray.quit"))
		quitItem.Connect("activate", func() {
			runOnUI(func() {
				if m.sched != nil {
					m.sched.Stop()
				}
				if m.guard != nil {
					_ = m.guard.Release()
				}
				gtk.MainQuit()
			})
		})
		menu.Append(quitItem)

		menu.ShowAll()
		menu.PopupAtPointer(ev)
		return true
	})

	win.ShowAll()

	// Re-apply display field visibility after ShowAll — ShowAll() recursively
	// shows all children, overriding any Hide() calls made by applyDisplayFields
	// during panel construction.
	for _, p := range m.panels {
		p.applyDisplayFields(m.cfg.GetDisplayFields())
		p.applyPollutionRows(m.cfg.GetPollutionFields())
	}

	return nil
}

// paintCards fills each city card's rounded background directly onto the
// window's cairo context. This runs after paintTransparent (which clears the
// window) and before GTK draws the child widgets, so the fill sits behind all
// card content — including the weather icon's transparent pixels — giving a
// uniform tint that matches the CSS-styled labels and tiles.
func (m *manager) paintCards(cr *cairoContext) {
	alpha := panelAlpha(m.opacity, m.noBackground)
	const (
		radius = 16.0 // matches .city-panel border-radius
		margin = 2.0  // matches .city-panel margin
		r      = 20.0 / 255.0
		g      = 20.0 / 255.0
		b      = 20.0 / 255.0
	)
	// In no-background mode the card fill alpha is 0. Rather than paint
	// nothing, stroke a faint rounded border around each city so the panels
	// stay visually framed against the desktop — matching the Fyne backend's
	// cardBorder (white ~40% alpha, 1px, rounded).
	const (
		borderWidth = 1.0
		borderR     = 1.0
		borderG     = 1.0
		borderB     = 1.0
		borderA     = 100.0 / 255.0 // matches Fyne NRGBA{255,255,255,100}
	)
	for _, p := range m.panels {
		if p == nil || p.rootBox() == nil {
			continue
		}
		alloc := p.rootBox().GetAllocation()
		x := float64(alloc.GetX()) + margin
		y := float64(alloc.GetY()) + margin
		wd := float64(alloc.GetWidth()) - 2*margin
		ht := float64(alloc.GetHeight()) - 2*margin
		if wd <= 0 || ht <= 0 {
			continue
		}
		if alpha > 0 {
			paintRoundedRect(cr, x, y, wd, ht, radius, r, g, b, alpha)
			// The card background covers the entire panel. The pollution ticker
			// widget has a transparent background, so the card tint shows through
			// uniformly behind the scrolling text without double-tinting or black bars.
			continue
		}
		// No-background mode: inset by half the line width so the 1px stroke
		// sits fully inside the panel bounds rather than being clipped.
		inset := borderWidth / 2
		strokeRoundedRect(cr, x+inset, y+inset, wd-borderWidth, ht-borderWidth, radius, borderWidth, borderR, borderG, borderB, borderA)
	}
}

// applyCSS loads and applies the GTK CSS that controls panel appearance.
func (m *manager) applyCSS() {
	css := buildCSS(m.opacity, m.noBackground, m.fontSizeCityTime, m.fontSizeTempIcon, m.fontSizeConditions)
	applyCSSToScreen(css)
}

// applyPosition moves the widget window to the configured position.
// On X11/XWayland, win.Move() works correctly after the window is mapped.
func (m *manager) applyPosition() {
	x, y := m.targetPosition()
	m.movePosition(x, y)
}

func (m *manager) targetPosition() (int, int) {
	var x, y int
	if m.cfg.CustomX != nil && m.cfg.CustomY != nil {
		x, y = *m.cfg.CustomX, *m.cfg.CustomY
	} else {
		pw, ph := m.win.GetSize()
		if pw <= 1 || ph <= 1 {
			pw, ph = m.panelSize()
		}
		x, y = cornerToXY(m.cfg.CornerPosition, m.cfg.MonitorIndex, pw, ph)
	}
	return x, y
}

func (m *manager) movePosition(x, y int) {
	if m.useLayerShell {
		anchorLeft, anchorTop, marginX, marginY := m.layerShellAnchorMargins(x, y)
		layerShellPosition(m.win, anchorLeft, anchorTop, marginX, marginY)
		return
	}
	m.win.Move(x, y)
	if isX11Backend() {
		x11MoveWindow(m.win, x, y)
	}
}

func (m *manager) saveCustomPosition(x, y int) {
	m.cfg.CustomX, m.cfg.CustomY = &x, &y
	if err := m.cfgSvc.Save(m.cfg); err != nil {
		log.Printf("position save failed (%d,%d): %v", x, y, err)
	}
}

// layerShellAnchorMargins converts an absolute target position (posX, posY) on
// the current monitor into a layer-shell anchor corner plus inward margins.
//
// layer-shell does not accept absolute (x, y); it anchors a window to screen
// edges and offsets it with per-edge margins. Anchoring to the TOP-LEFT corner
// and using the target coordinates directly as the left/top margins reproduces
// absolute positioning measured from the monitor's top-left origin, which is
// how CustomX/CustomY and cornerToXY are already defined. Negative targets are
// clamped to zero so the widget stays on-screen.
//
// It returns (anchorLeft, anchorTop, marginX, marginY). anchorLeft/anchorTop
// are always true here (top-left origin); the signature keeps the door open for
// edge-relative anchoring later without changing callers.
func (m *manager) layerShellAnchorMargins(posX, posY int) (bool, bool, int, int) {
	if posX < 0 {
		posX = 0
	}
	if posY < 0 {
		posY = 0
	}
	return true, true, posX, posY
}

// panelSize returns the total (width, height) of the current panels.
// Cards are stacked vertically, so the width is a single card width and the
// height is the sum of the per-card heights plus inter-card spacing.
func (m *manager) panelSize() (int, int) {
	count := len(m.panels)
	if count == 0 {
		count = 1
	}
	if m.viewMode == config.ViewModeSimple {
		// Simple view: narrow columns laid out side-by-side, separated by 3px.
		// Height is a single tall column; width is the sum of column widths.
		const simpleCardH = 560
		return count*simpleCardWidth + (count-1)*3, simpleCardH
	}
	if m.viewMode == config.ViewModeHealth {
		const healthCardH = 295 // 310 * 0.95
		return healthCardWidth, count*healthCardH + (count-1)*3
	}
	// Enhanced view: cards stacked vertically. Each card is ~380px wide and
	// ~250px tall; cards are separated by 3px.
	const cardH = 250
	return cardWidth, count*cardH + (count-1)*3
}

// handleWeatherUpdate updates each panel with fresh weather data.
func (m *manager) handleWeatherUpdate(results []weather.WeatherResult) {
	for i, p := range m.panels {
		if i >= len(results) {
			break
		}
		r := results[i]
		if r.Data != nil {
			p.update(r.Data, m.cfg.TemperatureUnit, m.cfg.WindSpeedUnit, m.cfg.IconTheme)
		} else if r.HasError {
			p.showError(r.IsStale)
		}
	}
}

// openSettings opens the GTK settings dialog.
func (m *manager) openSettings() {
	showSettingsDialog(m)
}

// manualRefresh is invoked from the "Refresh" tray/context menu entry. It
// re-renders the local time/date on every panel immediately (correcting a
// stale clock after wake-from-sleep, where the per-second ticker may not have
// fired) and pulls fresh weather + pollution data out-of-band via the
// scheduler (which reads from the configured remote API or local database).
func (m *manager) manualRefresh() {
	for _, p := range m.panels {
		if p != nil {
			p.refreshClock()
		}
	}

	if m.sched != nil {
		m.sched.FetchNow()
	}
}

// SetOpacity updates the opacity level and refreshes CSS.
func (m *manager) SetOpacity(pct int) {
	m.opacity = pct
	m.applyCSS()
	// Update each panel's tint alpha so icons re-composite with the new tint.
	alpha := panelAlpha(pct, m.noBackground)
	for _, p := range m.panels {
		p.setTintAlpha(alpha)
	}
	// Force a redraw so the Cairo-painted card background (paintCards) repaints
	// with the new alpha in step with the CSS-styled interior boxes.
	if m.win != nil {
		m.win.QueueDraw()
	}
}

// SetFontSizes updates all three font size values and immediately refreshes the
// widget CSS so the user sees a live preview without saving.
// It also rescales the weather icon on each panel since the icon belongs to
// the Temperature & Icon section (fsTempIcon).
func (m *manager) SetFontSizes(cityTime, tempIcon, conditions int) {
	m.fontSizeCityTime = cityTime
	m.fontSizeTempIcon = tempIcon
	m.fontSizeConditions = conditions
	m.applyCSS()
}

// SetNoBackground toggles background-removal mode and refreshes CSS.
func (m *manager) SetNoBackground(enable bool) {
	m.noBackground = enable
	alpha := panelAlpha(m.opacity, enable)
	for _, p := range m.panels {
		p.setNoBackground(enable)
		p.setTintAlpha(alpha)
	}
	m.applyCSS()
	// Force a redraw so paintCards re-runs and swaps between the filled card
	// (background on) and the rounded border outline (background removed).
	if m.win != nil {
		m.win.QueueDraw()
	}
}

// rebuildPanels destroys existing panels and creates new ones from config.
func (m *manager) rebuildPanels(cities []config.CityConfig) {
	// Destroy old window and rebuild.
	if m.win != nil {
		m.win.Destroy()
		m.win = nil
	}
	m.panels = nil
	// Reset positioned so the new window's map-event handler re-applies the
	// delayed Move() correctly before re-enabling drag auto-save.
	m.positioned = false
	if err := m.buildWindow(); err != nil {
		log.Printf("failed to rebuild window: %v", err)
	}
	// Position is applied via the map-event handler in buildWindow().
}

// onSettingsSave persists the new config and updates the UI.
func (m *manager) onSettingsSave(newCfg *config.Config) error {
	if !newCfg.HasLicense() || strings.EqualFold(newCfg.APIKeyValue(), "free") {
		newCfg.Cities = config.DefaultCities()
	}
	if config.NormalizeViewMode(newCfg.ViewMode) == config.ViewModeHealth && !newCfg.AllowsHealthView() {
		newCfg.ViewMode = config.ViewModeEnhanced
	}

	oldCfg := m.cfg
	if oldCfg != nil && oldCfg.TelemetryPingsSent > newCfg.TelemetryPingsSent {
		newCfg.TelemetryPingsSent = oldCfg.TelemetryPingsSent
	}
	providerChanged := oldCfg.DataSource != newCfg.DataSource || providerConfigChanged(oldCfg, newCfg)

	if providerChanged && newCfg.HasLicense() {
		p := m.buildProvider(newCfg)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := p.TestConnection(ctx); err != nil {
			return err
		}
		m.weather.SwitchProvider(p)
	} else if providerChanged {
		m.weather.SwitchProvider(m.buildProvider(newCfg))
	}

	if err := m.cfgSvc.Save(newCfg); err != nil {
		return err
	}
	m.cfg = newCfg

	localeChanged := false
	if m.lm != nil && oldCfg.Locale != newCfg.Locale {
		_ = m.lm.SetLocale(newCfg.Locale)
		m.updateTrayMenu()
		localeChanged = true
	}

	newOpacity := newCfg.Opacity
	if newOpacity == 0 {
		newOpacity = 100
	}
	m.opacity = newOpacity
	m.fontSizeCityTime = newCfg.GetFontSizeCityTime()
	m.fontSizeTempIcon = newCfg.GetFontSizeTempIcon()
	m.fontSizeConditions = newCfg.GetFontSizeConditions()

	viewModeChanged := config.NormalizeViewMode(oldCfg.ViewMode) != config.NormalizeViewMode(newCfg.ViewMode)
	m.viewMode = config.NormalizeViewMode(newCfg.ViewMode)

	citiesChanged := len(oldCfg.Cities) != len(newCfg.Cities) || !sameCities(oldCfg.Cities, newCfg.Cities)
	// A locale change requires rebuilding panels because the enhanced panel's
	// metric and pollution tile names are built once at construction time and
	// are not re-translated on weather updates. Rebuilding re-runs the panel
	// constructors with the now-updated locale manager.
	if citiesChanged || viewModeChanged || localeChanged {
		m.rebuildPanels(newCfg.Cities)
	} else {
		m.applyCSS()
		m.applyPosition()
		// Apply display field changes to existing panels.
		for _, p := range m.panels {
			p.applyDisplayFields(newCfg.GetDisplayFields())
			p.applyPollutionRows(newCfg.GetPollutionFields())
			p.setTimeDateFormat(newCfg.TimeFormat, newCfg.DateFormat)
		}
	}
	m.sched.SetInterval(time.Duration(newCfg.RefreshInterval) * time.Minute)
	m.sched.SetCities(newCfg.Cities)
	m.sched.FetchNow()
	return nil
}

// buildProvider creates a WeatherProvider from config.
func (m *manager) buildProvider(cfg *config.Config) weather.WeatherProvider {
	provider := "easyweatherwidget"
	apiKey := ""
	if cfg.APIConfig != nil {
		if cfg.APIConfig.Provider != "" {
			provider = cfg.APIConfig.Provider
		}
		apiKey = cfg.APIConfig.APIKey
	}
	if apiKey == "" {
		provider = "openmeteo"
	}
	return remoteapi.NewRemoteAPIAdapter(provider, apiKey)
}

// sameCities checks whether two city slices are identical.
func sameCities(a, b []config.CityConfig) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Region != b[i].Region {
			return false
		}
	}
	return true
}

// providerConfigChanged checks whether provider credentials changed.
func providerConfigChanged(old, new *config.Config) bool {
	if old.APIConfig == nil || new.APIConfig == nil {
		return old.APIConfig != new.APIConfig
	}
	return old.APIConfig.Provider != new.APIConfig.Provider ||
		old.APIConfig.APIKey != new.APIConfig.APIKey
}

func (m *manager) sendStartupTelemetry() {
	if m.cfg == nil {
		return
	}
	cfgCopy := *m.cfg

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := telemetry.NewClient()
	_, err := client.SendStartupPing(ctx, &cfgCopy, "", func(newCount int) {
		runOnUI(func() {
			if m.cfg == nil {
				return
			}
			if m.cfg.TelemetryPingsSent < newCount {
				m.cfg.TelemetryPingsSent = newCount
			}
			if m.cfgSvc != nil {
				if saveErr := m.cfgSvc.Save(m.cfg); saveErr != nil {
					log.Printf("weatherwidget-gtk: failed to persist telemetry ping count: %v", saveErr)
				}
			}
		})
	})
	if err != nil {
		log.Printf("weatherwidget-gtk: startup telemetry ping skipped/failed: %v", err)
	}
}
