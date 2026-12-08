package httpserver

import (
	"testing"
	"time"
)

func TestTelemetryChartWindowUsesBelemLocalTime(t *testing.T) {
	now := time.Date(2026, 12, 8, 19, 44, 18, 0, time.UTC)
	start, end := telemetryChartWindow(now)
	if start != "2026-12-08 04:44:18.000000" {
		t.Fatalf("start = %q, want Java-compatible Belém wall time", start)
	}
	if end != "2026-12-09 04:44:18.000000" {
		t.Fatalf("end = %q, want Java-compatible Belém wall time", end)
	}
}

func TestFormatLocalDateTimeOmitsZoneLikeJavaLocalDateTime(t *testing.T) {
	value := time.Date(2026, 12, 8, 15, 15, 0, 0, time.UTC)
	if got := formatLocalDateTime(value); got != "2026-12-08T15:15:00" {
		t.Fatalf("formatted local date-time = %q", got)
	}
}
