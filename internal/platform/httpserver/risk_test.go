package httpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchGFSFeaturesUsesCurrentUTCWindowAndModelSchema(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("models"); got != "gfs_global" {
			t.Errorf("models = %q, want gfs_global", got)
		}
		if got := r.URL.Query().Get("timezone"); got != "UTC" {
			t.Errorf("timezone = %q, want UTC", got)
		}
		_, _ = fmt.Fprint(w, `{"hourly":{"time":["2026-12-08T17:00","2026-12-08T18:00"],"temperature_2m":[25,27],"relative_humidity_2m":[80,85]}}`)
	}))
	defer server.Close()

	now := time.Date(2026, 12, 8, 18, 22, 0, 0, time.UTC)
	request, err := fetchGFSFeatures(context.Background(), server.URL, -1.45, -48.50, now)
	if err != nil {
		t.Fatal(err)
	}
	if request.SchemaVersion != "rain-hourly-v1" || request.HorizonHours != 1 {
		t.Fatalf("schema/horizon = %s/%d", request.SchemaVersion, request.HorizonHours)
	}
	if request.FeatureTime != "2026-12-08T18:00:00Z" {
		t.Fatalf("feature_time = %q", request.FeatureTime)
	}
	if request.Features["temperature_2m"] != 27 || request.Features["relative_humidity_2m"] != 85 {
		t.Fatalf("features did not use the current UTC hour: %#v", request.Features)
	}
	if len(request.Features) != 20 || len(request.Units) != 20 {
		t.Fatalf("features/units lengths = %d/%d, want 20/20", len(request.Features), len(request.Units))
	}
	if request.Units["wind_speed_10m"] != "km/h" {
		t.Fatalf("wind_speed_10m unit = %q", request.Units["wind_speed_10m"])
	}
}

func TestCallRainModelSendsAPIKeyAndDecodesPrediction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "test-secret" {
			t.Errorf("X-API-Key = %q", r.Header.Get("X-API-Key"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type = %q", r.Header.Get("Content-Type"))
		}
		var payload rainPredictionRequest
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode model request: %v", err)
		}
		if payload.SchemaVersion != "rain-hourly-v1" || payload.Features["temperature_2m"] != 27 {
			t.Errorf("unexpected model request: %#v", payload)
		}
		_, _ = fmt.Fprint(w, `{"model_version":"test-model","issued_at":"2026-12-08T18:00:00Z","window_end":"2026-12-08T19:00:00Z","horizon_hours":1,"rain_probability":0.25,"rain_expected":false}`)
	}))
	defer server.Close()

	body, err := json.Marshal(rainPredictionRequest{
		SchemaVersion: "rain-hourly-v1",
		FeatureTime:   "2026-12-08T18:00:00Z",
		HorizonHours:  1,
		Features:      map[string]float64{"temperature_2m": 27},
	})
	if err != nil {
		t.Fatal(err)
	}
	prediction, err := callRainModel(context.Background(), server.Client(), server.URL, "test-secret", body)
	if err != nil {
		t.Fatal(err)
	}
	if prediction.ModelVersion != "test-model" || prediction.RainProbability != .25 {
		t.Fatalf("prediction = %#v", prediction)
	}
	if !prediction.TargetTime.Equal(time.Date(2026, 12, 8, 19, 0, 0, 0, time.UTC)) {
		t.Fatalf("target time = %s", prediction.TargetTime)
	}
}

func TestRainFallbackAndJavaCalibration(t *testing.T) {
	tests := []struct {
		rain float64
		want float64
	}{
		{rain: 0, want: .15},
		{rain: 2, want: .50},
		{rain: 20, want: .85},
	}
	for _, test := range tests {
		if got := fallbackRainPrediction(test.rain).RainProbability; got != test.want {
			t.Errorf("fallbackRainPrediction(%v) = %v, want %v", test.rain, got, test.want)
		}
	}

	ensemble := .25
	if got := calibrateRainProbability(.25, &ensemble); got != .25 {
		t.Fatalf("calibrated probability = %v, want .25", got)
	}
	if got := calibrateRainProbability(.40, nil); got != .40 {
		t.Fatalf("uncalibrated probability = %v, want .40", got)
	}
}

func TestCallRainModelRejectsFailureAndInvalidProbability(t *testing.T) {
	for _, response := range []struct {
		status int
		body   string
	}{
		{status: http.StatusUnauthorized, body: `{"detail":"unauthorized"}`},
		{status: http.StatusOK, body: `{"rain_probability":1.1}`},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(response.status)
			_, _ = strings.NewReader(response.body).WriteTo(w)
		}))
		_, err := callRainModel(context.Background(), server.Client(), server.URL, "", []byte(`{}`))
		server.Close()
		if err == nil {
			t.Fatalf("expected error for response status %d body %s", response.status, response.body)
		}
	}
}
