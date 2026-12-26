//go:build windows

package uiwindows

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"weatherwidget/internal/config"
	"weatherwidget/internal/guard"
	"weatherwidget/internal/i18n"
	"weatherwidget/internal/power"
	"weatherwidget/internal/scheduler"
	"weatherwidget/internal/telemetry"
	"weatherwidget/internal/weather"
	"weatherwidget/internal/weather/remoteapi"
)

var (
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
)

func initDPIAwareness() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		const dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3) // -4
		ret, _, _ := procSetProcessDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAwareV2)
		if ret != 0 {
			return
		}
		const dpiAwarenessContextPerMonitorAware = ^uintptr(2) // -3
		ret, _, _ = procSetProcessDpiAwarenessContext.Call(dpiAwarenessContextPerMonitorAware)
		if ret != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		procSetProcessDPIAware.Call()
	}
}

// msg mirrors the Win32 MSG structure.
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

// Manager orchestrates all application components for the native Windows UI.
type Manager struct {
	appDataDir string
	cfgSvc     *config.ConfigService
	cfg        *config.Config
	preview    *config.Config
	lm         *i18n.LocaleManager
	weatherSvc *weather.WeatherService
	sched      *scheduler.RefreshScheduler
	guard      *guard.SingleInstanceGuard

	tray   *Tray
	widget *Widget
	drawer *WidgetDrawer

	isWidgetVisible bool
	isSettingsOpen  bool

	results   []weather.WeatherResult
	resultsMu sync.Mutex
	redrawMu  sync.Mutex
	saveMu    sync.Mutex

	dragTimer *time.Timer
	stopClock chan struct{}
	// animWake nudges the clock loop when the drawer starts or stops animating.
	animWake      chan struct{}
	lastAnimating bool // guarded by redrawMu

	// Reused per-frame snapshots of cities and results, guarded by redrawMu.
	// Render does not retain them.
	redrawCities  []config.CityConfig
	redrawResults []weather.WeatherResult

	mu sync.Mutex
}

func init() {
	// Lock the main goroutine to the main OS thread for Win32 GUI message pump.
	runtime.LockOSThread()
	initDPIAwareness()
}

// Run is the public entry point for the native Windows UI layer.
func Run(appDataDir string, openSettings bool) error {
	m := &Manager{
		appDataDir:      appDataDir,
		isWidgetVisible: true,
		stopClock:       make(chan struct{}),
		animWake:        make(chan struct{}, 1),
		drawer:          NewWidgetDrawer(),
	}

	// 1. Acquire single-instance guard.
	g, err := guard.NewSingleInstanceGuard("WeatherWidget")
	if err != nil {
		return fmt.Errorf("single instance check: %w", err)
	}
	m.guard = g
	defer m.guard.Release()

	// 2. Load configuration.
	m.cfgSvc = config.NewConfigService(m.appDataDir)
	log.Printf("uiwindows: config path: %s", m.cfgSvc.ConfigPath())
	cfg, err := m.cfgSvc.Load()
	if err != nil {
		log.Printf("uiwindows: failed to load config, using defaults: %v", err)
		cfg = config.DefaultConfig()
	}
	// No API key (Pro or Free) and no database configured: start in demo mode
	// with the built-in demo cities, which are fetched without an API key.
	if cfg.ApplyDemoMode() || strings.EqualFold(cfg.APIKeyValue(), "free") {
		cfg.Cities = config.DefaultCities()
		log.Println("uiwindows: demo mode active, loading demo cities")
	}
	if config.NormalizeViewMode(cfg.ViewMode) == config.ViewModeHealth && !cfg.AllowsHealthView() {
		cfg.ViewMode = config.ViewModeEnhanced
	}
	m.cfg = cfg

	// 3. Load localization manager.
	lm, err := i18n.NewLocaleManager(i18n.LocaleFS)
	if err != nil {
		log.Printf("uiwindows: locale manager error: %v", err)
	} else {
		m.lm = lm
		if cfg.Locale != "" {
			_ = m.lm.SetLocale(cfg.Locale)
		}
	}

	// 4. Initialize Desktop Layered Window.
	widget, err := NewWidget(m.onWidgetDragEnd, m.onWidgetContextMenu)
	if err != nil {
		log.Printf("uiwindows: failed to create desktop widget window: %v", err)
	} else {
		m.widget = widget
		m.widget.SetOnDPIChanged(func() {
			m.redraw()
		})
		defer m.widget.Destroy()

		// Rendering establishes the dimensions before placement.
		m.redraw()

		if m.isWidgetVisible {
			m.widget.Show()
		}
	}

	// 5. Initialize 1-second clock ticker for live local times.
	go m.startClockLoop()

	// 6. Initialize weather service and scheduler.
	provider, err := m.buildProvider(cfg)
	if err != nil {
		return fmt.Errorf("create weather provider: %w", err)
	}
	m.weatherSvc = weather.NewWeatherService(provider)

	interval := time.Duration(cfg.RefreshInterval) * time.Minute
	m.sched = scheduler.NewRefreshScheduler(interval, m.weatherSvc)
	m.sched.SetCities(cfg.Cities)
	m.sched.SetOnUpdate(func(results []weather.WeatherResult) {
		m.onWeatherUpdate(results)
	})
	m.sched.SetOnError(func(city string, err error) {
		log.Printf("uiwindows: weather error for %s: %v", city, err)
	})
	m.sched.Start()
	defer m.sched.Stop()
	go m.sendStartupTelemetry()

	// 7. Initialize power resume listener to immediately refresh when waking from sleep.
	resumeCh := power.ResumeNotifier()
	go func() {
		for range resumeCh {
			log.Println("uiwindows: system woke from sleep/hibernation, triggering refresh")
			m.manualRefresh()
		}
	}()

	// 8. Setup system tray icon and menu.
	trayCallbacks := TrayCallbacks{
		OnShowWidget: func() { m.showWidget() },
		OnHideWidget: func() { m.hideWidget() },
		OnRefresh:    func() { m.manualRefresh() },
		OnSettings:   func() { m.openSettings() },
		OnQuit:       func() { m.shutdown() },
		GetLabel:     func(key string) string { return m.t(key) },
	}

	tray, err := newTray(trayCallbacks)
	if err != nil {
		log.Printf("uiwindows: failed to create system tray: %v", err)
	} else {
		m.tray = tray
		defer m.tray.Destroy()
	}

	if openSettings {
		m.openSettings()
	}

	log.Println("uiwindows: entering main message loop")

	// 9. Win32 Message pump.
	var winMsg msg
	for {
		ret, _, _ := procGetMessageW.Call(
			uintptr(unsafe.Pointer(&winMsg)),
			0, 0, 0,
		)
		if ret == 0 || ret == ^uintptr(0) {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&winMsg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&winMsg)))
	}

	log.Println("uiwindows: main message loop terminated cleanly")
	return nil
}

// getEffectiveScale calculates the scaling multiplier for the widget window.
// If WidgetScale is configured (> 0), it uses that explicit percentage.
// Otherwise (Auto/0), it returns the monitor's DPI scale factor (dpi / 96.0).
func (m *Manager) getEffectiveScale() float64 {
	m.mu.Lock()
	cfgScale := 0
	if m.preview != nil {
		cfgScale = m.preview.GetWidgetScale()
	} else if m.cfg != nil {
		cfgScale = m.cfg.GetWidgetScale()
	}
	var hwnd uintptr
	if m.widget != nil {
		hwnd = m.widget.hwnd
	}
	m.mu.Unlock()

	if cfgScale > 0 {
		return float64(cfgScale) / 100.0
	}

	dpi := GetWindowDPI(hwnd)
	if dpi <= 0 {
		dpi = 96
	}
	return float64(dpi) / 96.0
}

// redraw renders all cards and updates the layered window surface.
func (m *Manager) redraw() {
	m.redrawMu.Lock()
	defer m.redrawMu.Unlock()
	if m.widget == nil || m.drawer == nil {
		return
	}

	m.mu.Lock()
	cfg := m.cfg
	if cfg == nil {
		m.mu.Unlock()
		return
	}
	m.redrawCities = append(m.redrawCities[:0], cfg.Cities...)
	cities := m.redrawCities
	cfgCopy := *cfg
	if m.preview != nil {
		cfgCopy = *m.preview
		cfgCopy.Cities = cities
		cfgCopy.CustomX, cfgCopy.CustomY = cfg.CustomX, cfg.CustomY
		cfgCopy.CornerPosition, cfgCopy.MonitorIndex = cfg.CornerPosition, cfg.MonitorIndex
	}
	m.mu.Unlock()

	m.resultsMu.Lock()
	m.redrawResults = append(m.redrawResults[:0], m.results...)
	res := m.redrawResults
	m.resultsMu.Unlock()

	img := m.drawer.Render(cities, res, &cfgCopy, m.lm, time.Now())
	if animating := m.drawer.Animating(); animating != m.lastAnimating {
		m.lastAnimating = animating
		select {
		case m.animWake <- struct{}{}:
		default:
		}
	}
	scale := m.getEffectiveScale()
	if scale <= 0 {
		scale = 1.0
	}
	targetW := int(float64(img.Bounds().Dx())*scale + 0.5)
	targetH := int(float64(img.Bounds().Dy())*scale + 0.5)

	m.widget.mu.Lock()
	resized := m.widget.width != targetW || m.widget.height != targetH
	m.widget.mu.Unlock()

	m.widget.UpdateSurfaceScaled(img, scale)
	if resized {
		m.widget.ApplyPlacement(cfgCopy.CustomX, cfgCopy.CustomY, cfgCopy.CornerPosition, cfgCopy.MonitorIndex)
	}
}

// animationFrameInterval is the redraw period while something on the widget is
// really moving (scrolling pollution ticker or an animated GIF icon).
// 33 ms = about 30 fps, the original redraw rate, so the ticker scroll looks as
// it did before. The ticker scrolls 1 px per 25 ms of wall-clock time in whole
// pixels (about 1 px per frame at 30 fps). When nothing animates the loop
// redraws once per second instead.
const animationFrameInterval = 33 * time.Millisecond

// nextClockDelay returns how long the clock loop sleeps before its next redraw.
// While animating it is animationFrameInterval. Otherwise it is the time to the
// next whole second, so the seconds clock redraws once per second.
func nextClockDelay(animating bool, now time.Time) time.Duration {
	if animating {
		return animationFrameInterval
	}
	return time.Second - time.Duration(now.Nanosecond()) + 5*time.Millisecond
}

// startClockLoop updates clocks, and redraws at animationFrameInterval only
// while the last render contained something animated (see WidgetDrawer.Animating).
// redraw wakes the loop through animWake when that state changes (new weather
// data, settings or theme changes), so animation starts and stops promptly.
func (m *Manager) startClockLoop() {
	timer := time.NewTimer(nextClockDelay(false, time.Now()))
	defer timer.Stop()
	for {
		select {
		case <-m.stopClock:
			return
		case <-timer.C:
			m.mu.Lock()
			visible := m.isWidgetVisible
			m.mu.Unlock()
			if visible {
				m.redraw()
			}
		case <-m.animWake:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
		timer.Reset(nextClockDelay(m.drawer.Animating(), time.Now()))
	}
}

// onWeatherUpdate is called by the scheduler whenever new weather data is received.
func (m *Manager) onWeatherUpdate(results []weather.WeatherResult) {
	log.Printf("uiwindows: received weather update for %d cities", len(results))
	m.resultsMu.Lock()
	m.results = results
	m.resultsMu.Unlock()
	m.redraw()
}

// onWidgetDragEnd debounces and persists custom coordinates to config.
func (m *Manager) onWidgetDragEnd(x, y int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.dragTimer != nil {
		m.dragTimer.Stop()
	}

	m.dragTimer = time.AfterFunc(400*time.Millisecond, func() {
		m.saveMu.Lock()
		defer m.saveMu.Unlock()
		m.mu.Lock()
		defer m.mu.Unlock()

		m.cfg.CustomX = &x
		m.cfg.CustomY = &y
		if err := m.cfgSvc.Save(m.cfg); err != nil {
			log.Printf("uiwindows: failed to save custom position (%d, %d): %v", x, y, err)
		} else {
			log.Printf("uiwindows: saved custom position: (%d, %d)", x, y)
		}
	})
}

// onWidgetContextMenu displays the tray context menu on right click.
func (m *Manager) onWidgetContextMenu() {
	if m.tray != nil {
		m.tray.showContextMenu()
	}
}

// buildProvider creates a WeatherProvider based on the config.
func (m *Manager) buildProvider(cfg *config.Config) (weather.WeatherProvider, error) {
	provider := "easyweatherwidget"
	apiKey := cfg.APIKeyValue()
	if cfg.APIConfig != nil && cfg.APIConfig.Provider != "" {
		provider = cfg.APIConfig.Provider
	}
	if apiKey == "" {
		// Demo mode: the default cities are served by Open-Meteo without a key.
		provider = "openmeteo"
	}
	return remoteapi.NewRemoteAPIAdapter(provider, apiKey), nil
}

// t translates a localization key.
func (m *Manager) t(key string) string {
	m.mu.Lock()
	lm := m.lm
	m.mu.Unlock()
	if lm == nil {
		return key
	}
	return lm.T(key)
}

// showWidget makes the widget window visible.
func (m *Manager) showWidget() {
	m.mu.Lock()
	m.isWidgetVisible = true
	m.mu.Unlock()

	if m.widget != nil {
		m.widget.Show()
		m.redraw()
	}
	log.Println("uiwindows: show widget requested")
}

// hideWidget hides the widget window.
func (m *Manager) hideWidget() {
	m.mu.Lock()
	m.isWidgetVisible = false
	m.mu.Unlock()

	if m.widget != nil {
		m.widget.Hide()
	}
	log.Println("uiwindows: hide widget requested")
}

// manualRefresh triggers an immediate weather data fetch and re-renders clocks.
func (m *Manager) manualRefresh() {
	log.Println("uiwindows: manual weather refresh triggered")
	m.redraw()
	if m.sched != nil {
		m.sched.FetchNow()
	}
}

// openSettings opens the WebView2 settings window.
func (m *Manager) openSettings() {
	m.OpenSettings()
}

// shutdown tears down components and posts WM_QUIT to terminate the message loop.
func (m *Manager) shutdown() {
	log.Println("uiwindows: shutting down application")

	select {
	case <-m.stopClock:
	default:
		close(m.stopClock)
	}

	m.redrawMu.Lock()
	if m.widget != nil {
		m.widget.Destroy()
		m.widget = nil
	}
	m.redrawMu.Unlock()

	if m.tray != nil {
		m.tray.Destroy()
		m.tray = nil
	}

	procPostQuitMessage.Call(0)
}

func (m *Manager) sendStartupTelemetry() {
	m.mu.Lock()
	if m.cfg == nil {
		m.mu.Unlock()
		return
	}
	cfgCopy := *m.cfg
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	client := telemetry.NewClient()
	_, err := client.SendStartupPing(ctx, &cfgCopy, "", func(newCount int) {
		m.saveMu.Lock()
		defer m.saveMu.Unlock()

		m.mu.Lock()
		if m.cfg == nil {
			m.mu.Unlock()
			return
		}
		if m.cfg.TelemetryPingsSent < newCount {
			m.cfg.TelemetryPingsSent = newCount
		}
		toSave := *m.cfg
		m.mu.Unlock()

		if m.cfgSvc != nil {
			if saveErr := m.cfgSvc.Save(&toSave); saveErr != nil {
				log.Printf("uiwindows: failed to persist telemetry ping count: %v", saveErr)
			}
		}
	})
	if err != nil {
		log.Printf("uiwindows: startup telemetry ping skipped/failed: %v", err)
	}
}
