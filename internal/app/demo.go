package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/adapters"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// Seeded son las 4 funciones que fugan en el workload real.
var Seeded = []string{"leakyReceive", "leakySend", "leakySelect", "leakyLock"}

// RealResult es la parte de la demo con el runtime real.
type RealResult struct {
	Snapshots   int
	Signatures  int
	Detected    []string // funciones sembradas detectadas
	FalseAlerts []string // firmas marcadas que no son fugas sembradas
	NaiveFalse  int      // falsas alertas del detector ingenuo
	Leaks       []domain.Finding
}

// OK dice si se cumple A1.
func (r RealResult) OK() bool { return len(r.Detected) == len(Seeded) && len(r.FalseAlerts) == 0 }

type tickingSource struct {
	w *Workload
	i int
}

func (s *tickingSource) Next(ctx context.Context) ([]domain.Record, error) {
	s.w.Tick(s.i)
	s.i++
	// Deja que las goroutines nuevas lleguen a bloquearse antes de mirar.
	if err := Sleep(ctx, 20*time.Millisecond); err != nil {
		return nil, err
	}
	return adapters.InProcessSource{}.Next(ctx)
}

func classify(findings []domain.Finding) (detected, falseAlerts []string) {
	detected, falseAlerts = []string{}, []string{}
	seen := map[string]bool{}
	for _, f := range findings {
		if !f.Leak {
			continue
		}
		hit := ""
		for _, s := range Seeded {
			if strings.Contains(f.Signature, "(*Workload)."+s+" ") {
				hit = s
			}
		}
		if hit == "" {
			falseAlerts = append(falseAlerts, f.Signature)
		} else if !seen[hit] {
			seen[hit] = true
			detected = append(detected, hit)
		}
	}
	sort.Strings(detected)
	return detected, falseAlerts
}

// RunReal corre el workload real con `ticks` snapshots del propio proceso.
func RunReal(ctx context.Context, seed uint64, ticks int) (RealResult, error) {
	w := NewWorkload(seed, ticks)
	defer w.Close()
	norm := adapters.StackNormalizer{TopK: 6}
	snaps, err := Collect(ctx, &tickingSource{w: w}, norm, ticks, 0, Sleep)
	if err != nil {
		return RealResult{}, err
	}
	trend, err := Analyze(snaps, adapters.TrendDetector{Params: domain.DefaultParams()})
	if err != nil {
		return RealResult{}, err
	}
	naive, err := Analyze(snaps, adapters.NaiveDetector{Factor: 1.5, MinIncrease: 5})
	if err != nil {
		return RealResult{}, err
	}
	r := RealResult{Snapshots: len(snaps), Signatures: len(trend)}
	r.Detected, r.FalseAlerts = classify(trend)
	_, nf := classify(naive)
	r.NaiveFalse = len(nf)
	for _, f := range trend {
		if f.Leak {
			r.Leaks = append(r.Leaks, f)
		}
	}
	return r, nil
}

// SimScore es el puntaje de un detector sobre los escenarios simulados.
type SimScore struct {
	Detected    int
	FalseAlerts int
	FalseByKind map[adapters.SimKind]int
}

// SimResult es la parte simulada de la demo.
type SimResult struct {
	Scenarios int
	Leaks     int
	NonLeaks  int
	Trend     SimScore
	Naive     SimScore
}

// RunSim evalúa los dos detectores sobre `scenarios` escenarios de `samples`
// snapshots, con semillas seed, seed+1, …
func RunSim(ctx context.Context, seed uint64, scenarios, samples int) (SimResult, error) {
	norm := adapters.StackNormalizer{TopK: 6}
	res := SimResult{Scenarios: scenarios,
		Trend: SimScore{FalseByKind: map[adapters.SimKind]int{}},
		Naive: SimScore{FalseByKind: map[adapters.SimKind]int{}}}
	for s := 0; s < scenarios; s++ {
		src := adapters.NewSimSource(seed+uint64(s), samples)
		truth := src.Truth(norm)
		snaps, err := Collect(ctx, src, norm, 0, 0, Sleep)
		if err != nil {
			return res, err
		}
		for _, k := range truth {
			if k == adapters.SimLeak {
				res.Leaks++
			} else {
				res.NonLeaks++
			}
		}
		for _, d := range []struct {
			det interface {
				Detect([]domain.Series) ([]domain.Finding, error)
			}
			score *SimScore
		}{
			{adapters.TrendDetector{Params: domain.DefaultParams()}, &res.Trend},
			{adapters.NaiveDetector{Factor: 1.5, MinIncrease: 5}, &res.Naive},
		} {
			fs, err := d.det.Detect(domain.BuildSeries(snaps))
			if err != nil {
				return res, err
			}
			for _, f := range fs {
				switch {
				case f.Leak && truth[f.Signature] == adapters.SimLeak:
					d.score.Detected++
				case f.Leak:
					d.score.FalseAlerts++
					d.score.FalseByKind[truth[f.Signature]]++
				}
			}
		}
	}
	return res, nil
}

// HumanDemo es el texto de la demo.
func HumanDemo(seed uint64, realRes RealResult, sim SimResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "runtime real (semilla %d): %d snapshots, %d firmas\n", seed, realRes.Snapshots, realRes.Signatures)
	fmt.Fprintf(&b, "  fugas sembradas detectadas: %d de %d %v\n", len(realRes.Detected), len(Seeded), realRes.Detected)
	fmt.Fprintf(&b, "  alertas falsas: %d (detector ingenuo: %d)\n", len(realRes.FalseAlerts), realRes.NaiveFalse)
	for _, f := range realRes.FalseAlerts {
		fmt.Fprintf(&b, "    falsa: %s\n", f)
	}
	fmt.Fprintf(&b, "simulación (semilla %d): %d escenarios, %d fugas, %d series que no son fuga\n",
		seed, sim.Scenarios, sim.Leaks, sim.NonLeaks)
	for _, x := range []struct {
		name string
		s    SimScore
	}{{"tendencia", sim.Trend}, {"ingenuo", sim.Naive}} {
		fmt.Fprintf(&b, "  %-9s detectadas %d/%d (%.1f %%), falsas alertas %d/%d (%.2f %%) %s\n", x.name,
			x.s.Detected, sim.Leaks, pct(x.s.Detected, sim.Leaks), x.s.FalseAlerts, sim.NonLeaks,
			pct(x.s.FalseAlerts, sim.NonLeaks), byKind(x.s.FalseByKind))
	}
	verdict := "FALLA"
	if realRes.OK() {
		verdict = "OK"
	}
	fmt.Fprintf(&b, "aceptación (4 de 4 fugas reales y 0 alertas falsas): %s\n", verdict)
	return b.String()
}

func pct(a, b int) float64 {
	if b == 0 {
		return 0
	}
	return 100 * float64(a) / float64(b)
}

func byKind(m map[adapters.SimKind]int) string {
	if len(m) == 0 {
		return ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s: %d", k, m[adapters.SimKind(k)]))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// DemoJSON es la demo en JSON.
func DemoJSON(seed uint64, realRes RealResult, sim SimResult) string {
	score := func(s SimScore) map[string]any {
		kinds := map[string]int{}
		for k, v := range s.FalseByKind {
			kinds[string(k)] = v
		}
		return map[string]any{"detected": s.Detected, "false_alerts": s.FalseAlerts, "false_by_kind": kinds}
	}
	v := map[string]any{
		"seed": seed,
		"real": map[string]any{
			"snapshots": realRes.Snapshots, "signatures": realRes.Signatures, "seeded": len(Seeded),
			"detected": realRes.Detected, "false_alerts": realRes.FalseAlerts, "naive_false_alerts": realRes.NaiveFalse,
		},
		"sim": map[string]any{
			"scenarios": sim.Scenarios, "leaks": sim.Leaks, "non_leaks": sim.NonLeaks,
			"trend": score(sim.Trend), "naive": score(sim.Naive),
		},
		"ok": realRes.OK(),
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b) + "\n"
}
