package weather

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"weatherwidget/internal/config"
	"weatherwidget/internal/i18n"
)

func TestFormatTemperature(t *testing.T) {
	tests := []struct {
		input    int
		unit     config.TemperatureUnit
		expected string
	}{
		{24, config.TemperatureUnitCelsius, "24°C"},
		{0, config.TemperatureUnitCelsius, "0°C"},
		{-5, config.TemperatureUnitCelsius, "-5°C"},
		{100, config.TemperatureUnitCelsius, "100°C"},
		{-40, config.TemperatureUnitCelsius, "-40°C"},
		// Fahrenheit spot-checks
		{0, config.TemperatureUnitFahrenheit, "32°F"},
		{100, config.TemperatureUnitFahrenheit, "212°F"},
		{-40, config.TemperatureUnitFahrenheit, "-40°F"},
		// Invalid unit defaults to Celsius
		{20, config.TemperatureUnit("invalid"), "20°C"},
	}
	for _, tc := range tests {
		got := FormatTemperature(tc.input, tc.unit)
		if got != tc.expected {
			t.Errorf("FormatTemperature(%d, %q) = %q, want %q", tc.input, tc.unit, got, tc.expected)
		}
	}
}

func TestConvertToFahrenheit(t *testing.T) {
	tests := []struct {
		celsius  int
		expected int
	}{
		{0, 32},
		{100, 212},
		{-40, -40},
		{37, 99},
	}
	for _, tc := range tests {
		got := ConvertToFahrenheit(tc.celsius)
		if got != tc.expected {
			t.Errorf("ConvertToFahrenheit(%d) = %d, want %d", tc.celsius, got, tc.expected)
		}
	}
}

func TestFormatCityRegion(t *testing.T) {
	tests := []struct {
		name, region, expected string
	}{
		{"Holambra", "SP", "Holambra, SP"},
		{"São Paulo", "SP", "São Paulo, SP"},
		{"New York", "NY", "New York, NY"},
	}
	for _, tc := range tests {
		got := FormatCityRegion(tc.name, tc.region)
		if got != tc.expected {
			t.Errorf("FormatCityRegion(%q, %q) = %q, want %q", tc.name, tc.region, got, tc.expected)
		}
	}
}

func TestFormatDateTime(t *testing.T) {
	// 2024-01-05 09:03:07 UTC
	ts := time.Date(2024, 1, 5, 9, 3, 7, 0, time.UTC)

	got := FormatDateTime(ts, "UTC", nil)
	expected := "05/01/2024 - 09:03:07"
	if got != expected {
		t.Errorf("FormatDateTime(UTC) = %q, want %q", got, expected)
	}

	// America/Sao_Paulo is UTC-3
	got = FormatDateTime(ts, "America/Sao_Paulo", nil)
	expected = "05/01/2024 - 06:03:07"
	if got != expected {
		t.Errorf("FormatDateTime(America/Sao_Paulo) = %q, want %q", got, expected)
	}
}

func TestFormatDateTimeZeroPadding(t *testing.T) {
	// Ensure zero-padding for single-digit day, month, hours, minutes, seconds
	ts := time.Date(2024, 3, 2, 1, 5, 8, 0, time.UTC)
	got := FormatDateTime(ts, "UTC", nil)
	expected := "02/03/2024 - 01:05:08"
	if got != expected {
		t.Errorf("FormatDateTime zero-padding = %q, want %q", got, expected)
	}
}

func TestFormatDateTimeInvalidTimezone(t *testing.T) {
	ts := time.Date(2024, 6, 15, 12, 30, 45, 0, time.UTC)
	got := FormatDateTime(ts, "Invalid/Timezone", nil)
	expected := "15/06/2024 - 12:30:45" // Falls back to UTC
	if got != expected {
		t.Errorf("FormatDateTime(invalid tz) = %q, want %q", got, expected)
	}
}

func TestMapConditionToIcon(t *testing.T) {
	// Use a daytime timestamp so conditions map to day icons.
	daytime := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)

	expectedDay := map[string]string{
		IconClear:        "day/clear_day",
		IconMoon:         "day/clear_day",
		IconPartlyCloudy: "day/partly_cloudy_day",
		IconCloudy:       "day/cloudy_day",
		IconCloudyMoon:   "day/cloudy_day",
		IconRain:         "day/rain_day",
		IconHeavyRain:    "day/heavy_rain_day",
		IconSnow:         "day/snow_day",
		IconStorm:        "day/storm_day",
		IconFog:          "day/fog_day",
		IconWind:         "day/wind_day",
	}

	for code, want := range expectedDay {
		got := MapConditionToIcon(code, daytime)
		if got != want {
			t.Errorf("MapConditionToIcon(%q, daytime) = %q, want %q", code, got, want)
		}
	}

	// Unknown codes should default to "day/cloudy_day" during daytime
	unknowns := []string{"unknown", "xyz", "", "random_condition"}
	for _, code := range unknowns {
		got := MapConditionToIcon(code, daytime)
		if got != "day/cloudy_day" {
			t.Errorf("MapConditionToIcon(%q, daytime) = %q, want %q", code, got, "day/cloudy_day")
		}
	}
}

func TestMapConditionToIcon_NighttimeSwaps(t *testing.T) {
	night := time.Date(2024, 6, 15, 21, 0, 0, 0, time.UTC)
	earlyMorning := time.Date(2024, 6, 15, 3, 0, 0, 0, time.UTC)
	dawn := time.Date(2024, 6, 15, 6, 0, 0, 0, time.UTC)
	dusk := time.Date(2024, 6, 15, 18, 0, 0, 0, time.UTC)

	// Dawn (06:00) is daytime
	if got := MapConditionToIcon(IconClear, dawn); got != "day/clear_day" {
		t.Errorf("MapConditionToIcon(%q, 06:00) = %q, want %q", IconClear, got, "day/clear_day")
	}

	// Dusk (18:00) is nighttime
	if got := MapConditionToIcon(IconClear, dusk); got != "night/clear_night" {
		t.Errorf("MapConditionToIcon(%q, 18:00) = %q, want %q", IconClear, got, "night/clear_night")
	}

	// 21:00 is nighttime for all conditions
	expectedNight := map[string]string{
		IconClear:        "night/clear_night",
		IconMoon:         "night/clear_night",
		IconPartlyCloudy: "night/partly_cloudy_night",
		IconCloudy:       "night/cloudy_night",
		IconCloudyMoon:   "night/cloudy_night",
		IconRain:         "night/rain_night",
		IconHeavyRain:    "night/heavy_rain_night",
		IconSnow:         "night/snow_night",
		IconStorm:        "night/storm_night",
		IconFog:          "night/fog_night",
		IconWind:         "night/wind_night",
	}

	for code, want := range expectedNight {
		got := MapConditionToIcon(code, night)
		if got != want {
			t.Errorf("MapConditionToIcon(%q, 21:00) = %q, want %q", code, got, want)
		}
		gotEarly := MapConditionToIcon(code, earlyMorning)
		if gotEarly != want {
			t.Errorf("MapConditionToIcon(%q, 03:00) = %q, want %q", code, gotEarly, want)
		}
	}
}

func TestMapConditionToIconWithTheme_Original(t *testing.T) {
	daytime := time.Date(2024, 6, 15, 12, 0, 0, 0, time.UTC)
	nighttime := time.Date(2024, 6, 15, 22, 0, 0, 0, time.UTC)

	expectedDay := map[string]string{
		IconClear:        "original/clear",
		IconMoon:         "original/clear",
		IconPartlyCloudy: "original/partly_cloudy",
		IconCloudy:       "original/cloudy",
		IconCloudyMoon:   "original/cloudy",
		IconRain:         "original/rain",
		IconHeavyRain:    "original/heavy_rain",
		IconSnow:         "original/snow",
		IconStorm:        "original/storm",
		IconFog:          "original/fog",
		IconWind:         "original/wind",
	}

	for code, want := range expectedDay {
		got := MapConditionToIconWithTheme(code, daytime, config.IconThemeOriginal)
		if got != want {
			t.Errorf("MapConditionToIconWithTheme(%q, daytime, original) = %q, want %q", code, got, want)
		}
	}

	expectedNight := map[string]string{
		IconClear:        "original/moon",
		IconMoon:         "original/moon",
		IconPartlyCloudy: "original/cloudy_moon",
		IconCloudy:       "original/cloudy_moon",
		IconCloudyMoon:   "original/cloudy_moon",
		IconRain:         "original/rain",
		IconHeavyRain:    "original/heavy_rain",
		IconSnow:         "original/snow",
		IconStorm:        "original/storm",
		IconFog:          "original/fog",
		IconWind:         "original/wind",
	}

	for code, want := range expectedNight {
		got := MapConditionToIconWithTheme(code, nighttime, config.IconThemeOriginal)
		if got != want {
			t.Errorf("MapConditionToIconWithTheme(%q, nighttime, original) = %q, want %q", code, got, want)
		}
	}
}

func TestFormatDescription(t *testing.T) {
	lm, err := i18n.NewLocaleManager(i18n.LocaleFS)
	if err != nil {
		t.Fatalf("NewLocaleManager error = %v", err)
	}

	tests := []struct {
		desc     string
		locale   string
		expected string
	}{
		{"clear sky", "pt-BR", "Céu limpo"},
		{"overcast clouds", "de-DE", "Bedeckt"},
		{"broken clouds", "es-ES", "Nubes dispersas"},
		{"few clouds", "fr-FR", "Peu de nuages"},
		{"scattered clouds", "it-IT", "Nuvole sparse"},
		{"light rain", "nl-NL", "Lichte regen"},
		{"moderate rain", "pl-PL", "Umiarkowany deszcz"},
		{"heavy intensity rain", "tr-TR", "Kuvvetli yağmurlu"},
		{"very heavy rain", "en-GB", "Very Heavy Rain"},
		// Mixed case input
		{"CLEAR SKY", "pt-BR", "Céu limpo"},
		{"  light rain  ", "en-GB", "Light Rain"},
		// Fallback for unknown condition
		{"unusual hurricane", "pt-BR", "Unusual Hurricane"},
		{"", "pt-BR", ""},
	}

	for _, tc := range tests {
		if tc.locale != "" {
			_ = lm.SetLocale(tc.locale)
		}
		got := FormatDescription(tc.desc, lm)
		if got != tc.expected {
			t.Errorf("FormatDescription(%q, %s) = %q, want %q", tc.desc, tc.locale, got, tc.expected)
		}
	}

	// Test with nil LocaleManager
	if got := FormatDescription("clear sky", nil); got != "Clear Sky" {
		t.Errorf("FormatDescription(clear sky, nil) = %q, want %q", got, "Clear Sky")
	}
}

func TestFormatWindDir(t *testing.T) {
	tests := []struct {
		deg      int
		expected string
	}{
		{0, ""},
		{360, "↑ N"},
		{1, "↑ N"},
		{45, "↗ NE"},
		{90, "→ E"},
		{135, "↘ SE"},
		{180, "↓ S"},
		{202, "↙ SSW"},
		{225, "↙ SW"},
		{270, "← W"},
		{315, "↖ NW"},
	}

	for _, tc := range tests {
		got := FormatWindDir(tc.deg)
		if got != tc.expected {
			t.Errorf("FormatWindDir(%d) = %q, want %q", tc.deg, got, tc.expected)
		}
	}
}

func TestFormatWindGustAndDewPoint_Localization(t *testing.T) {
	lm, err := i18n.NewLocaleManager(i18n.LocaleFS)
	if err != nil {
		t.Fatalf("NewLocaleManager error = %v", err)
	}

	// Nil locale manager fallback
	if got := FormatWindGust(10.5, config.WindSpeedUnitKmh, nil); got != "💨 Gust 10.5 km/h" {
		t.Errorf("FormatWindGust(10.5, config.WindSpeedUnitKmh, nil) = %q, want %q", got, "💨 Gust 10.5 km/h")
	}
	if got := FormatWindGust(10.0, config.WindSpeedUnitMph, nil); got != "💨 Gust 6.2 mph" {
		t.Errorf("FormatWindGust(10.0, config.WindSpeedUnitMph, nil) = %q, want %q", got, "💨 Gust 6.2 mph")
	}
	if got := FormatWindGust(10.0, config.WindSpeedUnitKnots, nil); got != "💨 Gust 5.4 knots" {
		t.Errorf("FormatWindGust(10.0, config.WindSpeedUnitKnots, nil) = %q, want %q", got, "💨 Gust 5.4 knots")
	}
	if got := FormatDewPoint(15.9, nil); got != "💧 Dew 15.9°C" {
		t.Errorf("FormatDewPoint(15.9, nil) = %q, want %q", got, "💧 Dew 15.9°C")
	}

	// Zero value fallback
	if got := FormatWindGust(0, config.WindSpeedUnitKmh, lm); got != "💨 Gust 0.0 km/h" {
		t.Errorf("FormatWindGust(0, config.WindSpeedUnitKmh, lm) = %q, want %q", got, "💨 Gust 0.0 km/h")
	}
	if got := FormatWindGust(0, config.WindSpeedUnitMph, lm); got != "💨 Gust 0.0 mph" {
		t.Errorf("FormatWindGust(0, config.WindSpeedUnitMph, lm) = %q, want %q", got, "💨 Gust 0.0 mph")
	}
	if got := FormatDewPoint(0, lm); got != "" {
		t.Errorf("FormatDewPoint(0, lm) = %q, want %q", got, "")
	}

	// Portuguese (pt-BR)
	_ = lm.SetLocale("pt-BR")
	if got := FormatWindGust(8.9, config.WindSpeedUnitKmh, lm); got != "💨 Rajada 8.9 km/h" {
		t.Errorf("FormatWindGust(pt-BR) = %q, want %q", got, "💨 Rajada 8.9 km/h")
	}
	if got := FormatDewPoint(15.9, lm); got != "💧 Orvalho 15.9°C" {
		t.Errorf("FormatDewPoint(pt-BR) = %q, want %q", got, "💧 Orvalho 15.9°C")
	}

	// Polish (pl-PL)
	_ = lm.SetLocale("pl-PL")
	if got := FormatWindGust(7.4, config.WindSpeedUnitKmh, lm); got != "💨 Poryw 7.4 km/h" {
		t.Errorf("FormatWindGust(pl-PL) = %q, want %q", got, "💨 Poryw 7.4 km/h")
	}
	if got := FormatDewPoint(11.0, lm); got != "💧 Rosa 11.0°C" {
		t.Errorf("FormatDewPoint(pl-PL) = %q, want %q", got, "💧 Rosa 11.0°C")
	}
}

func TestFormatHumidityWind(t *testing.T) {
	tests := []struct {
		humidity  int
		windSpeed float64
		unit      config.WindSpeedUnit
		expected  string
	}{
		{57, 2.6, config.WindSpeedUnitKmh, "💧 57%   💨 2.6 km/h"},
		{57, 10.0, config.WindSpeedUnitMph, "💧 57%   💨 6.2 mph"},
		{57, 10.0, config.WindSpeedUnitKnots, "💧 57%   💨 5.4 knots"},
	}

	for _, tc := range tests {
		got := FormatHumidityWind(tc.humidity, tc.windSpeed, tc.unit)
		if got != tc.expected {
			t.Errorf("FormatHumidityWind(%d, %f, %q) = %q, want %q", tc.humidity, tc.windSpeed, tc.unit, got, tc.expected)
		}
	}
}

func TestFormatTime_EuropeAmsterdam_CETAndCEST(t *testing.T) {
	t.Setenv("GOROOT", "/nonexistent-goroot")
	t.Setenv("ZONEINFO", "")

	// Winter (CET, UTC+1)
	winterUTC := time.Date(2026, 11, 26, 9, 41, 8, 0, time.UTC)
	if got := FormatTime(winterUTC, "Europe/Amsterdam", nil); got != "10:41:08" {
		t.Errorf("FormatTime(winterUTC, Europe/Amsterdam) = %q, want %q", got, "10:41:08")
	}

	// Summer (CEST, UTC+2)
	summerUTC := time.Date(2026, 7, 15, 9, 41, 8, 0, time.UTC)
	if got := FormatTime(summerUTC, "Europe/Amsterdam", nil); got != "11:41:08" {
		t.Errorf("FormatTime(summerUTC, Europe/Amsterdam) = %q, want %q", got, "11:41:08")
	}
}

func TestWindowsMainImportsTZData(t *testing.T) {
	mainPath := filepath.Join("..", "..", "cmd", "weatherwidget", "main.go")
	f, err := parser.ParseFile(token.NewFileSet(), mainPath, nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("failed to parse %s: %v", mainPath, err)
	}

	found := false
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if path == "time/tzdata" {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("%s must import \"time/tzdata\" so Windows builds include embedded IANA timezone data", mainPath)
	}
}

func TestFormatTimeWithFormat(t *testing.T) {
	ts := time.Date(2026, 12, 31, 14, 5, 9, 0, time.UTC)

	if got := FormatTimeWithFormat(ts, "UTC", nil, config.TimeFormat24h); got != "14:05:09" {
		t.Errorf("24h = %q, want %q", got, "14:05:09")
	}
	if got := FormatTimeWithFormat(ts, "UTC", nil, config.TimeFormat12h); got != "2:05:09 PM" {
		t.Errorf("12h = %q, want %q", got, "2:05:09 PM")
	}
	if got := FormatShortTimeWithFormat(ts, "UTC", config.TimeFormat24h); got != "14:05" {
		t.Errorf("short 24h = %q, want %q", got, "14:05")
	}
	if got := FormatShortTimeWithFormat(ts, "UTC", config.TimeFormat12h); got != "2:05 PM" {
		t.Errorf("short 12h = %q, want %q", got, "2:05 PM")
	}
}

func TestFormatDateWithFormat(t *testing.T) {
	ts := time.Date(2026, 12, 31, 14, 5, 9, 0, time.UTC)

	cases := []struct {
		df   config.DateFormat
		want string
	}{
		{config.DateFormatLocale, "31/12/2026"},
		{config.DateFormatDMY, "31/12/2026"},
		{config.DateFormatMDY, "12/31/2026"},
		{config.DateFormatYMD, "2026/12/31"},
		{config.DateFormatYMDHyphen, "2026-12-31"},
		{config.DateFormatDMYDot, "31.12.2026"},
	}
	for _, tc := range cases {
		if got := FormatDateWithFormat(ts, "UTC", nil, tc.df); got != tc.want {
			t.Errorf("FormatDateWithFormat(%q) = %q, want %q", tc.df, got, tc.want)
		}
	}
}

func TestSunriseSunsetDisplayWithFormat(t *testing.T) {
	sunrise := time.Date(2026, 12, 31, 6, 45, 0, 0, time.UTC).Unix()
	sunset := time.Date(2026, 12, 31, 17, 15, 0, 0, time.UTC).Unix()

	if got := SunriseDisplayWithFormat(sunrise, "UTC", nil, config.TimeFormat12h).Value; got != "6:45 AM" {
		t.Errorf("Sunrise 12h = %q, want %q", got, "6:45 AM")
	}
	if got := SunsetDisplayWithFormat(sunset, "UTC", nil, config.TimeFormat12h).Value; got != "5:15 PM" {
		t.Errorf("Sunset 12h = %q, want %q", got, "5:15 PM")
	}
}
