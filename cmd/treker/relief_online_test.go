package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOnlineBatchSendsLatitudeFirst(t *testing.T) {
	var seen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.URL.Query().Get("locations")
		if !strings.Contains(r.URL.Path, "/srtm30m") {
			t.Errorf("path %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"elevation":100},{"elevation":110}]}`))
	}))
	defer server.Close()

	prevClient := reliefClient
	reliefClient = server.Client()
	defer func() { reliefClient = prevClient }()

	prevURL := onlineReliefURL
	onlineReliefURL = server.URL
	defer func() { onlineReliefURL = prevURL }()

	got, ok := sampleOnlineBatch("opentopo", []float64{55.1, 55.2}, []float64{37.1, 37.2})
	if !ok[0] || !ok[1] || got[0] != 100 || got[1] != 110 {
		t.Fatalf("batch %+v %+v", got, ok)
	}
	if seen != "55.100000,37.100000|55.200000,37.200000" {
		t.Fatalf("locations %q", seen)
	}
}

func TestSampleOnlineStopsAfterDeadline(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = w.Write([]byte(`{"results":[{"elevation":1}]}`))
	}))
	defer server.Close()

	prevClient := reliefClient
	reliefClient = server.Client()
	defer func() { reliefClient = prevClient }()
	prevURL := onlineReliefURL
	onlineReliefURL = server.URL
	defer func() { onlineReliefURL = prevURL }()

	lats := make([]float64, 120)
	lons := make([]float64, 120)
	sampleOnline("opentopo", lats, lons, time.Now().Add(-time.Second))
	if calls != 0 {
		t.Fatalf("requests after the deadline: %d", calls)
	}
}

func TestSampleOnlineGivesUpWhenServiceFails(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	prevClient := reliefClient
	reliefClient = server.Client()
	defer func() { reliefClient = prevClient }()
	prevURL := onlineReliefURL
	onlineReliefURL = server.URL
	defer func() { onlineReliefURL = prevURL }()

	lats := make([]float64, 120)
	lons := make([]float64, 120)
	sampleOnline("opentopo", lats, lons, time.Now().Add(time.Minute))
	if calls != 1 {
		t.Fatalf("kept requesting after a failure: %d", calls)
	}
}
