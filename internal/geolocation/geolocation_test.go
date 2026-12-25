package geolocation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocateUsesSystemCoordinates(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse" || r.URL.Query().Get("latitude") != "51.5074" || r.URL.Query().Get("longitude") != "-0.1278" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		fmt.Fprint(w, `{"city":"London","countryCode":"GB","principalSubdivision":"England"}`)
	}))
	defer server.Close()
	l := locator{client: server.Client(), reverseURL: server.URL + "/reverse", ipURL: server.URL + "/ip",
		system: func(context.Context) (coordinates, error) { return coordinates{51.5074, -0.1278}, nil }}
	result, err := l.locate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.IP || result.City.Name != "London" || result.City.Region != "England, GB" ||
		result.City.Latitude != 51.5074 || result.City.Longitude != -0.1278 || result.City.Timezone != "Europe/London" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestLocateFallsBackToIPWhenSystemUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ip" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		fmt.Fprint(w, `{"success":true,"city":"London","region":"England","country_code":"GB","latitude":51.5074,"longitude":-0.1278}`)
	}))
	defer server.Close()
	l := locator{client: server.Client(), reverseURL: server.URL + "/reverse", ipURL: server.URL + "/ip",
		system: func(context.Context) (coordinates, error) { return coordinates{}, errors.New("unavailable") }}
	result, err := l.locate(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.IP || result.City.Name != "London" || result.City.Timezone != "Europe/London" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

func TestLocateDoesNotHideReverseGeocodingFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/reverse" {
			t.Errorf("unexpected IP fallback: %s", r.URL)
		}
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	l := locator{client: server.Client(), reverseURL: server.URL + "/reverse", ipURL: server.URL + "/ip",
		system: func(context.Context) (coordinates, error) { return coordinates{51.5074, -0.1278}, nil }}
	_, err := l.locate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("expected reverse lookup error, got %v", err)
	}
}

func TestLocateRejectsIncompleteIPResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"city":"London","country_code":"GB"}`)
	}))
	defer server.Close()
	l := locator{client: server.Client(), ipURL: server.URL,
		system: func(context.Context) (coordinates, error) { return coordinates{}, errors.New("unavailable") }}
	if _, err := l.locate(context.Background()); err == nil {
		t.Fatal("expected an error for missing coordinates")
	}
}

func TestLocateCancellationDoesNotFallBack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	l := locator{system: func(context.Context) (coordinates, error) { return coordinates{}, context.Canceled }}
	if _, err := l.locate(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestResultIncludesZeroCoordinates(t *testing.T) {
	data, err := json.Marshal(Result{City: City{Latitude: 0, Longitude: 0}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"latitude":0`) || !strings.Contains(string(data), `"longitude":0`) {
		t.Fatalf("zero coordinates omitted: %s", data)
	}
}
