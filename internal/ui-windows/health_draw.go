//go:build windows

package uiwindows

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"time"

	"golang.org/x/image/font"

	"weatherwidget/internal/config"
	"weatherwidget/internal/i18n"
	"weatherwidget/internal/weather"
)

const (
	healthCardW      = 580
	healthPadX       = 14
	healthPadY       = 12
	healthBodyBoxW   = 226
	healthBodyMinH   = 194
	healthRightColW  = 316
	healthColGap     = 10
	healthFooterH    = 24
	healthHeaderH    = 32
	healthSectionGap = 7
)

func healthSeverityRGBA(level int, a uint8) color.RGBA {
	switch level {
	case 1:
		return color.RGBA{34, 197, 94, a} // Emerald #22C55E
	case 2:
		return color.RGBA{132, 204, 22, a} // Lime    #84CC16
	case 3:
		return color.RGBA{245, 158, 11, a} // Amber   #F59E0B
	case 4:
		return color.RGBA{249, 115, 22, a} // Orange  #F97316
	case 5:
		return color.RGBA{239, 68, 68, a} // Red     #EF4444
	default:
		return color.RGBA{148, 163, 184, a} // Slate   #94A3B8
	}
}

// stripHealthClockSeconds removes ":SS" from "HH:MM:SS" or "HH:MM:SS AM/PM".
func stripHealthClockSeconds(t string) string {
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

func truncateText(text string, face font.Face, maxW int) string {
	if face == nil || maxW <= 0 || measureText(text, face) <= maxW {
		return text
	}
	runes := []rune(text)
	for len(runes) > 1 {
		runes = runes[:len(runes)-1]
		cand := strings.TrimRight(string(runes), " ·") + "…"
		if measureText(cand, face) <= maxW {
			return cand
		}
	}
	return "…"
}

// healthCardHeight computes the exact card height for one city based on how
// many pollutant rows (max 3 rows of 2) and profile cards (max 2) are active.
func healthCardHeight(plan weather.HealthBodyPlan) (cardH, bodyRowH int) {
	nPolls := min(len(plan.Pollutants), 6)
	pollRows := (nPolls + 1) / 2
	if pollRows == 0 {
		pollRows = 1
	}
	nProfs := min(len(plan.Profiles), 2)
	if nProfs == 0 {
		nProfs = 1
	}
	// Right column: pollHdr(14) + pollRows*(34+4) + gap(6) + profHdr(14) + nProfs*(34+4)
	rightH := 14 + pollRows*38 + 6 + 14 + nProfs*38
	bodyRowH = max(healthBodyMinH, rightH)
	cardH = healthPadY + healthHeaderH + 1 + healthSectionGap + bodyRowH + healthSectionGap + healthFooterH + healthPadY
	return cardH, bodyRowH
}

func (wd *WidgetDrawer) renderHealthView(
	cities []config.CityConfig,
	results []weather.WeatherResult,
	cfg *config.Config,
	lm *i18n.LocaleManager,
	now time.Time,
) *image.RGBA {
	const spacing = 6
	plans := make([]weather.HealthBodyPlan, len(cities))
	heights := make([]int, len(cities))
	bodyHeights := make([]int, len(cities))
	totalH := 0
	for i := range cities {
		var data *weather.WeatherData
		if i < len(results) {
			data = results[i].Data
		}
		plans[i] = weather.PlanHealthBody(cfg.GetPollutionFields(), data, lm)
		h, bh := healthCardHeight(plans[i])
		heights[i] = h
		bodyHeights[i] = bh
		totalH += h
	}
	totalH += (len(cities) - 1) * spacing
	dst := wd.frameBuffer(healthCardW, totalH)

	y := 0
	for i, city := range cities {
		var result *weather.WeatherResult
		if i < len(results) {
			result = &results[i]
		}
		wd.drawHealthCard(dst, image.Rect(0, y, healthCardW, y+heights[i]), city, result, plans[i], bodyHeights[i], cfg, lm, now)
		y += heights[i] + spacing
	}
	return dst
}

func (wd *WidgetDrawer) drawHealthCard(
	dst *image.RGBA,
	rect image.Rectangle,
	city config.CityConfig,
	result *weather.WeatherResult,
	plan weather.HealthBodyPlan,
	bodyRowH int,
	cfg *config.Config,
	lm *i18n.LocaleManager,
	now time.Time,
) {
	w, h := rect.Dx(), rect.Dy()
	var data *weather.WeatherData
	if result != nil {
		data = result.Data
	}

	// 1. Card background (day/night image + dark overlay, or border-only if NoBackground).
	isNight := false
	if data != nil && !data.LocalTime.IsZero() {
		isNight = weather.IsNight(data.LocalTime)
	}
	if cfg.NoBackground {
		strokeRoundedRect(dst, rect.Min.X, rect.Min.Y, w, h, 14, color.RGBA{255, 255, 255, 100}, 1)
	} else {
		if bg := wd.cardBackground(w, h, isNight, cfg.Opacity); bg != nil {
			draw.Draw(dst, rect, bg, image.Point{}, draw.Over)
		} else {
			fillRoundedRect(dst, rect.Min.X, rect.Min.Y, w, h, 14, color.RGBA{18, 22, 34, 220})
		}
		fillRoundedRect(dst, rect.Min.X, rect.Min.Y, w, h, 14, color.RGBA{0, 0, 0, 125})
		strokeRoundedRect(dst, rect.Min.X, rect.Min.Y, w, h, 14, color.RGBA{255, 255, 255, 42}, 1)
	}

	x0 := rect.Min.X + healthPadX
	y0 := rect.Min.Y + healthPadY
	innerW := w - 2*healthPadX

	// 2. Compact Weather Header (City, HH:MM without seconds, Date | Icon, Temp, UV, AQI).
	cityFace := wd.getFace(true, 14)
	timeFace := wd.getFace(true, 13)
	dateFace := wd.getFace(false, 10)
	tempFace := wd.getFace(true, 16)
	badgeFace := wd.getFace(true, 10)

	cityTitle := city.Name
	if city.Region != "" {
		cityTitle += ", " + city.Region
	}
	if data != nil && data.CityName != "" {
		cityTitle = data.CityName
		if data.Region != "" {
			cityTitle += ", " + data.Region
		}
	}
	hdrBaseY := y0 + 20
	drawText(dst, cityTitle, x0, hdrBaseY, cityFace, enhancedWhite)
	curX := x0 + measureText(cityTitle, cityFace) + 10

	timeStr := stripHealthClockSeconds(weather.FormatTimeWithFormat(now, city.Timezone, lm, cfg.TimeFormat))
	drawText(dst, timeStr, curX, hdrBaseY, timeFace, color.RGBA{235, 235, 235, 255})
	curX += measureText(timeStr, timeFace) + 8

	dateStr := weather.FormatDateWithFormat(now, city.Timezone, lm, cfg.DateFormat)
	drawText(dst, dateStr, curX, hdrBaseY, dateFace, color.RGBA{200, 200, 200, 255})

	// Right-aligned badges & temp
	aqiText := "AQI --"
	if plan.OverallLevel >= 1 {
		aqiText = fmt.Sprintf("AQI %d · %s", plan.OverallLevel, plan.OverallLabel)
	}
	aqiW := measureText(aqiText, badgeFace) + 14
	rx := x0 + innerW - aqiW
	fillRoundedRect(dst, rx, y0+5, aqiW, 20, 6, healthSeverityRGBA(plan.OverallLevel, 88))
	drawText(dst, aqiText, rx+7, y0+19, badgeFace, enhancedWhite)

	uvText := fmt.Sprintf("UV %.1f", plan.UVIndex)
	uvW := measureText(uvText, badgeFace) + 14
	rx -= uvW + 6
	fillRoundedRect(dst, rx, y0+5, uvW, 20, 6, healthSeverityRGBA(plan.UVLevel, 72))
	drawText(dst, uvText, rx+7, y0+19, badgeFace, enhancedWhite)

	tempStr := "--°C"
	if data != nil {
		tempStr = weather.FormatTemperature(data.Temperature, cfg.TemperatureUnit)
	}
	tempW := measureText(tempStr, tempFace)
	rx -= tempW + 8
	drawText(dst, tempStr, rx, hdrBaseY, tempFace, enhancedWhite)

	if data != nil {
		iconCode := weather.MapConditionToIconWithTheme(data.IconCode, data.LocalTime, cfg.IconTheme)
		if iconImg := wd.weatherIcon("icons/"+iconCode+".png", now); iconImg != nil {
			rx -= 30
			drawImage(dst, iconImg, rx, y0+2, 26, 26)
		}
	}

	// Header divider
	divY := y0 + healthHeaderH
	drawHorizontalLine(dst, x0, x0+innerW-1, divY, color.RGBA{255, 255, 255, 32})

	// 3. Main 2-Column Body
	bodyTop := divY + healthSectionGap
	bodyRect := image.Rect(x0, bodyTop, x0+healthBodyBoxW, bodyTop+bodyRowH)
	wd.drawHealthBodyIllustration(dst, bodyRect, plan)

	// Right column: Pollutants + Health Profiles
	rightX := x0 + healthBodyBoxW + healthColGap
	ry := bodyTop

	hdrSmallFace := wd.getFace(true, 9)
	drawText(dst, weather.HealthText(lm, "section.pollutants", "AIR QUALITY & POLLUTANTS"), rightX, ry+10, hdrSmallFace, color.RGBA{185, 185, 185, 255})
	ry += 15

	nPolls := min(len(plan.Pollutants), 6)
	const pillW = 155
	const pillH = 34
	if nPolls == 0 {
		drawText(dst, weather.HealthText(lm, "noPollutants", "No active pollutant readings yet"), rightX, ry+18, wd.getFace(false, 10), color.RGBA{190, 190, 190, 255})
		ry += 38
	} else {
		for i := 0; i < nPolls; i += 2 {
			wd.drawHealthPollutantPill(dst, image.Rect(rightX, ry, rightX+pillW, ry+pillH), plan.Pollutants[i])
			if i+1 < nPolls {
				wd.drawHealthPollutantPill(dst, image.Rect(rightX+pillW+6, ry, rightX+2*pillW+6, ry+pillH), plan.Pollutants[i+1])
			}
			ry += pillH + 4
		}
	}

	ry += 4
	drawText(dst, weather.HealthText(lm, "section.profiles", "HEALTH PROFILES"), rightX, ry+10, hdrSmallFace, color.RGBA{185, 185, 185, 255})
	ry += 15

	nProfs := min(len(plan.Profiles), 2)
	remainingH := (bodyTop + bodyRowH) - ry
	for i := 0; i < nProfs; i++ {
		ph := 34
		if nProfs == 1 && remainingH > ph {
			// Single profile expands cleanly to align flush with the bottom of the body panel.
			ph = remainingH
		}
		wd.drawHealthProfileCard(dst, image.Rect(rightX, ry, rightX+healthRightColW, ry+ph), plan.Profiles[i])
		ry += ph + 4
	}

	// 4. Full-Width Physiological Summary Footer Bar
	footY := bodyTop + bodyRowH + healthSectionGap
	bgA := uint8(36)
	bdA := uint8(64)
	if plan.OverallLevel >= 3 {
		bgA = 56
		bdA = 115
	}
	fillRoundedRect(dst, x0, footY, innerW, healthFooterH, 6, healthSeverityRGBA(plan.OverallLevel, bgA))
	strokeRoundedRect(dst, x0, footY, innerW, healthFooterH, 6, healthSeverityRGBA(plan.OverallLevel, bdA), 1)
	fillCircleAA(dst, float64(x0+12), float64(footY+healthFooterH/2), 3.5, healthSeverityRGBA(plan.OverallLevel, 255))

	note := weather.StripEmoji(plan.SummaryNote)
	if note == "" {
		note = weather.HealthText(lm, "summary.waiting", "Waiting for live air quality telemetry…")
	}
	sumFace := wd.getFace(false, 10)
	note = truncateText(note, sumFace, innerW-32)
	drawText(dst, note, x0+22, footY+16, sumFace, color.RGBA{238, 238, 238, 255})
}

func (wd *WidgetDrawer) drawHealthPollutantPill(dst *image.RGBA, r image.Rectangle, it weather.HealthPollutantItem) {
	fillRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 6, color.RGBA{255, 255, 255, 16})
	strokeRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 6, healthSeverityRGBA(it.Level, 90), 1)

	fillCircleAA(dst, float64(r.Min.X+10), float64(r.Min.Y+11), 3.2, healthSeverityRGBA(it.Level, 255))
	symFace := wd.getFace(true, 10)
	valFace := wd.getFace(false, 9.5)
	tgtFace := wd.getFace(false, 8.5)

	drawText(dst, it.Symbol, r.Min.X+18, r.Min.Y+14, symFace, enhancedWhite)
	vw := measureText(it.ValueText, valFace)
	drawText(dst, it.ValueText, r.Max.X-7-vw, r.Min.Y+14, valFace, color.RGBA{235, 235, 235, 255})

	drawText(dst, it.Targets, r.Min.X+7, r.Max.Y-5, tgtFace, healthSeverityRGBA(it.Level, 235))

	// Mini severity bar
	barX := r.Max.X - 7 - 44
	barY := r.Max.Y - 10
	fillRoundedRect(dst, barX, barY, 44, 4, 2, color.RGBA{255, 255, 255, 32})
	fw := max(8, (44*it.Level)/5)
	fillRoundedRect(dst, barX, barY, fw, 4, 2, healthSeverityRGBA(it.Level, 255))
}

func (wd *WidgetDrawer) drawHealthProfileCard(dst *image.RGBA, r image.Rectangle, it weather.HealthProfileItem) {
	lvl := it.Level
	if it.IsAlert && lvl < 3 {
		lvl = 3
	} else if !it.IsAlert && lvl < 1 {
		lvl = 1
	}
	bgA := uint8(18)
	bdA := uint8(58)
	if it.IsAlert {
		bgA = 36
		bdA = 115
	}
	fillRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 6, healthSeverityRGBA(lvl, bgA))
	strokeRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 6, healthSeverityRGBA(lvl, bdA), 1)

	titleFace := wd.getFace(true, 10)
	tagFace := wd.getFace(true, 8.5)
	guideFace := wd.getFace(false, 9)

	// Vertically center the two-line content inside the card (adapts cleanly for expanded single profile).
	midY := r.Min.Y + r.Dy()/2
	titleY := midY - 3
	guideY := midY + 11

	drawText(dst, it.Label, r.Min.X+8, titleY, titleFace, enhancedWhite)

	tagW := measureText(it.StatusTag, tagFace) + 10
	tx := r.Max.X - 7 - tagW
	fillRoundedRect(dst, tx, titleY-11, tagW, 14, 4, healthSeverityRGBA(lvl, 90))
	drawText(dst, it.StatusTag, tx+5, titleY-1, tagFace, enhancedWhite)

	guide := weather.StripEmoji(it.Guidance)
	guide = truncateText(guide, guideFace, r.Dx()-16)
	drawText(dst, guide, r.Min.X+8, guideY, guideFace, color.RGBA{220, 220, 220, 255})
}

func (wd *WidgetDrawer) drawHealthBodyIllustration(dst *image.RGBA, r image.Rectangle, plan weather.HealthBodyPlan) {
	fillRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 10, color.RGBA{10, 18, 33, 140})
	strokeRoundedRect(dst, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), 10, color.RGBA{255, 255, 255, 42}, 1)

	// Subtle horizontal HUD gridlines
	for gy := r.Min.Y + 14; gy < r.Max.Y-8; gy += 16 {
		drawHorizontalLine(dst, r.Min.X+8, r.Max.X-8, gy, color.RGBA{255, 255, 255, 10})
	}

	zoneByID := map[weather.BodyZoneID]weather.BodyZoneImpact{}
	for _, z := range plan.Zones {
		zoneByID[z.ID] = z
	}
	lvlBrain := zoneByID[weather.ZoneBrain].Level
	lvlUpper := zoneByID[weather.ZoneUpperAirways].Level
	lvlLungs := zoneByID[weather.ZoneLungs].Level
	lvlHeart := zoneByID[weather.ZoneHeart].Level

	// Center the 194px anatomical diagram vertically within r.
	oy := r.Min.Y + (r.Dy()-194)/2
	cx := float64(r.Min.X + 56)

	silFill := color.RGBA{140, 198, 255, 26}
	silStroke := color.RGBA{200, 228, 255, 145}

	// Head
	fillEllipseAA(dst, cx, float64(oy+29), 14.5, 17.0, silFill)
	strokeEllipseAA(dst, cx, float64(oy+29), 14.5, 17.0, silStroke)

	// Neck + torso + shoulders + arms + legs (clean rounded geometric anatomy)
	fillRoundedRect(dst, int(cx)-6, oy+45, 12, 13, 3, silFill)
	fillRoundedRect(dst, int(cx)-22, oy+56, 44, 86, 12, silFill)
	strokeRoundedRect(dst, int(cx)-22, oy+56, 44, 86, 12, silStroke, 1)
	// Arms
	fillRoundedRect(dst, int(cx)-34, oy+62, 10, 62, 5, silFill)
	strokeRoundedRect(dst, int(cx)-34, oy+62, 10, 62, 5, silStroke, 1)
	fillRoundedRect(dst, int(cx)+24, oy+62, 10, 62, 5, silFill)
	strokeRoundedRect(dst, int(cx)+24, oy+62, 10, 62, 5, silStroke, 1)
	// Legs
	fillRoundedRect(dst, int(cx)-18, oy+140, 14, 40, 4, silFill)
	strokeRoundedRect(dst, int(cx)-18, oy+140, 14, 40, 4, silStroke, 1)
	fillRoundedRect(dst, int(cx)+4, oy+140, 14, 40, 4, silFill)
	strokeRoundedRect(dst, int(cx)+4, oy+140, 14, 40, 4, silStroke, 1)

	// 1. Brain glow + lobes
	fillRadialGlow(dst, cx, float64(oy+24), 14, healthSeverityRGBA(lvlBrain, 110))
	fillEllipseAA(dst, cx-4.5, float64(oy+24), 5.0, 6.5, healthSeverityRGBA(lvlBrain, 130))
	fillEllipseAA(dst, cx+4.5, float64(oy+24), 5.0, 6.5, healthSeverityRGBA(lvlBrain, 130))

	// 2. Eyes & Upper Airways (trachea + bronchi fork)
	fillRadialGlow(dst, cx, float64(oy+46), 12, healthSeverityRGBA(lvlUpper, 95))
	cUpper := healthSeverityRGBA(lvlUpper, 235)
	fillCircleAA(dst, cx-4.5, float64(oy+35), 1.8, cUpper)
	fillCircleAA(dst, cx+4.5, float64(oy+35), 1.8, cUpper)
	drawLineAA(dst, cx, float64(oy+40), cx, float64(oy+69), cUpper)
	drawLineAA(dst, cx+1, float64(oy+40), cx+1, float64(oy+69), cUpper)
	drawLineAA(dst, cx, float64(oy+68), cx-8, float64(oy+75), cUpper)
	drawLineAA(dst, cx, float64(oy+68), cx+8, float64(oy+75), cUpper)

	// 3. Lungs & Bronchi
	fillRadialGlow(dst, cx, float64(oy+85), 24, healthSeverityRGBA(lvlLungs, 105))
	fillEllipseAA(dst, cx-10.5, float64(oy+85), 7.5, 16.5, healthSeverityRGBA(lvlLungs, 125))
	strokeEllipseAA(dst, cx-10.5, float64(oy+85), 7.5, 16.5, healthSeverityRGBA(lvlLungs, 235))
	fillEllipseAA(dst, cx+10.5, float64(oy+85), 7.5, 16.5, healthSeverityRGBA(lvlLungs, 125))
	strokeEllipseAA(dst, cx+10.5, float64(oy+85), 7.5, 16.5, healthSeverityRGBA(lvlLungs, 235))

	// 4. Heart & Blood
	hx, hy := cx+4.5, float64(oy+97)
	fillRadialGlow(dst, hx, hy, 13, healthSeverityRGBA(lvlHeart, 130))
	fillCircleAA(dst, hx-2.5, hy-2.0, 3.8, healthSeverityRGBA(lvlHeart, 215))
	fillCircleAA(dst, hx+2.5, hy-2.0, 3.8, healthSeverityRGBA(lvlHeart, 215))
	fillCircleAA(dst, hx, hy+2.0, 4.2, healthSeverityRGBA(lvlHeart, 215))

	// 5. Right-side callouts with leader lines
	type callout struct {
		id           weather.BodyZoneID
		fallbackName string
		ax, ay       float64
		ry           int
	}
	callouts := []callout{
		{weather.ZoneBrain, "Brain & O2", cx, float64(oy + 24), oy + 24},
		{weather.ZoneUpperAirways, "Eyes & Airways", cx, float64(oy + 49), oy + 60},
		{weather.ZoneLungs, "Lungs & Bronchi", cx + 12, float64(oy + 84), oy + 96},
		{weather.ZoneHeart, "Heart & Blood", hx, hy, oy + 132},
	}

	labelX := r.Min.X + 116
	nameFace := wd.getFace(true, 9.5)
	subFace := wd.getFace(false, 8.5)
	maxLblW := r.Max.X - (labelX + 8) - 6

	for _, c := range callouts {
		z := zoneByID[c.id]
		name := z.Name
		if name == "" {
			name = c.fallbackName
		}
		pollStr := "Clean"
		if len(z.Pollutants) > 0 {
			pollStr = strings.Join(z.Pollutants, " · ")
		}
		pollStr = truncateText(pollStr, subFace, maxLblW)
		zc := healthSeverityRGBA(z.Level, 255)
		lineC := healthSeverityRGBA(z.Level, 165)

		drawLineAA(dst, c.ax+4, c.ay, float64(labelX-10), float64(c.ry), lineC)
		drawLineAA(dst, float64(labelX-10), float64(c.ry), float64(labelX-4), float64(c.ry), lineC)
		fillCircleAA(dst, float64(labelX+1), float64(c.ry), 3.0, zc)

		drawText(dst, name, labelX+8, c.ry+3, nameFace, enhancedWhite)
		drawText(dst, pollStr, labelX+8, c.ry+14, subFace, zc)
	}
}

// ── Lightweight pure-Go anti-aliased shape primitives for health_draw ─────────

func fillCircleAA(dst *image.RGBA, cx, cy, r float64, c color.RGBA) {
	fillEllipseAA(dst, cx, cy, r, r, c)
}

func fillEllipseAA(dst *image.RGBA, cx, cy, rx, ry float64, c color.RGBA) {
	minX, maxX := int(math.Floor(cx-rx-1)), int(math.Ceil(cx+rx+1))
	minY, maxY := int(math.Floor(cy-ry-1)), int(math.Ceil(cy+ry+1))
	for py := minY; py <= maxY; py++ {
		dy := (float64(py) + 0.5 - cy) / ry
		for px := minX; px <= maxX; px++ {
			dx := (float64(px) + 0.5 - cx) / rx
			d := math.Sqrt(dx*dx + dy*dy)
			if d <= 1.0 {
				edge := (1.0 - d) * min(rx, ry)
				if edge >= 1.0 {
					blendPixel(dst, px, py, c)
				} else if edge > 0 {
					blendPixel(dst, px, py, color.RGBA{c.R, c.G, c.B, uint8(float64(c.A) * edge)})
				}
			}
		}
	}
}

func strokeEllipseAA(dst *image.RGBA, cx, cy, rx, ry float64, c color.RGBA) {
	minX, maxX := int(math.Floor(cx-rx-2)), int(math.Ceil(cx+rx+2))
	minY, maxY := int(math.Floor(cy-ry-2)), int(math.Ceil(cy+ry+2))
	scale := min(rx, ry)
	for py := minY; py <= maxY; py++ {
		dy := (float64(py) + 0.5 - cy) / ry
		for px := minX; px <= maxX; px++ {
			dx := (float64(px) + 0.5 - cx) / rx
			dist := math.Abs(math.Sqrt(dx*dx+dy*dy)-1.0) * scale
			if dist < 1.1 {
				a := uint8(float64(c.A) * (1.1 - dist) / 1.1)
				blendPixel(dst, px, py, color.RGBA{c.R, c.G, c.B, a})
			}
		}
	}
}

func fillRadialGlow(dst *image.RGBA, cx, cy, r float64, c color.RGBA) {
	minX, maxX := int(math.Floor(cx-r)), int(math.Ceil(cx+r))
	minY, maxY := int(math.Floor(cy-r)), int(math.Ceil(cy+r))
	for py := minY; py <= maxY; py++ {
		dy := float64(py) + 0.5 - cy
		for px := minX; px <= maxX; px++ {
			dx := float64(px) + 0.5 - cx
			d := math.Sqrt(dx*dx + dy*dy)
			if d < r {
				t := 1.0 - d/r
				a := uint8(float64(c.A) * t * t)
				blendPixel(dst, px, py, color.RGBA{c.R, c.G, c.B, a})
			}
		}
	}
}

func drawLineAA(dst *image.RGBA, x0, y0, x1, y1 float64, c color.RGBA) {
	dx, dy := x1-x0, y1-y0
	steps := int(math.Ceil(math.Hypot(dx, dy)))
	if steps == 0 {
		blendPixel(dst, int(math.Round(x0)), int(math.Round(y0)), c)
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		px := int(math.Round(x0 + dx*t))
		py := int(math.Round(y0 + dy*t))
		blendPixel(dst, px, py, c)
	}
}
