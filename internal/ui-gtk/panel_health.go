//go:build linux

package uitk

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/gotk3/gotk3/cairo"
	"github.com/gotk3/gotk3/gdk"
	"github.com/gotk3/gotk3/glib"
	"github.com/gotk3/gotk3/gtk"
	"github.com/gotk3/gotk3/pango"

	"weatherwidget/assets"
	"weatherwidget/internal/config"
	"weatherwidget/internal/i18n"
	"weatherwidget/internal/weather"
)

const healthCardWidth = 579 // 609 * 0.95

// healthCityPanel implements panelView for the Health & Air Quality HUD on GTK.
type healthCityPanel struct {
	root *gtk.Box

	cityLbl *gtk.Label
	timeLbl *gtk.Label
	dateLbl *gtk.Label
	icon    *gtk.Image
	tempLbl *gtk.Label
	uvLbl   *gtk.Label
	aqiLbl  *gtk.Label

	bodyArea       *gtk.DrawingArea
	pollutantsBox  *gtk.Box
	profilesBox    *gtk.Box
	summaryBar     *gtk.Box
	summaryDotArea *gtk.DrawingArea
	summaryLbl     *gtk.Label
	errorLbl       *gtk.Label

	plan            weather.HealthBodyPlan
	pollutionFields *config.PollutionFields

	city         string
	region       string
	timezone     string
	lm           *i18n.LocaleManager
	lastData     *weather.WeatherData
	lastUnit     config.TemperatureUnit
	lastWindUnit config.WindSpeedUnit
	timeFormat   config.TimeFormat
	dateFormat   config.DateFormat
	lastIconCode string
	tintAlpha    float64

	clockTicker *time.Ticker
	clockStop   chan struct{}
}

func healthSeverityRGB(level int) (float64, float64, float64) {
	switch level {
	case 1:
		return 0.13, 0.77, 0.37 // Emerald #22C55E
	case 2:
		return 0.52, 0.80, 0.09 // Lime    #84CC16
	case 3:
		return 0.96, 0.62, 0.04 // Amber   #F59E0B
	case 4:
		return 0.98, 0.45, 0.09 // Orange  #F97316
	case 5:
		return 0.94, 0.27, 0.27 // Red     #EF4444
	default:
		return 0.58, 0.64, 0.72 // Slate   #94A3B8
	}
}

func healthSeverityHex(level int) string {
	switch level {
	case 1:
		return "#22c55e"
	case 2:
		return "#84cc16"
	case 3:
		return "#f59e0b"
	case 4:
		return "#f97316"
	case 5:
		return "#ef4444"
	default:
		return "#94a3b8"
	}
}

// stripClockSeconds removes ":SS" from "HH:MM:SS" or "HH:MM:SS AM/PM".
func stripClockSeconds(t string) string {
	c1 := strings.IndexByte(t, ':')
	if c1 < 0 || c1+1 >= len(t) {
		return t
	}
	rest := t[c1+1:]
	c2 := strings.IndexByte(rest, ':')
	if c2 < 0 {
		return t
	}
	absC2 := c1 + 1 + c2
	cutEnd := absC2 + 3
	if cutEnd > len(t) {
		cutEnd = len(t)
	}
	return t[:absC2] + t[cutEnd:]
}

func newHealthCityPanel(city, region, timezone string, lm *i18n.LocaleManager) (*healthCityPanel, error) {
	p := &healthCityPanel{
		city:       city,
		region:     region,
		timezone:   timezone,
		lm:         lm,
		lastUnit:   config.TemperatureUnitCelsius,
		tintAlpha:  0.80,
		clockStop:  make(chan struct{}),
		timeFormat: config.TimeFormat24h,
	}

	root, err := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 5)
	if err != nil {
		return nil, err
	}
	root.SetName("health-panel")
	// The shared .city-panel class supplies the card padding (8px 14px) and the
	// 2px margin that manager.paintCards expects, so content never touches the
	// painted card edge.
	if rsc, err := root.GetStyleContext(); err == nil {
		rsc.AddClass("city-panel")
	}
	root.SetSizeRequest(healthCardWidth, -1)
	p.root = root

	// ── Compact Weather Header ────────────────────────────────────────────────
	header, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)
	header.SetMarginBottom(2)
	leftHdr, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 8)

	p.cityLbl, _ = gtk.LabelNew("")
	p.cityLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='14000' foreground='#ffffff'>%s, %s</span>",
		glib.MarkupEscapeText(city), glib.MarkupEscapeText(region)))
	p.cityLbl.SetHAlign(gtk.ALIGN_START)

	p.timeLbl, _ = gtk.LabelNew("")
	p.timeLbl.SetMarkup("<span weight='bold' font_size='12500' foreground='#eaeaea'>--:--</span>")
	p.dateLbl, _ = gtk.LabelNew("")
	p.dateLbl.SetMarkup("<span font_size='9500' foreground='#cccccc'></span>")

	leftHdr.PackStart(p.cityLbl, false, false, 0)
	leftHdr.PackStart(p.timeLbl, false, false, 0)
	leftHdr.PackStart(p.dateLbl, false, false, 0)

	rightHdr, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
	p.icon, _ = gtk.ImageNew()
	p.icon.SetSizeRequest(30, 30)
	p.tempLbl, _ = gtk.LabelNew("")
	p.tempLbl.SetMarkup("<span weight='bold' font_size='15500' foreground='#ffffff'>--°C</span>")

	p.uvLbl, _ = gtk.LabelNew("")
	p.uvLbl.SetMarkup("<span weight='bold' font_size='9000' foreground='#ffffff'> ☀ UV -- </span>")
	p.aqiLbl, _ = gtk.LabelNew("")
	p.aqiLbl.SetMarkup("<span weight='bold' font_size='9500' foreground='#ffffff'> AQI -- </span>")

	// Windowless EventBox with the transparent .icon-bg class, same as the
	// enhanced view, so the icon's transparent pixels show the card tint.
	iconBg, _ := gtk.EventBoxNew()
	iconBg.SetVisibleWindow(false)
	iconBg.SetVAlign(gtk.ALIGN_CENTER)
	if isc, err := iconBg.GetStyleContext(); err == nil {
		isc.AddClass("icon-bg")
	}
	iconBg.Add(p.icon)
	rightHdr.PackStart(iconBg, false, false, 0)
	rightHdr.PackStart(p.tempLbl, false, false, 0)
	rightHdr.PackStart(p.uvLbl, false, false, 0)
	rightHdr.PackStart(p.aqiLbl, false, false, 0)

	header.PackStart(leftHdr, false, false, 0)
	header.PackEnd(rightHdr, false, false, 0)
	root.PackStart(header, false, false, 0)

	sep, _ := gtk.SeparatorNew(gtk.ORIENTATION_HORIZONTAL)
	root.PackStart(sep, false, false, 0)

	// ── Main 2-Column Body ────────────────────────────────────────────────────
	bodyRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 10)
	bodyRow.SetHomogeneous(false)

	p.bodyArea, _ = gtk.DrawingAreaNew()
	p.bodyArea.SetSizeRequest(218, 194)
	p.bodyArea.SetVExpand(true)
	p.bodyArea.Connect("draw", func(da *gtk.DrawingArea, cr *cairo.Context) {
		p.drawBodyImpact(da, cr)
	})
	bodyRow.PackStart(p.bodyArea, false, false, 0)

	rightCol, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 5)
	rightCol.SetSizeRequest(315, -1) // 316 - 1px of card width vs. original
	rightCol.SetVExpand(true)

	pollHdr, _ := gtk.LabelNew("")
	pollHdr.SetMarkup("<span weight='bold' font_size='8200' foreground='#b8b8b8'>" +
		glib.MarkupEscapeText(weather.HealthText(lm, "section.pollutants", "AIR QUALITY & POLLUTANTS")) + "</span>")
	pollHdr.SetHAlign(gtk.ALIGN_START)
	rightCol.PackStart(pollHdr, false, false, 0)

	p.pollutantsBox, _ = gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 3)
	rightCol.PackStart(p.pollutantsBox, false, false, 0)

	profHdr, _ := gtk.LabelNew("")
	profHdr.SetMarkup("<span weight='bold' font_size='8200' foreground='#b8b8b8'>" +
		glib.MarkupEscapeText(weather.HealthText(lm, "section.profiles", "HEALTH PROFILES")) + "</span>")
	profHdr.SetHAlign(gtk.ALIGN_START)
	rightCol.PackStart(profHdr, false, false, 0)

	p.profilesBox, _ = gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 3)
	p.profilesBox.SetVExpand(true)
	rightCol.PackStart(p.profilesBox, true, true, 0)

	bodyRow.PackStart(rightCol, true, true, 0)
	root.PackStart(bodyRow, false, false, 0)

	// ── Full-Width Physiological Summary Footer Bar ───────────────────────────
	p.summaryBar, _ = gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 7)
	p.summaryBar.SetHExpand(true)
	p.summaryBar.SetSizeRequest(-1, 24)
	p.summaryBar.SetMarginTop(2)

	p.summaryDotArea, _ = gtk.DrawingAreaNew()
	p.summaryDotArea.SetSizeRequest(14, 14)
	p.summaryDotArea.Connect("draw", func(_ *gtk.DrawingArea, cr *cairo.Context) {
		r, g, b := healthSeverityRGB(p.plan.OverallLevel)
		cr.SetSourceRGBA(r, g, b, 1.0)
		cr.Arc(7, 7, 3.5, 0, 2*math.Pi)
		cr.Fill()
	})
	p.summaryLbl, _ = gtk.LabelNew("")
	p.summaryLbl.SetHAlign(gtk.ALIGN_START)
	p.summaryLbl.SetEllipsize(pango.ELLIPSIZE_END)
	p.summaryLbl.SetMarkup("<span font_size='9200' foreground='#ededed'>" +
		glib.MarkupEscapeText(weather.HealthText(lm, "summary.waiting", "Waiting for live air quality telemetry…")) + "</span>")

	p.summaryBar.PackStart(p.summaryDotArea, false, false, 4)
	p.summaryBar.PackStart(p.summaryLbl, true, true, 0)
	root.PackStart(p.summaryBar, false, false, 0)

	// ── Error Label ───────────────────────────────────────────────────────────
	p.errorLbl, _ = gtk.LabelNew("")
	p.errorLbl.SetHAlign(gtk.ALIGN_START)
	p.errorLbl.SetNoShowAll(true)
	p.errorLbl.Hide()
	root.PackStart(p.errorLbl, false, false, 0)

	p.applyBadgeCSS(p.uvLbl, 0)
	p.applyBadgeCSS(p.aqiLbl, 0)
	p.applySummaryBarCSS(0)

	p.startClock()
	return p, nil
}

func (p *healthCityPanel) applyBadgeCSS(lbl *gtk.Label, level int) {
	hex := healthSeverityHex(level)
	css, _ := gtk.CssProviderNew()
	_ = css.LoadFromData(fmt.Sprintf(`
		label {
			background-color: alpha(%s, 0.30);
			border: 1px solid alpha(%s, 0.60);
			border-radius: 6px;
			padding: 2px 7px;
		}
	`, hex, hex))
	if sc, err := lbl.GetStyleContext(); err == nil {
		sc.AddProvider(css, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}
}

func (p *healthCityPanel) applySummaryBarCSS(level int) {
	hex := healthSeverityHex(level)
	bgAlpha := 0.14
	borderAlpha := 0.25
	if level >= 3 {
		bgAlpha = 0.22
		borderAlpha = 0.45
	}
	css, _ := gtk.CssProviderNew()
	_ = css.LoadFromData(fmt.Sprintf(`
		box {
			background-color: alpha(%s, %.2f);
			border: 1px solid alpha(%s, %.2f);
			border-radius: 6px;
			padding: 3px 8px;
		}
	`, hex, bgAlpha, hex, borderAlpha))
	if sc, err := p.summaryBar.GetStyleContext(); err == nil {
		sc.AddProvider(css, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}
}

func (p *healthCityPanel) drawBodyImpact(da *gtk.DrawingArea, cr *cairo.Context) {
	alloc := da.GetAllocation()
	W := float64(alloc.GetWidth())
	H := float64(alloc.GetHeight())
	if W <= 0 || H <= 0 {
		return
	}

	// Dark glass frame
	paintRoundedRect(cr, 0.5, 0.5, W-1, H-1, 10, 0.04, 0.07, 0.13, 0.55)
	strokeRoundedRect(cr, 0.5, 0.5, W-1, H-1, 10, 0.8, 1.0, 1.0, 1.0, 0.16)

	// Subtle horizontal HUD gridlines
	cr.SetSourceRGBA(1, 1, 1, 0.04)
	cr.SetLineWidth(0.5)
	for gy := 14.0; gy < H-8.0; gy += 16.0 {
		cr.MoveTo(8, gy)
		cr.LineTo(W-8, gy)
	}
	cr.Stroke()

	zoneByID := map[weather.BodyZoneID]weather.BodyZoneImpact{}
	for _, z := range p.plan.Zones {
		zoneByID[z.ID] = z
	}
	lvlBrain := zoneByID[weather.ZoneBrain].Level
	lvlUpper := zoneByID[weather.ZoneUpperAirways].Level
	lvlLungs := zoneByID[weather.ZoneLungs].Level
	lvlHeart := zoneByID[weather.ZoneHeart].Level

	// Center the 194px anatomical diagram vertically inside the box.
	// Note: Cairo is top-left origin (y increases downward).
	topOffset := math.Floor((H - 194.0) / 2.0)
	cr.Save()
	cr.Translate(0, topOffset)

	cx := 56.0

	// Head ellipse (top y = 12..46)
	cr.Save()
	cr.Translate(cx, 29.0)
	cr.Scale(14.5, 17.0)
	cr.Arc(0, 0, 1.0, 0, 2*math.Pi)
	cr.Restore()
	cr.SetSourceRGBA(0.55, 0.78, 1.0, 0.10)
	cr.FillPreserve()
	cr.SetSourceRGBA(0.78, 0.89, 1.0, 0.55)
	cr.SetLineWidth(1.35)
	cr.Stroke()

	// Torso, neck, shoulders, arms, upper legs (y = 45..180)
	cr.MoveTo(cx-6.5, 45.0)
	cr.LineTo(cx-7.5, 56.0)
	cr.CurveTo(cx-26.0, 59.0, cx-30.0, 66.0, cx-32.0, 73.0)
	cr.LineTo(cx-38.0, 119.0)
	cr.CurveTo(cx-39.0, 127.0, cx-35.0, 127.0, cx-33.0, 127.0)
	cr.LineTo(cx-28.0, 125.0)
	cr.LineTo(cx-23.0, 83.0)
	cr.CurveTo(cx-21.0, 103.0, cx-23.0, 125.0, cx-21.0, 143.0)
	cr.LineTo(cx-19.0, 179.0)
	cr.LineTo(cx-5.0, 179.0)
	cr.LineTo(cx-2.0, 143.0)
	cr.CurveTo(cx-1.0, 140.0, cx+1.0, 140.0, cx+2.0, 143.0)
	cr.LineTo(cx+5.0, 179.0)
	cr.LineTo(cx+19.0, 179.0)
	cr.LineTo(cx+21.0, 143.0)
	cr.CurveTo(cx+23.0, 125.0, cx+21.0, 103.0, cx+23.0, 83.0)
	cr.LineTo(cx+28.0, 125.0)
	cr.LineTo(cx+33.0, 127.0)
	cr.CurveTo(cx+35.0, 127.0, cx+39.0, 127.0, cx+38.0, 119.0)
	cr.LineTo(cx+32.0, 73.0)
	cr.CurveTo(cx+30.0, 66.0, cx+26.0, 59.0, cx+7.5, 56.0)
	cr.LineTo(cx+6.5, 45.0)
	cr.ClosePath()
	cr.SetSourceRGBA(0.55, 0.78, 1.0, 0.10)
	cr.FillPreserve()
	cr.SetSourceRGBA(0.78, 0.89, 1.0, 0.55)
	cr.SetLineWidth(1.35)
	cr.Stroke()

	drawGlow := func(gx, gy, rad float64, lvl int) {
		r, g, b := healthSeverityRGB(lvl)
		alpha := 0.28
		if lvl >= 3 {
			alpha = 0.52
		}
		if pat, err := cairo.NewPatternRadial(gx, gy, 1.0, gx, gy, rad); err == nil {
			pat.AddColorStopRGBA(0, r, g, b, alpha)
			pat.AddColorStopRGBA(1, r, g, b, 0)
			cr.SetSource(pat)
			cr.Arc(gx, gy, rad, 0, 2*math.Pi)
			cr.Fill()
		}
	}

	// 1. Brain (y ~ 24)
	rB, gB, bB := healthSeverityRGB(lvlBrain)
	drawGlow(cx, 25.0, 14.0, lvlBrain)
	cr.Save()
	cr.Translate(cx-4.5, 24.0)
	cr.Scale(5.2, 7.0)
	cr.Arc(0, 0, 1.0, 0, 2*math.Pi)
	cr.Restore()
	cr.SetSourceRGBA(rB, gB, bB, 0.45)
	cr.FillPreserve()
	cr.SetSourceRGBA(rB, gB, bB, 0.95)
	cr.SetLineWidth(1.0)
	cr.Stroke()
	cr.Save()
	cr.Translate(cx+4.5, 24.0)
	cr.Scale(5.2, 7.0)
	cr.Arc(0, 0, 1.0, 0, 2*math.Pi)
	cr.Restore()
	cr.SetSourceRGBA(rB, gB, bB, 0.45)
	cr.FillPreserve()
	cr.SetSourceRGBA(rB, gB, bB, 0.95)
	cr.Stroke()

	// 2. Eyes & Upper Airways (trachea y = 40..69)
	rU, gU, bU := healthSeverityRGB(lvlUpper)
	drawGlow(cx, 44.0, 12.0, lvlUpper)
	cr.SetSourceRGBA(rU, gU, bU, 0.90)
	cr.Arc(cx-4.5, 35.0, 1.8, 0, 2*math.Pi)
	cr.Fill()
	cr.Arc(cx+4.5, 35.0, 1.8, 0, 2*math.Pi)
	cr.Fill()
	cr.SetLineWidth(2.2)
	cr.SetLineCap(cairo.LINE_CAP_ROUND)
	cr.MoveTo(cx, 40.0)
	cr.LineTo(cx, 69.0)
	cr.MoveTo(cx, 68.0)
	cr.LineTo(cx-8.0, 75.0)
	cr.MoveTo(cx, 68.0)
	cr.LineTo(cx+8.0, 75.0)
	cr.Stroke()

	// 3. Lungs & Bronchi (y = 67..103)
	rL, gL, bL := healthSeverityRGB(lvlLungs)
	drawGlow(cx, 85.0, 24.0, lvlLungs)
	cr.MoveTo(cx-3.0, 67.0)
	cr.CurveTo(cx-15.0, 68.0, cx-20.0, 85.0, cx-18.0, 101.0)
	cr.CurveTo(cx-12.0, 104.0, cx-6.0, 102.0, cx-3.0, 100.0)
	cr.ClosePath()
	cr.SetSourceRGBA(rL, gL, bL, 0.42)
	cr.FillPreserve()
	cr.SetSourceRGBA(rL, gL, bL, 0.95)
	cr.SetLineWidth(1.15)
	cr.Stroke()

	cr.MoveTo(cx+3.0, 67.0)
	cr.CurveTo(cx+15.0, 68.0, cx+20.0, 85.0, cx+18.0, 101.0)
	cr.CurveTo(cx+12.0, 104.0, cx+8.0, 102.0, cx+6.0, 100.0)
	cr.CurveTo(cx+9.0, 93.0, cx+6.0, 88.0, cx+3.0, 86.0)
	cr.ClosePath()
	cr.SetSourceRGBA(rL, gL, bL, 0.42)
	cr.FillPreserve()
	cr.SetSourceRGBA(rL, gL, bL, 0.95)
	cr.Stroke()

	// 4. Heart & Blood (cx+4.5, y=97)
	rH, gH, bH := healthSeverityRGB(lvlHeart)
	hx, hy := cx+4.5, 97.0
	drawGlow(hx, hy, 13.0, lvlHeart)
	cr.MoveTo(hx, hy+6.5)
	cr.CurveTo(hx-7.5, hy+1.5, hx-7.5, hy-5.5, hx-2.5, hy-6.0)
	cr.CurveTo(hx-0.5, hy-6.0, hx, hy-4.0, hx, hy-3.0)
	cr.CurveTo(hx, hy-4.0, hx+0.5, hy-6.0, hx+2.5, hy-6.0)
	cr.CurveTo(hx+7.5, hy-5.5, hx+7.5, hy+1.5, hx, hy+6.5)
	cr.ClosePath()
	cr.SetSourceRGBA(rH, gH, bH, 0.80)
	cr.FillPreserve()
	cr.SetSourceRGBA(1, 1, 1, 0.85)
	cr.SetLineWidth(0.85)
	cr.Stroke()

	// 5. Right-side callouts with leader lines
	type callout struct {
		id           weather.BodyZoneID
		fallbackName string
		ax, ay       float64
		ry           float64
	}
	callouts := []callout{
		{weather.ZoneBrain, "Brain & O₂", cx, 25.0, 24.0},
		{weather.ZoneUpperAirways, "Eyes & Airways", cx, 49.0, 60.0},
		{weather.ZoneLungs, "Lungs & Bronchi", cx + 12.0, 83.0, 96.0},
		{weather.ZoneHeart, "Heart & Blood", hx, hy, 132.0},
	}
	labelX := 116.0
	for _, c := range callouts {
		z := zoneByID[c.id]
		name := z.Name
		if name == "" {
			name = c.fallbackName
		}
		pollStr := weather.HealthText(p.lm, "clean", "Clean")
		if len(z.Pollutants) > 0 {
			pollStr = strings.Join(z.Pollutants, " · ")
			if r := []rune(pollStr); len(r) > 19 {
				pollStr = string(r[:18]) + "…"
			}
		}
		zr, zg, zb := healthSeverityRGB(z.Level)

		cr.SetSourceRGBA(zr, zg, zb, 0.65)
		cr.SetLineWidth(0.9)
		cr.MoveTo(c.ax+4.0, c.ay)
		cr.LineTo(labelX-10.0, c.ry)
		cr.LineTo(labelX-4.0, c.ry)
		cr.Stroke()

		cr.SetSourceRGBA(zr, zg, zb, 1.0)
		cr.Arc(labelX+1.0, c.ry, 3.0, 0, 2*math.Pi)
		cr.Fill()

		maxTextW := W - (labelX + 8.0) - 6.0
		cr.SetSourceRGBA(1, 1, 1, 0.98)
		drawPangoText(cr, name, "Sans Bold", 9.5, labelX+8.0, c.ry+3.0-9.5*0.93, maxTextW)
		cr.SetSourceRGBA(zr, zg, zb, 0.95)
		drawPangoText(cr, pollStr, "Sans", 8.2, labelX+8.0, c.ry+14.0-8.2*0.93, maxTextW)
	}

	cr.Restore()
}

func (p *healthCityPanel) rebuildPollutantsAndProfiles() {
	// Clear pollutants
	p.pollutantsBox.GetChildren().Foreach(func(item interface{}) {
		if w, ok := item.(gtk.IWidget); ok {
			p.pollutantsBox.Remove(w)
		}
	})
	maxPolls := len(p.plan.Pollutants)
	if maxPolls > 6 {
		maxPolls = 6
	}
	if maxPolls == 0 {
		empty, _ := gtk.LabelNew("")
		empty.SetMarkup("<span font_size='8800' foreground='#bbbbbb'>" +
			glib.MarkupEscapeText(weather.HealthText(p.lm, "noPollutants", "No active pollutant readings yet")) + "</span>")
		empty.SetHAlign(gtk.ALIGN_START)
		p.pollutantsBox.PackStart(empty, false, false, 0)
	} else {
		for i := 0; i < maxPolls; i += 2 {
			row, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 6)
			row.SetHomogeneous(true)
			row.PackStart(p.makePollutantPill(p.plan.Pollutants[i]), true, true, 0)
			if i+1 < maxPolls {
				row.PackStart(p.makePollutantPill(p.plan.Pollutants[i+1]), true, true, 0)
			}
			p.pollutantsBox.PackStart(row, false, false, 0)
		}
	}
	p.pollutantsBox.ShowAll()

	// Clear profiles
	p.profilesBox.GetChildren().Foreach(func(item interface{}) {
		if w, ok := item.(gtk.IWidget); ok {
			p.profilesBox.Remove(w)
		}
	})
	maxProfs := len(p.plan.Profiles)
	if maxProfs > 2 {
		maxProfs = 2
	}
	expandSingle := maxProfs == 1
	for i := 0; i < maxProfs; i++ {
		card := p.makeProfileCard(p.plan.Profiles[i], expandSingle)
		p.profilesBox.PackStart(card, expandSingle, expandSingle, 0)
	}
	p.profilesBox.ShowAll()
}

func (p *healthCityPanel) makePollutantPill(it weather.HealthPollutantItem) *gtk.Box {
	hex := healthSeverityHex(it.Level)
	pill, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	pill.SetSizeRequest(154, 34)
	css, _ := gtk.CssProviderNew()
	_ = css.LoadFromData(fmt.Sprintf(`
		box {
			background-color: rgba(255, 255, 255, 0.06);
			border: 1px solid alpha(%s, 0.35);
			border-radius: 6px;
			padding: 3px 7px;
		}
	`, hex))
	if sc, err := pill.GetStyleContext(); err == nil {
		sc.AddProvider(css, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}

	topRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 4)
	symLbl, _ := gtk.LabelNew("")
	symLbl.SetMarkup(fmt.Sprintf("<span foreground='%s'>●</span> <span weight='bold' font_size='9500' foreground='#ffffff'>%s</span>",
		hex, glib.MarkupEscapeText(it.Symbol)))
	symLbl.SetHAlign(gtk.ALIGN_START)
	valLbl, _ := gtk.LabelNew("")
	valLbl.SetMarkup(fmt.Sprintf("<span font_size='9000' foreground='#eaeaea'>%s</span>",
		glib.MarkupEscapeText(it.ValueText)))
	valLbl.SetHAlign(gtk.ALIGN_END)
	topRow.PackStart(symLbl, false, false, 0)
	topRow.PackEnd(valLbl, false, false, 0)

	botRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 4)
	tgtLbl, _ := gtk.LabelNew("")
	tgtLbl.SetMarkup(fmt.Sprintf("<span font_size='7800' foreground='%s'>%s</span>",
		hex, glib.MarkupEscapeText(it.Targets)))
	tgtLbl.SetHAlign(gtk.ALIGN_START)

	bar, _ := gtk.DrawingAreaNew()
	bar.SetSizeRequest(44, 6)
	lvl := it.Level
	bar.Connect("draw", func(_ *gtk.DrawingArea, cr *cairo.Context) {
		r, g, b := healthSeverityRGB(lvl)
		paintRoundedRect(cr, 0, 1, 44, 3.5, 1.5, 1, 1, 1, 0.14)
		frac := float64(lvl) / 5.0
		if frac < 0.18 {
			frac = 0.18
		}
		paintRoundedRect(cr, 0, 1, 44*frac, 3.5, 1.5, r, g, b, 1.0)
	})
	botRow.PackStart(tgtLbl, false, false, 0)
	botRow.PackEnd(bar, false, false, 0)

	pill.PackStart(topRow, false, false, 0)
	pill.PackStart(botRow, false, false, 0)
	return pill
}

func (p *healthCityPanel) makeProfileCard(it weather.HealthProfileItem, expand bool) *gtk.Box {
	lvl := it.Level
	if it.IsAlert && lvl < 3 {
		lvl = 3
	} else if !it.IsAlert && lvl < 1 {
		lvl = 1
	}
	hex := healthSeverityHex(lvl)
	bgAlpha := 0.06
	borderAlpha := 0.22
	if it.IsAlert {
		bgAlpha = 0.14
		borderAlpha = 0.45
	}

	card, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	card.SetVExpand(expand)
	card.SetVAlign(gtk.ALIGN_FILL)
	css, _ := gtk.CssProviderNew()
	_ = css.LoadFromData(fmt.Sprintf(`
		box {
			background-color: alpha(%s, %.2f);
			border: 1px solid alpha(%s, %.2f);
			border-radius: 6px;
			padding: 3px 7px;
		}
	`, hex, bgAlpha, hex, borderAlpha))
	if sc, err := card.GetStyleContext(); err == nil {
		sc.AddProvider(css, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
	}

	inner, _ := gtk.BoxNew(gtk.ORIENTATION_VERTICAL, 2)
	inner.SetVAlign(gtk.ALIGN_CENTER)
	inner.SetVExpand(expand)

	topRow, _ := gtk.BoxNew(gtk.ORIENTATION_HORIZONTAL, 4)
	titleLbl, _ := gtk.LabelNew("")
	titleLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='9200' foreground='#ffffff'>%s %s</span>",
		glib.MarkupEscapeText(it.Icon), glib.MarkupEscapeText(it.Label)))
	titleLbl.SetHAlign(gtk.ALIGN_START)

	tagLbl, _ := gtk.LabelNew("")
	tagLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='8200' foreground='#ffffff'> %s </span>",
		glib.MarkupEscapeText(it.StatusTag)))
	p.applyBadgeCSS(tagLbl, lvl)

	topRow.PackStart(titleLbl, false, false, 0)
	topRow.PackEnd(tagLbl, false, false, 0)

	guideLbl, _ := gtk.LabelNew("")
	guideLbl.SetMarkup(fmt.Sprintf("<span font_size='8200' foreground='#dcdcdc'>%s</span>",
		glib.MarkupEscapeText(it.Guidance)))
	guideLbl.SetHAlign(gtk.ALIGN_START)
	guideLbl.SetXAlign(0)
	if expand {
		guideLbl.SetLineWrap(true)
	} else {
		guideLbl.SetEllipsize(pango.ELLIPSIZE_END)
	}

	inner.PackStart(topRow, false, false, 0)
	inner.PackStart(guideLbl, false, false, 0)
	card.PackStart(inner, expand, expand, 0)
	return card
}

func (p *healthCityPanel) loadIcon(iconCode string) {
	if iconCode == "" {
		return
	}
	p.lastIconCode = iconCode
	data, err := assets.Icons.ReadFile("icons/" + iconCode + ".png")
	if err != nil {
		return
	}
	loader, err := gdk.PixbufLoaderNew()
	if err != nil {
		return
	}
	defer loader.Close()
	if _, err := loader.Write(data); err != nil {
		return
	}
	if err := loader.Close(); err != nil {
		return
	}
	pb, err := loader.GetPixbuf()
	if err != nil || pb == nil {
		return
	}
	scaled, err := pb.ScaleSimple(26, 26, gdk.INTERP_BILINEAR)
	if err != nil || scaled == nil {
		return
	}
	// Same approach as the enhanced view: flatten the icon over the card tint
	// at the card's alpha so its background matches the overall transparency.
	size := 26
	if p.tintAlpha > 0 {
		scaled = compositeOverTint(scaled, p.tintAlpha)
		size += tintPadding * 2
	}
	p.icon.SetFromPixbuf(scaled)
	p.icon.SetSizeRequest(size, size)
}

// ── panelView interface implementation ────────────────────────────────────────

func (p *healthCityPanel) rootBox() *gtk.Box { return p.root }

func (p *healthCityPanel) tickerAllocation() *gtk.Allocation { return nil }

func (p *healthCityPanel) setIconSize(_ int) {}

func (p *healthCityPanel) setNoBackground(_ bool) {}

func (p *healthCityPanel) setTintAlpha(alpha float64) {
	p.tintAlpha = alpha
	if p.lastIconCode != "" {
		p.loadIcon(p.lastIconCode)
	}
}

func (p *healthCityPanel) applyDisplayFields(_ *config.DisplayFields) {}

func (p *healthCityPanel) applyPollutionRows(pf *config.PollutionFields) {
	p.pollutionFields = pf
	if p.lastData != nil {
		p.refreshHealth()
	}
}

func (p *healthCityPanel) setTimeDateFormat(tf config.TimeFormat, df config.DateFormat) {
	p.timeFormat = tf
	p.dateFormat = df
	p.refreshClock()
}

func (p *healthCityPanel) startClock() {
	p.refreshClock()
	p.clockTicker = time.NewTicker(time.Second)
	go func() {
		for {
			select {
			case <-p.clockStop:
				return
			case <-p.clockTicker.C:
				runOnUI(func() { p.refreshClock() })
			}
		}
	}()
}

func (p *healthCityPanel) stopClock() {
	if p.clockTicker != nil {
		p.clockTicker.Stop()
	}
	select {
	case <-p.clockStop:
	default:
		close(p.clockStop)
	}
}

func (p *healthCityPanel) refreshClock() {
	loc, err := time.LoadLocation(p.timezone)
	if err != nil {
		loc = time.UTC
	}
	now := time.Now().In(loc)
	timeStr := stripClockSeconds(weather.FormatTimeWithFormat(now, p.timezone, p.lm, p.timeFormat))
	dateStr := weather.FormatDateWithFormat(now, p.timezone, p.lm, p.dateFormat)
	p.timeLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='12500' foreground='#eaeaea'>%s</span>",
		glib.MarkupEscapeText(timeStr)))
	p.dateLbl.SetMarkup(fmt.Sprintf("<span font_size='9500' foreground='#cccccc'>%s</span>",
		glib.MarkupEscapeText(dateStr)))
}

func (p *healthCityPanel) update(d *weather.WeatherData, tempUnit config.TemperatureUnit, windUnit config.WindSpeedUnit, iconTheme ...config.IconTheme) {
	if d == nil {
		return
	}
	p.lastData = d
	p.lastUnit = tempUnit
	p.lastWindUnit = windUnit
	p.errorLbl.Hide()

	theme := config.IconThemeNew
	if len(iconTheme) > 0 {
		theme = iconTheme[0]
	}
	p.cityLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='14000' foreground='#ffffff'>%s, %s</span>",
		glib.MarkupEscapeText(d.CityName), glib.MarkupEscapeText(d.Region)))
	p.tempLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='15500' foreground='#ffffff'>%s</span>",
		glib.MarkupEscapeText(weather.FormatTemperature(d.Temperature, tempUnit))))

	iconCode := weather.MapConditionToIconWithTheme(d.IconCode, d.LocalTime, theme)
	p.loadIcon(iconCode)
	p.refreshHealth()
}

func (p *healthCityPanel) refreshHealth() {
	p.plan = weather.PlanHealthBody(p.pollutionFields, p.lastData, p.lm)

	p.uvLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='9000' foreground='#ffffff'> ☀ UV %.1f </span>", p.plan.UVIndex))
	p.applyBadgeCSS(p.uvLbl, p.plan.UVLevel)

	if p.plan.OverallLevel >= 1 {
		p.aqiLbl.SetMarkup(fmt.Sprintf("<span weight='bold' font_size='9500' foreground='#ffffff'> AQI %d · %s </span>",
			p.plan.OverallLevel, glib.MarkupEscapeText(p.plan.OverallLabel)))
	} else {
		p.aqiLbl.SetMarkup("<span weight='bold' font_size='9500' foreground='#ffffff'> AQI -- </span>")
	}
	p.applyBadgeCSS(p.aqiLbl, p.plan.OverallLevel)

	note := p.plan.SummaryNote
	if note == "" {
		note = weather.HealthText(p.lm, "summary.waiting", "Waiting for live air quality telemetry…")
	}
	p.summaryLbl.SetMarkup(fmt.Sprintf("<span font_size='9200' foreground='#ededed'>%s</span>", glib.MarkupEscapeText(note)))
	p.applySummaryBarCSS(p.plan.OverallLevel)

	p.rebuildPollutantsAndProfiles()
	p.bodyArea.QueueDraw()
	p.summaryDotArea.QueueDraw()
}

func (p *healthCityPanel) showError(isStale bool) {
	msg := "⚠ Fetch error"
	if isStale && p.lm != nil {
		if s := p.lm.T("panel.staleWarning"); s != "" && s != "panel.staleWarning" {
			msg = "⚠ " + s
		}
	}
	p.errorLbl.SetMarkup(fmt.Sprintf("<span font_size='9500' foreground='#ff8888'>%s</span>", glib.MarkupEscapeText(msg)))
	p.errorLbl.Show()
}

// drawPangoText draws text at (x, y) (top-left) in the current source colour
// using Pango, so glyphs missing from the primary font (CJK, Tamil, ...) fall
// back to a font that has them. cairo's toy ShowText API has no fallback and
// renders those characters as empty boxes. sizePx is an absolute pixel size.
// Text wider than maxW is shortened with a trailing ellipsis.
func drawPangoText(cr *cairo.Context, text, family string, sizePx, x, y, maxW float64) {
	layout := pango.CairoCreateLayout(cr)
	desc := pango.FontDescriptionFromString(family)
	desc.SetAbsoluteSize(sizePx * float64(pango.SCALE))
	layout.SetFontDescription(desc)
	layout.SetText(text, -1)
	if maxW > 0 {
		runes := []rune(text)
		for len(runes) > 1 {
			pw, _ := layout.GetSize()
			if float64(pw)/float64(pango.SCALE) <= maxW {
				break
			}
			runes = runes[:len(runes)-1]
			layout.SetText(strings.TrimRight(string(runes), " ·")+"…", -1)
		}
	}
	cr.MoveTo(x, y)
	pango.CairoShowLayout(cr, layout)
}
