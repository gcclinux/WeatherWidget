//go:build linux

package uitk

import (
	"weatherwidget/internal/config"
	"weatherwidget/internal/i18n"
	"weatherwidget/internal/weather"
)

// maxMetricTiles is the number of tiles in the metrics grid (3 columns x 2 rows).
const maxMetricTiles = 6

// maxEnhancedPollutants caps the pollutant columns in the enhanced view.
const maxEnhancedPollutants = 5

// visibleMetrics returns the metric tiles to show in the card's grid, in order,
// capped at maxMetricTiles. It mirrors the Windows UI: the Grid Content mode
// ("live", "today", "tomorrow") selects between real-time conditions (filtered
// by the Show* toggles) and a fixed set of six forecast tiles. When d is nil
// (no data yet) tiles are returned with "--" placeholders.
func visibleMetrics(df *config.DisplayFields, d *weather.WeatherData, tempUnit config.TemperatureUnit, windUnit config.WindSpeedUnit, timeFormat config.TimeFormat, lm *i18n.LocaleManager) []weather.MetricDisplay {
	if df == nil {
		df = config.DefaultDisplayFields()
	}
	switch config.NormalizeGridMode(df.GridMode) {
	case "today":
		return forecastMetrics(false, d, tempUnit, windUnit, lm)
	case "tomorrow":
		return forecastMetrics(true, d, tempUnit, windUnit, lm)
	}
	return liveMetrics(df, d, windUnit, timeFormat, lm)
}

type metricCandidate struct {
	show bool
	item weather.MetricDisplay
}

func liveMetrics(df *config.DisplayFields, d *weather.WeatherData, windUnit config.WindSpeedUnit, timeFormat config.TimeFormat, lm *i18n.LocaleManager) []weather.MetricDisplay {
	var (
		humidity, clouds, direction int
		wind, gust, dew, pressure   float64
		uv, vis, precipRate         float64
		sunrise, sunset             int64
		timezone                    string
	)
	if d != nil {
		humidity, wind, gust, dew, pressure, uv = d.Humidity, d.WindSpeed, d.WindGust, d.DewPoint, d.Pressure, d.UVIndex
		direction, clouds, vis = d.WindDirection, d.Clouds, d.Visibility
		sunrise, sunset = d.Sunrise, d.Sunset
		if d.PrecipRate != nil {
			precipRate = *d.PrecipRate
		}
		if !d.LocalTime.IsZero() {
			timezone = d.LocalTime.Location().String()
		}
	}
	candidates := []metricCandidate{
		{df.ShowHumidity, weather.HumidityDisplay(humidity, lm)},
		{df.ShowWind, weather.WindDisplay(wind, direction, windUnit, lm)},
		{df.ShowWindGust, weather.WindGustDisplay(gust, windUnit, lm)},
		{df.ShowDewPoint, weather.DewPointDisplay(dew, lm)},
		{df.ShowPressure, weather.PressureDisplay(pressure, lm)},
		{df.ShowUVIndex, weather.UVIndexDisplay(uv, lm)},
		{df.ShowSunrise, weather.SunriseDisplayWithFormat(sunrise, timezone, lm, timeFormat)},
		{df.ShowSunset, weather.SunsetDisplayWithFormat(sunset, timezone, lm, timeFormat)},
		{df.ShowClouds, weather.CloudsDisplay(clouds, lm)},
		{df.ShowVisibility, weather.VisibilityDisplay(vis, lm)},
		{df.ShowPrecipRate, weather.PrecipRateDisplay(precipRate, lm)},
	}
	var out []weather.MetricDisplay
	for _, c := range candidates {
		if !c.show {
			continue
		}
		if d == nil {
			c.item.Value = "--"
		}
		out = append(out, c.item)
		if len(out) == maxMetricTiles {
			break
		}
	}
	return out
}

func forecastMetrics(tomorrow bool, d *weather.WeatherData, tempUnit config.TemperatureUnit, windUnit config.WindSpeedUnit, lm *i18n.LocaleManager) []weather.MetricDisplay {
	var out []weather.MetricDisplay
	if d != nil && d.Forecast != nil {
		fc := d.Forecast
		if tomorrow {
			out = []weather.MetricDisplay{
				weather.ForecastTempMaxDisplay(fc.TomorrowTempMax, tempUnit, lm),
				weather.ForecastTempMinDisplay(fc.TomorrowTempMin, tempUnit, lm),
				weather.ForecastPrecipProbDisplay(fc.TomorrowPrecipProbMax, lm),
				weather.ForecastPrecipAmountDisplay(fc.TomorrowPrecipSumMM, lm),
				weather.ForecastUVMaxDisplay(fc.TomorrowUVMax, lm),
				weather.ForecastGustMaxDisplay(fc.TomorrowGustMax, windUnit, lm),
			}
		} else {
			out = []weather.MetricDisplay{
				weather.ForecastTempMaxDisplay(fc.TodayTempMax, tempUnit, lm),
				weather.ForecastTempMinDisplay(fc.TodayTempMin, tempUnit, lm),
				weather.ForecastPrecipProbDisplay(fc.TodayPrecipProbMax, lm),
				weather.ForecastPrecipAmountDisplay(fc.TodayPrecipSumMM, lm),
				weather.ForecastUVMaxDisplay(fc.TodayUVMax, lm),
				weather.ForecastGustMaxDisplay(fc.TodayGustMax, windUnit, lm),
			}
		}
		return out
	}
	// No forecast available yet: show the six tiles with placeholders.
	out = []weather.MetricDisplay{
		weather.ForecastTempMaxDisplay(nil, tempUnit, lm),
		weather.ForecastTempMinDisplay(nil, tempUnit, lm),
		weather.ForecastPrecipProbDisplay(0, lm),
		weather.ForecastPrecipAmountDisplay(nil, lm),
		weather.ForecastUVMaxDisplay(nil, lm),
		weather.ForecastGustMaxDisplay(nil, windUnit, lm),
	}
	out[2].Value = "--%"
	return out
}

// headlineValues returns the icon code, temperature, "feels like" and
// description strings for a card header. The icon, temperature and feels-like
// are always the current conditions, in every grid mode, so Today's and
// Tomorrow's Forecast only change the detail rows below the header. In a
// forecast mode the description is replaced by the short localized two-line
// forecast title, which keeps the card narrow.
func headlineValues(df *config.DisplayFields, d *weather.WeatherData, tempUnit config.TemperatureUnit, lm *i18n.LocaleManager) (iconCode, temp, feels, desc string) {
	iconCode = d.IconCode
	temp = weather.FormatTemperature(d.Temperature, tempUnit)
	feels = weather.FormatFeelsLike(d.FeelsLike, tempUnit)
	desc = weather.FormatDescription(d.Description, lm)
	if df == nil {
		return
	}
	if title := i18n.ForecastTitle(lm, config.NormalizeGridMode(df.GridMode)); title != "" {
		desc = title
	}
	return
}
