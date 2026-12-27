package weather

import (
	"fmt"
	"sort"
	"strings"

	"weatherwidget/internal/config"
	"weatherwidget/internal/i18n"
)

// BodyZoneID identifies one anatomical system highlighted in the Health & Air
// Quality human body illustration.
type BodyZoneID string

const (
	ZoneBrain        BodyZoneID = "brain"
	ZoneUpperAirways BodyZoneID = "upper"
	ZoneLungs        BodyZoneID = "lungs"
	ZoneHeart        BodyZoneID = "heart"
)

// BodyZoneImpact describes how the active pollutants affect one anatomical zone.
type BodyZoneImpact struct {
	ID                BodyZoneID `json:"id"`
	Name              string     `json:"name"`
	Level             int        `json:"level"`             // 0=no data, 1=Good .. 5=Very Poor
	Pollutants        []string   `json:"pollutants"`        // active symbols affecting this zone
	DominantPollutant string     `json:"dominantPollutant"` // highest-severity pollutant symbol
	Effect            string     `json:"effect"`            // concise physiological note
}

// HealthPollutantItem is one pollutant reading rendered in the Health view.
type HealthPollutantItem struct {
	Symbol    string `json:"symbol"`
	Name      string `json:"name"`
	ValueText string `json:"valueText"`
	Level     int    `json:"level"`   // 1..5
	Targets   string `json:"targets"` // e.g. "Lungs · Heart"
}

// HealthProfileItem summarizes live guidance for one selected health profile.
type HealthProfileItem struct {
	ID        string `json:"id"`
	Icon      string `json:"icon"`
	Label     string `json:"label"`
	StatusTag string `json:"statusTag"` // "Safe", "Caution", "Alert"
	Level     int    `json:"level"`     // 1..5
	IsAlert   bool   `json:"isAlert"`
	Guidance  string `json:"guidance"`
}

// HealthBodyPlan is the complete, platform-agnostic view model for the
// Health & Air Quality view of a single city card.
type HealthBodyPlan struct {
	HasData        bool                  `json:"hasData"`
	OverallLevel   int                   `json:"overallLevel"`
	OverallLabel   string                `json:"overallLabel"`
	DominantSymbol string                `json:"dominantSymbol"`
	DominantValue  string                `json:"dominantValue"`
	UVIndex        float64               `json:"uvIndex"`
	UVLevel        int                   `json:"uvLevel"` // 1..5
	UVLabel        string                `json:"uvLabel"`
	SummaryNote    string                `json:"summaryNote"`
	Zones          []BodyZoneImpact      `json:"zones"`
	Pollutants     []HealthPollutantItem `json:"pollutants"`
	Profiles       []HealthProfileItem   `json:"profiles"`
}

// pollutantBodyInfo maps each pollutant to the human body zones it affects,
// its short target-organ tag, and its concise physiological impact description
// (aligned with easysmartapps.co.uk/weatherwidget-environmental).
type pollutantBodyInfo struct {
	zones        []BodyZoneID
	targets      string
	effectLow    string // level 1-2
	effectRaised string // level 3-5
}

// HealthText returns the localized Health & Air Quality UI string for key
// (looked up as "health."+key), or fallback when no locale manager or
// translation is available.
func HealthText(lm *i18n.LocaleManager, key, fallback string) string {
	return tr(lm, "health."+key, fallback)
}

// organKeys maps the English organ words used in pollutantBodyInfo.targets to
// their locale key suffixes.
var organKeys = map[string]string{
	"Lungs": "organ.lungs", "Heart": "organ.heart", "Eyes": "organ.eyes",
	"Airways": "organ.airways", "Throat": "organ.throat", "Bronchi": "organ.bronchi",
	"Blood": "organ.blood", "Brain": "organ.brain", "Nose": "organ.nose",
	"Overall Air": "organ.overallAir",
}

// localizeTargets translates a "Lungs · Heart" target tag word by word.
func localizeTargets(targets string, lm *i18n.LocaleManager) string {
	parts := strings.Split(targets, " · ")
	for i, part := range parts {
		if k, ok := organKeys[part]; ok {
			parts[i] = HealthText(lm, k, part)
		}
	}
	return strings.Join(parts, " · ")
}

// raisedEffect returns the localized "raised level" effect text for a pollutant.
func raisedEffect(m PollutionMetric, lm *i18n.LocaleManager) string {
	info := pollutantBodyMap[m]
	if k, ok := effectKeys[m]; ok {
		return HealthText(lm, "effect.raised."+k, info.effectRaised)
	}
	return info.effectRaised
}

var effectKeys = map[PollutionMetric]string{
	MetricPM25: "pm25",
	MetricPM10: "pm10",
	MetricNO2:  "no2",
	MetricO3:   "o3",
	MetricSO2:  "so2",
	MetricCO:   "co",
	MetricNH3:  "nh3",
	MetricNO:   "no",
	MetricAQI:  "aqi",
}

var pollutantBodyMap = map[PollutionMetric]pollutantBodyInfo{
	MetricPM25: {
		zones:        []BodyZoneID{ZoneLungs, ZoneHeart, ZoneBrain},
		targets:      "Lungs · Heart",
		effectLow:    "Fine particles low — clear deep airways",
		effectRaised: "Fine particles reach deep alveoli & bloodstream",
	},
	MetricPM10: {
		zones:        []BodyZoneID{ZoneUpperAirways, ZoneLungs},
		targets:      "Eyes · Airways",
		effectLow:    "Coarse dust low — comfortable upper airways",
		effectRaised: "Coarse dust irritates eyes, throat & bronchi",
	},
	MetricNO2: {
		zones:        []BodyZoneID{ZoneUpperAirways, ZoneLungs},
		targets:      "Airways · Lungs",
		effectLow:    "Traffic fumes low — minimal airway irritation",
		effectRaised: "Inflames airways & lowers lung immunity",
	},
	MetricO3: {
		zones:        []BodyZoneID{ZoneLungs},
		targets:      "Lungs",
		effectLow:    "Ground ozone low — easy breathing outdoors",
		effectRaised: "Triggers coughing, chest tightness & lung irritation",
	},
	MetricSO2: {
		zones:        []BodyZoneID{ZoneUpperAirways, ZoneLungs},
		targets:      "Throat · Bronchi",
		effectLow:    "Sulphur gas low — no airway constriction",
		effectRaised: "Causes rapid bronchoconstriction & throat irritation",
	},
	MetricCO: {
		zones:        []BodyZoneID{ZoneHeart, ZoneBrain},
		targets:      "Blood · Brain",
		effectLow:    "Carbon monoxide low — normal O₂ delivery",
		effectRaised: "Binds haemoglobin, reducing O₂ to heart & brain",
	},
	MetricNH3: {
		zones:        []BodyZoneID{ZoneUpperAirways},
		targets:      "Eyes · Nose",
		effectLow:    "Ammonia low — no eye or sinus irritation",
		effectRaised: "Pungent alkaline vapour irritates eyes & nose",
	},
	MetricNO: {
		zones:        []BodyZoneID{ZoneUpperAirways, ZoneLungs},
		targets:      "Airways",
		effectLow:    "Nitric oxide low — minimal exhaust impact",
		effectRaised: "Oxidises into NO₂, irritating respiratory tract",
	},
	MetricAQI: {
		zones:        []BodyZoneID{ZoneLungs, ZoneUpperAirways},
		targets:      "Overall Air",
		effectLow:    "Composite air quality is favourable",
		effectRaised: "Elevated combined pollution load on airways",
	},
}

func healthProfileIcon(p config.TickerProfile) string {
	switch p {
	case config.TickerProfileActive:
		return "🏃"
	case config.TickerProfileFamily:
		return "🧒"
	case config.TickerProfileSensitive:
		return "🫁"
	case config.TickerProfileVentilation:
		return "🪟"
	default:
		return "🌿"
	}
}

func uvSeverity(uv float64) (int, string) {
	switch {
	case uv < 3:
		return 1, "Low"
	case uv < 6:
		return 2, "Moderate"
	case uv < 8:
		return 3, "High"
	case uv < 11:
		return 4, "Very High"
	default:
		return 5, "Extreme"
	}
}

// isMetricSelectedForHealth checks if the user enabled a pollutant in either
// the display fields or ticker fields.
func isMetricSelectedForHealth(fields *config.PollutionFields, m PollutionMetric) bool {
	if fields == nil {
		return false
	}
	switch m {
	case MetricAQI:
		return fields.ShowAQI || fields.TickerAQI
	case MetricCO:
		return fields.ShowCO || fields.TickerCO
	case MetricNO:
		return fields.ShowNO || fields.TickerNO
	case MetricNO2:
		return fields.ShowNO2 || fields.TickerNO2
	case MetricO3:
		return fields.ShowO3 || fields.TickerO3
	case MetricSO2:
		return fields.ShowSO2 || fields.TickerSO2
	case MetricNH3:
		return fields.ShowNH3 || fields.TickerNH3
	case MetricPM25:
		return fields.ShowPM25 || fields.TickerPM25
	case MetricPM10:
		return fields.ShowPM10 || fields.TickerPM10
	default:
		return false
	}
}

type metricReading struct {
	metric    PollutionMetric
	symbol    string
	name      string
	valueText string
	level     int
}

// PlanHealthBody computes the complete Health & Air Quality view model for one
// city, mapping active pollutants to human body zones and health profiles.
// Pure function: no UI or I/O dependencies, shared across macOS, GTK, Windows.
func PlanHealthBody(fields *config.PollutionFields, w *WeatherData, lm ...*i18n.LocaleManager) HealthBodyPlan {
	var localeMgr *i18n.LocaleManager
	if len(lm) > 0 {
		localeMgr = lm[0]
	}
	if fields == nil {
		fields = config.DefaultPollutionFields()
	}

	pd := PollutionOf(w)
	var selectedReadings []metricReading
	var presentReadings []metricReading

	for _, m := range PollutionMetricOrder {
		var (
			present   bool
			level     int
			valueText string
		)
		switch m {
		case MetricAQI:
			if pd.AQI != nil {
				present = true
				lvl := *pd.AQI
				if lvl < 1 {
					lvl = 1
				} else if lvl > 5 {
					lvl = 5
				}
				level = lvl
				valueText = FormatAQILocalized(lvl, localeMgr)
			}
		case MetricCO:
			if pd.CO != nil {
				present = true
				level = PollutantLevel(m, *pd.CO)
				valueText = FormatPollutant(*pd.CO)
			}
		case MetricNO:
			if pd.NO != nil {
				present = true
				level = PollutantLevel(m, *pd.NO)
				valueText = FormatPollutant(*pd.NO)
			}
		case MetricNO2:
			if pd.NO2 != nil {
				present = true
				level = PollutantLevel(m, *pd.NO2)
				valueText = FormatPollutant(*pd.NO2)
			}
		case MetricO3:
			if pd.O3 != nil {
				present = true
				level = PollutantLevel(m, *pd.O3)
				valueText = FormatPollutant(*pd.O3)
			}
		case MetricSO2:
			if pd.SO2 != nil {
				present = true
				level = PollutantLevel(m, *pd.SO2)
				valueText = FormatPollutant(*pd.SO2)
			}
		case MetricNH3:
			if pd.NH3 != nil {
				present = true
				level = PollutantLevel(m, *pd.NH3)
				valueText = FormatPollutant(*pd.NH3)
			}
		case MetricPM25:
			if pd.PM25 != nil {
				present = true
				level = PollutantLevel(m, *pd.PM25)
				valueText = FormatPollutant(*pd.PM25)
			}
		case MetricPM10:
			if pd.PM10 != nil {
				present = true
				level = PollutantLevel(m, *pd.PM10)
				valueText = FormatPollutant(*pd.PM10)
			}
		}
		if !present {
			continue
		}
		meta := pollutantMeta[m]
		r := metricReading{
			metric:    m,
			symbol:    meta.symbol,
			name:      tr(localeMgr, meta.nameKey, meta.nameFallback),
			valueText: valueText,
			level:     level,
		}
		presentReadings = append(presentReadings, r)
		if isMetricSelectedForHealth(fields, m) {
			selectedReadings = append(selectedReadings, r)
		}
	}

	// If the user hasn't toggled any specific pollutants yet, show all present
	// readings so the Health view is immediately informative out of the box.
	active := selectedReadings
	if len(active) == 0 {
		active = presentReadings
	}

	plan := HealthBodyPlan{
		HasData: len(active) > 0,
	}
	if w != nil {
		plan.UVIndex = w.UVIndex
		plan.UVLevel, plan.UVLabel = uvSeverity(w.UVIndex)
	}

	// Build pollutant list (skip AQI from individual bars if other specific
	// pollutants exist, since AQI is prominently displayed in the header badge;
	// keep AQI if it's the only reading).
	var specificCount int
	for _, r := range active {
		if r.metric != MetricAQI {
			specificCount++
		}
	}

	dominant := metricReading{level: 0}
	for _, r := range active {
		if r.level > dominant.level || (r.level == dominant.level && dominant.metric == MetricAQI && r.metric != MetricAQI) {
			dominant = r
		}
		if r.metric == MetricAQI && specificCount > 0 {
			continue
		}
		info := pollutantBodyMap[r.metric]
		plan.Pollutants = append(plan.Pollutants, HealthPollutantItem{
			Symbol:    r.symbol,
			Name:      r.name,
			ValueText: r.valueText,
			Level:     r.level,
			Targets:   localizeTargets(info.targets, localeMgr),
		})
	}

	// Sort pollutants by severity descending so the most concerning ones appear
	// first in the compact grid.
	sort.SliceStable(plan.Pollutants, func(i, j int) bool {
		return plan.Pollutants[i].Level > plan.Pollutants[j].Level
	})

	// Overall level: prefer API AQI if present, or highest active pollutant level.
	overallLevel := dominant.level
	if pd.AQI != nil && *pd.AQI >= 1 && *pd.AQI <= 5 {
		if *pd.AQI > overallLevel {
			overallLevel = *pd.AQI
		}
		if overallLevel == 0 {
			overallLevel = *pd.AQI
		}
	}
	plan.OverallLevel = overallLevel
	if overallLevel >= 1 {
		plan.OverallLabel = AQICategoryLocalized(overallLevel, localeMgr)
	}
	plan.DominantSymbol = dominant.symbol
	plan.DominantValue = dominant.valueText

	// Compute anatomical zone impacts.
	type zoneAccum struct {
		id       BodyZoneID
		name     string
		level    int
		dominant metricReading
		symbols  []string
		seen     map[string]bool
	}
	zoneDefs := []struct {
		id   BodyZoneID
		name string
	}{
		{ZoneBrain, HealthText(localeMgr, "zone.brain", "Brain & O₂")},
		{ZoneUpperAirways, HealthText(localeMgr, "zone.upper", "Eyes & Airways")},
		{ZoneLungs, HealthText(localeMgr, "zone.lungs", "Lungs & Bronchi")},
		{ZoneHeart, HealthText(localeMgr, "zone.heart", "Heart & Blood")},
	}
	accums := make(map[BodyZoneID]*zoneAccum, len(zoneDefs))
	for _, zd := range zoneDefs {
		accums[zd.id] = &zoneAccum{
			id:   zd.id,
			name: zd.name,
			seen: make(map[string]bool),
		}
	}

	for _, r := range active {
		if r.metric == MetricAQI && specificCount > 0 {
			continue
		}
		info := pollutantBodyMap[r.metric]
		for _, zid := range info.zones {
			// PM2.5 affects the brain primarily at elevated levels (>= 3);
			// keep Brain clean at low PM2.5 unless CO is present.
			if r.metric == MetricPM25 && zid == ZoneBrain && r.level < 3 {
				continue
			}
			za := accums[zid]
			if r.level > za.level {
				za.level = r.level
				za.dominant = r
			}
			if !za.seen[r.symbol] {
				za.seen[r.symbol] = true
				za.symbols = append(za.symbols, r.symbol)
			}
		}
	}

	for _, zd := range zoneDefs {
		za := accums[zd.id]
		effect := "Clean air — low stress"
		if za.level > 0 {
			info := pollutantBodyMap[za.dominant.metric]
			if za.level >= 3 {
				effect = info.effectRaised
			} else {
				effect = info.effectLow
			}
		}
		plan.Zones = append(plan.Zones, BodyZoneImpact{
			ID:                za.id,
			Name:              za.name,
			Level:             za.level,
			Pollutants:        za.symbols,
			DominantPollutant: za.dominant.symbol,
			Effect:            effect,
		})
	}

	// Summary note below the human body illustration.
	if dominant.level >= 3 {
		plan.SummaryNote = fmt.Sprintf("%s: %s", dominant.symbol, raisedEffect(dominant.metric, localeMgr))
	} else if overallLevel >= 1 {
		plan.SummaryNote = HealthText(localeMgr, "summary.clean", "Clean air — minimal physiological stress across all body systems")
	} else {
		plan.SummaryNote = HealthText(localeMgr, "summary.waiting", "Waiting for live air quality telemetry…")
	}

	// Health Profiles assessment.
	profiles := fields.SelectedProfiles()
	if len(profiles) == 0 {
		profiles = []config.TickerProfile{config.TickerProfileEveryday}
	}
	evalLevel := overallLevel
	if evalLevel < 1 {
		evalLevel = 1
	}
	for _, prof := range profiles {
		label, _, alertThreshold := tickerProfileDetails(prof, localeMgr)
		isAlert := overallLevel >= alertThreshold && overallLevel > 0
		statusTag := HealthText(localeMgr, "status.safe", "Safe")
		if isAlert {
			if overallLevel >= 4 {
				statusTag = HealthText(localeMgr, "status.alert", "Alert")
			} else {
				statusTag = HealthText(localeMgr, "status.caution", "Caution")
			}
		} else if overallLevel == 2 {
			statusTag = HealthText(localeMgr, "status.fair", "Fair")
		} else if overallLevel == 3 {
			statusTag = HealthText(localeMgr, "status.moderate", "Moderate")
		}
		guidance := tickerGuidance(prof, evalLevel, localeMgr)
		plan.Profiles = append(plan.Profiles, HealthProfileItem{
			ID:        string(prof),
			Icon:      healthProfileIcon(prof),
			Label:     label,
			StatusTag: statusTag,
			Level:     overallLevel,
			IsAlert:   isAlert,
			Guidance:  guidance,
		})
	}

	return plan
}
