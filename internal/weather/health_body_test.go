package weather

import (
	"testing"

	"weatherwidget/internal/config"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func TestPlanHealthBody_MapsPollutantsToBodyZones(t *testing.T) {
	pf := config.DefaultPollutionFields()
	pf.ShowPM25 = true
	pf.ShowNO2 = true
	pf.ShowCO = true
	pf.ProfileEveryday = true
	pf.ProfileSensitive = true
	pf.TickerProfile = "custom"

	w := &WeatherData{
		CityName: "London",
		UVIndex:  6.5,
		AQI:      intPtr(4),
		PM25:     floatPtr(62.0),  // level 4 (Poor) -> Lungs, Heart, Brain (>=3)
		NO2:      floatPtr(250.0), // level 3 (Moderate) -> UpperAirways, Lungs
		CO:       floatPtr(500.0), // level 1 (Good) -> Heart, Brain
	}

	plan := PlanHealthBody(pf, w)
	if !plan.HasData {
		t.Fatal("expected HasData=true")
	}
	if plan.OverallLevel != 4 {
		t.Errorf("OverallLevel = %d, want 4", plan.OverallLevel)
	}
	if plan.DominantSymbol != "PM2.5" {
		t.Errorf("DominantSymbol = %q, want PM2.5", plan.DominantSymbol)
	}
	if plan.UVLevel != 3 || plan.UVLabel != "High" {
		t.Errorf("UV = (%d, %q), want (3, High)", plan.UVLevel, plan.UVLabel)
	}
	if len(plan.Zones) != 4 {
		t.Fatalf("len(Zones) = %d, want 4", len(plan.Zones))
	}

	zones := map[BodyZoneID]BodyZoneImpact{}
	for _, z := range plan.Zones {
		zones[z.ID] = z
	}
	if zones[ZoneLungs].Level != 4 {
		t.Errorf("Lungs level = %d, want 4", zones[ZoneLungs].Level)
	}
	if zones[ZoneHeart].Level != 4 {
		t.Errorf("Heart level = %d, want 4", zones[ZoneHeart].Level)
	}
	if zones[ZoneUpperAirways].Level != 3 {
		t.Errorf("UpperAirways level = %d, want 3", zones[ZoneUpperAirways].Level)
	}
	if zones[ZoneBrain].Level != 4 {
		t.Errorf("Brain level = %d, want 4 (from high PM2.5)", zones[ZoneBrain].Level)
	}

	if len(plan.Profiles) != 2 {
		t.Fatalf("len(Profiles) = %d, want 2", len(plan.Profiles))
	}
	for _, p := range plan.Profiles {
		if !p.IsAlert {
			t.Errorf("expected profile %s to be in alert at level 4", p.ID)
		}
	}
}

func TestPlanHealthBody_FallsBackToPresentPollutantsWhenNoneSelected(t *testing.T) {
	pf := config.DefaultPollutionFields() // all Show* and Ticker* false
	w := &WeatherData{
		CityName: "Amsterdam",
		AQI:      intPtr(1),
		O3:       floatPtr(25.0), // level 1
		PM10:     floatPtr(12.0), // level 1
	}

	plan := PlanHealthBody(pf, w)
	if !plan.HasData {
		t.Fatal("expected HasData=true via present fallback")
	}
	if len(plan.Pollutants) != 2 {
		t.Errorf("len(Pollutants) = %d, want 2 (O3 and PM10)", len(plan.Pollutants))
	}
	if plan.OverallLevel != 1 {
		t.Errorf("OverallLevel = %d, want 1", plan.OverallLevel)
	}
}
