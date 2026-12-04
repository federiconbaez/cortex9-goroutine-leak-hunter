package adapters

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// series devuelve las cuentas de cada sitio tal como salen de Next (0 si la
// firma no aparece en el snapshot), con su forma.
func simSeries(t *testing.T, seed uint64, n int) (map[string][]int, map[string]SimKind) {
	t.Helper()
	norm := StackNormalizer{TopK: 6}
	src := NewSimSource(seed, n)
	truth := src.Truth(norm)
	out := map[string][]int{}
	for sig := range truth {
		out[sig] = make([]int, n)
	}
	for i := 0; ; i++ {
		rs, err := src.Next(context.Background())
		if errors.Is(err, ErrExhausted) {
			break
		}
		for _, r := range rs {
			if r.Count < 1 {
				t.Fatalf("registro con cuenta %d", r.Count)
			}
			out[norm.Signature(r)][i] += r.Count
		}
	}
	return out, truth
}

func minMax(xs []int) (lo, hi int) {
	lo, hi = xs[0], xs[0]
	for _, x := range xs {
		lo, hi = min(lo, x), max(hi, x)
	}
	return lo, hi
}

// Propiedades de las formas y cantidad de sitios por escenario.
func TestSimShapes(t *testing.T) {
	const n = 40
	perKind := map[SimKind][2]int{} // mínimo y máximo de sitios por escenario
	leakRates := []float64{}
	for seed := uint64(0); seed < 300; seed++ {
		series, truth := simSeries(t, seed, n)
		count := map[SimKind]int{}
		for sig, c := range series {
			kind := truth[sig]
			count[kind]++
			if err := checkShape(kind, c); err != nil {
				t.Fatalf("semilla %d: %v", seed, err)
			}
			if kind == SimLeak {
				leakRates = append(leakRates, float64(c[n-1]-c[0])/float64(n-1))
			}
		}
		for k, v := range count {
			r, ok := perKind[k]
			if !ok {
				r = [2]int{v, v}
			}
			perKind[k] = [2]int{min(r[0], v), max(r[1], v)}
		}
		for _, k := range []SimKind{SimSteady, SimBurst, SimPlateau} {
			if count[k] == 0 {
				t.Fatalf("%d sin %s", seed, k)
			}
		}
	}
	want := map[SimKind][2]int{SimSteady: {1, 3}, SimBurst: {1, 3}, SimPlateau: {1, 2}, SimDrain: {1, 1}, SimPeriodic: {1, 1}, SimLeak: {1, 4}}
	for k, w := range want {
		if perKind[k] != w {
			t.Errorf("%s: sitios por escenario %v, quiero %v", k, perKind[k], w)
		}
	}
	lo, hi := 2.0, 0.0
	for _, r := range leakRates {
		lo, hi = min(lo, r), max(hi, r)
	}
	if lo < 0.05 || lo > 0.3 || hi < 0.85 || hi > 1.05 {
		t.Errorf("ritmos de fuga entre %.3f y %.3f", lo, hi)
	}
}

// checkShape verifica las propiedades de cada forma, con el ruido de ±1 por
// snapshot.
func checkShape(kind SimKind, c []int) error {
	n := len(c)
	lo, hi := minMax(c)
	q := n / 4
	switch kind {
	case SimSteady:
		if hi-lo > 2 || lo < 1 || hi > 32 {
			return fmt.Errorf("estable %v", c)
		}
	case SimBurst:
		baseLo, baseHi := minMax(c[3*q:])
		if baseHi-baseLo > 2 || baseHi > 10 || hi-baseHi < 18 || hi > baseHi+4*420 {
			return fmt.Errorf("ráfagas %v", c)
		}
	case SimPlateau:
		top := c[n-1]
		tailLo, tailHi := minMax(c[n/2:])
		if tailHi-tailLo > 2 || top < 4 || top > 65 || c[0] > 1 {
			return fmt.Errorf("pool %v", c)
		}
	case SimDrain:
		return checkDrain(c)
	case SimPeriodic:
		if hi-lo < 4 || lo < 0 || hi > 30+55 {
			return fmt.Errorf("periódica %v", c)
		}
	case SimLeak:
		return checkLeak(c)
	}
	return nil
}

func checkDrain(c []int) error {
	n, q := len(c), len(c)/4
	_, hi := minMax(c)
	if c[0] > 1 || hi < 19 || hi > 120 || c[n-1] > 1 {
		return fmt.Errorf("rampa %v", c)
	}
	// Sube hasta un pico entre n/4 y n/2 y termina de drenar antes de 3n/4.
	peakAt := 0
	for i, v := range c {
		if v > c[peakAt] {
			peakAt = i
		}
	}
	if tailLo, tailHi := minMax(c[3*q:]); peakAt < q-1 || peakAt >= 2*q || tailLo < 0 || tailHi > 1 {
		return fmt.Errorf("rampa con pico en %d: %v", peakAt, c)
	}
	// Baja de forma monótona (con el ruido de ±1) desde el pico.
	for i := peakAt + 1; i < n; i++ {
		if c[i] > c[i-1]+2 {
			return fmt.Errorf("rampa que vuelve a subir: %v", c)
		}
	}
	return nil
}

func checkLeak(c []int) error {
	n := len(c)
	for i := 1; i < n; i++ {
		// Ritmo < 1 por snapshot: cada paso suma 0 o 1, nunca resta.
		if d := c[i] - c[i-1]; d < 0 || d > 1 {
			return fmt.Errorf("fuga no monótona o con saltos %v", c)
		}
	}
	if c[0] > 20 || c[n-1]-c[0] < 1 {
		return fmt.Errorf("fuga %v", c)
	}
	return nil
}
