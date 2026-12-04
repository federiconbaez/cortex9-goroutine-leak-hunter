package domain

import (
	"fmt"
	"math"
)

// Params configura la prueba de crecimiento.
type Params struct {
	Alpha      float64 // nivel global, antes de Bonferroni
	MinSlope   float64 // goroutines por snapshot
	MinSamples int
}

// DefaultParams son los valores por defecto del CONTRACT.
func DefaultParams() Params {
	return Params{Alpha: 0.01, MinSlope: 0.1, MinSamples: 8}
}

// Validate revisa los rangos.
func (p Params) Validate() error {
	if !(p.Alpha > 0 && p.Alpha < 1) || p.MinSlope < 0 || math.IsNaN(p.MinSlope) || p.MinSamples < 4 {
		return fmt.Errorf("%w: alpha en (0,1), min-slope >= 0 y min-samples >= 4", ErrBadParams)
	}
	return nil
}

func floats(c []int) []float64 {
	out := make([]float64, len(c))
	for i, v := range c {
		out[i] = float64(v)
	}
	return out
}

func minMax(c []int) (lo, hi int) {
	lo, hi = c[0], c[0]
	for _, v := range c[1:] {
		lo = min(lo, v)
		hi = max(hi, v)
	}
	return lo, hi
}

// Detect aplica la prueba de crecimiento a cada serie. Todas las series tienen
// que tener el mismo largo.
func Detect(series []Series, p Params) ([]Finding, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	if len(series) == 0 {
		return nil, nil
	}
	n := len(series[0].Counts)
	for _, s := range series {
		if len(s.Counts) != n {
			return nil, fmt.Errorf("%w: series de distinto largo", ErrBadParams)
		}
	}
	if n < p.MinSamples {
		return nil, fmt.Errorf("%w: %d snapshots, hacen falta %d", ErrTooFewSamples, n, p.MinSamples)
	}
	alpha := p.Alpha / float64(len(series))
	q := max(n/4, 1)
	out := make([]Finding, 0, len(series))
	for _, s := range series {
		xs := floats(s.Counts)
		_, _, pv := MannKendall(xs)
		slope := TheilSen(xs)
		tail := TheilSen(xs[n/2:])
		_, firstMax := minMax(s.Counts[:q])
		lastMin, _ := minMax(s.Counts[n-q:])
		_, hi := minMax(s.Counts)
		f := Finding{
			Signature: s.Signature, First: s.Counts[0], Last: s.Counts[n-1], Max: hi,
			Slope: slope, TailSlope: tail, P: pv, Alpha: alpha,
		}
		switch {
		case pv >= alpha:
			f.Reason = "sin tendencia significativa"
		case slope < p.MinSlope:
			f.Reason = "pendiente menor que el mínimo"
		case tail <= 0:
			f.Reason = "dejó de crecer en la segunda mitad"
		case lastMin <= firstMax:
			f.Reason = "el piso no subió"
		default:
			f.Leak = true
			f.Reason = "crece de forma sostenida"
		}
		out = append(out, f)
	}
	return out, nil
}
