package adapters

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// Result es lo que muestran los reportes.
type Result struct {
	Detector  string
	Snapshots int
	Interval  time.Duration
	Findings  []domain.Finding
}

// Leaks devuelve solo las fugas.
func (r Result) Leaks() []domain.Finding {
	var out []domain.Finding
	for _, f := range r.Findings {
		if f.Leak {
			out = append(out, f)
		}
	}
	return out
}

func (r Result) perMinute(slope float64) float64 {
	if r.Interval <= 0 {
		return 0
	}
	return slope * float64(time.Minute) / float64(r.Interval)
}

// Human es el reporte para personas.
func Human(r Result) string {
	var b strings.Builder
	leaks := r.Leaks()
	fmt.Fprintf(&b, "%d snapshots", r.Snapshots)
	if r.Interval > 0 {
		fmt.Fprintf(&b, " cada %s", r.Interval)
	}
	fmt.Fprintf(&b, ", %d firmas, %d fugas (detector %s)\n", len(r.Findings), len(leaks), r.Detector)
	for _, f := range leaks {
		fmt.Fprintf(&b, "\n[FUGA] %s\n", f.Signature)
		fmt.Fprintf(&b, "       %d -> %d goroutines (máx %d)", f.First, f.Last, f.Max)
		if r.Detector == "naive" {
			// El detector ingenuo no estima pendiente ni p-valor.
			fmt.Fprintf(&b, ", %s\n", f.Reason)
			continue
		}
		fmt.Fprintf(&b, ", +%.2f por snapshot", f.Slope)
		if r.Interval > 0 {
			fmt.Fprintf(&b, " (+%.1f/min)", r.perMinute(f.Slope))
		}
		fmt.Fprintf(&b, ", p=%.2g\n", f.P)
	}
	return b.String()
}

type jsonFinding struct {
	Signature string  `json:"signature"`
	Leak      bool    `json:"leak"`
	Reason    string  `json:"reason"`
	First     int     `json:"first"`
	Last      int     `json:"last"`
	Max       int     `json:"max"`
	Slope     float64 `json:"slope_per_snapshot"`
	PerMinute float64 `json:"slope_per_minute"`
	TailSlope float64 `json:"tail_slope"`
	P         float64 `json:"p_value"`
	Alpha     float64 `json:"alpha"`
}

// JSON es el reporte para máquinas (todas las firmas, ordenadas por firma).
func JSON(r Result) string {
	fs := make([]jsonFinding, 0, len(r.Findings))
	for _, f := range r.Findings {
		fs = append(fs, jsonFinding{f.Signature, f.Leak, f.Reason, f.First, f.Last, f.Max, f.Slope,
			r.perMinute(f.Slope), f.TailSlope, f.P, f.Alpha})
	}
	v := map[string]any{
		"detector":         r.Detector,
		"snapshots":        r.Snapshots,
		"interval_seconds": r.Interval.Seconds(),
		"leaks":            len(r.Leaks()),
		"findings":         fs,
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b) + "\n"
}
