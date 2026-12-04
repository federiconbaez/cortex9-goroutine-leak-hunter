package adapters

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

func result(interval time.Duration) Result {
	return Result{Detector: "trend", Snapshots: 30, Interval: interval, Findings: []domain.Finding{
		{Signature: "chan receive | main.f", First: 2, Last: 40, Max: 40, Slope: 1.25, TailSlope: 1, P: 0.0001, Alpha: 0.005, Leak: true, Reason: "crece de forma sostenida"},
		{Signature: "select | main.g", First: 3, Last: 3, Max: 9, P: 0.5, Alpha: 0.005, Reason: "sin tendencia significativa"},
	}}
}

func TestHuman(t *testing.T) {
	got := Human(result(10 * time.Second))
	want := "30 snapshots cada 10s, 2 firmas, 1 fugas (detector trend)\n\n[FUGA] chan receive | main.f\n       2 -> 40 goroutines (máx 40), +1.25 por snapshot (+7.5/min), p=0.0001\n"
	if got != want {
		t.Fatalf("\n%q\n%q", got, want)
	}
	if got := Human(result(0)); !strings.HasPrefix(got, "30 snapshots, 2 firmas") || strings.Contains(got, "/min") {
		t.Fatal(got)
	}
	naive := result(time.Second)
	naive.Detector = "naive"
	naive.Findings[0].Reason = "último vs primero"
	if got := Human(naive); !strings.HasSuffix(got, "2 -> 40 goroutines (máx 40), último vs primero\n") {
		t.Fatalf("%q", got)
	}
}

func TestJSON(t *testing.T) {
	var v struct {
		Detector string  `json:"detector"`
		Leaks    int     `json:"leaks"`
		Interval float64 `json:"interval_seconds"`
		Findings []struct {
			Signature string  `json:"signature"`
			Leak      bool    `json:"leak"`
			PerMinute float64 `json:"slope_per_minute"`
			Reason    string  `json:"reason"`
		} `json:"findings"`
	}
	if err := json.Unmarshal([]byte(JSON(result(30*time.Second))), &v); err != nil {
		t.Fatal(err)
	}
	if v.Detector != "trend" || v.Leaks != 1 || v.Interval != 30 || len(v.Findings) != 2 {
		t.Fatalf("%+v", v)
	}
	if !v.Findings[0].Leak || v.Findings[0].PerMinute != 2.5 || v.Findings[1].Reason != "sin tendencia significativa" {
		t.Fatalf("%+v", v.Findings)
	}
	if JSON(result(0)) == "" || !strings.HasSuffix(JSON(result(0)), "}\n") {
		t.Fatal("formato")
	}
}
