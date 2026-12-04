package adapters

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// SimKind es la forma de una serie simulada.
type SimKind string

// Formas simuladas: solo SimLeak es una fuga.
const (
	SimSteady   SimKind = "estable"
	SimBurst    SimKind = "ráfagas"
	SimPlateau  SimKind = "pool que se llena"
	SimDrain    SimKind = "rampa que drena"
	SimPeriodic SimKind = "periódica"
	SimLeak     SimKind = "fuga"
)

type simSite struct {
	name   string
	kind   SimKind
	counts []int
}

// SimSource es un escenario sintético con verdad conocida: varias firmas con
// formas que no son fugas y entre 0 y 4 fugas de ritmo variable, con ruido.
type SimSource struct {
	sites []simSite
	next  int
	n     int
}

// NewSimSource arma el escenario de una semilla con n snapshots (n >= 8).
func NewSimSource(seed uint64, n int) *SimSource {
	r := rand.New(rand.NewPCG(seed, 527))
	s := &SimSource{n: n}
	noise := func() int { return r.IntN(3) - 1 }
	add := func(kind SimKind, f func(i int) int) {
		c := make([]int, n)
		for i := range c {
			c[i] = max(0, f(i)+noise())
		}
		s.sites = append(s.sites, simSite{name: fmt.Sprintf("site%02d", len(s.sites)), kind: kind, counts: c})
	}
	for k := 0; k < 1+r.IntN(3); k++ {
		base := 2 + r.IntN(30)
		add(SimSteady, func(int) int { return base })
	}
	for k := 0; k < 1+r.IntN(3); k++ {
		base := r.IntN(10)
		type b struct{ at, w, h int }
		var bs []b
		for j := 0; j < 1+r.IntN(4); j++ {
			w := 1 + r.IntN(4)
			bs = append(bs, b{r.IntN(n*3/4 - w), w, 20 + r.IntN(400)})
		}
		add(SimBurst, func(i int) int {
			v := base
			for _, x := range bs {
				if i >= x.at && i < x.at+x.w {
					v += x.h
				}
			}
			return v
		})
	}
	for k := 0; k < 1+r.IntN(2); k++ {
		top, fill := 5+r.IntN(60), 2+r.IntN(n/2-1)
		add(SimPlateau, func(i int) int { return top * min(i, fill) / fill })
	}
	for k := 0; k < r.IntN(2); k++ {
		peak := 20 + r.IntN(100)
		up := n/4 + r.IntN(n/4)
		down := up + 1 + r.IntN(n/4)
		add(SimDrain, func(i int) int {
			switch {
			case i <= up:
				return peak * i / up
			case i < down:
				return peak * (down - i) / (down - up)
			default:
				return 0
			}
		})
	}
	for k := 0; k < r.IntN(2); k++ {
		amp, per, base := 5+r.IntN(50), 4+r.IntN(10), 10+r.IntN(20)
		add(SimPeriodic, func(i int) int {
			return base + int(float64(amp)*math.Sin(2*math.Pi*float64(i)/float64(per)))
		})
	}
	for k := 0; k < r.IntN(5); k++ {
		rate := 0.15 + 0.85*r.Float64()
		base := r.IntN(20)
		whole, frac := math.Modf(rate)
		cur := base
		c := make([]int, n)
		for i := range c {
			// Llegadas con ritmo medio `rate` por snapshot; nunca se liberan.
			cur += int(whole)
			if r.Float64() < frac {
				cur++
			}
			c[i] = cur
		}
		s.sites = append(s.sites, simSite{name: fmt.Sprintf("site%02d", len(s.sites)), kind: SimLeak, counts: c})
	}
	return s
}

// Truth devuelve la forma de cada firma simulada.
func (s *SimSource) Truth(norm interface{ Signature(domain.Record) string }) map[string]SimKind {
	out := map[string]SimKind{}
	for _, site := range s.sites {
		out[norm.Signature(s.record(site, 1))] = site.kind
	}
	return out
}

func (s *SimSource) record(site simSite, count int) domain.Record {
	return domain.Record{
		Count: count, State: "chan receive",
		Frames:    []domain.Frame{{Func: "runtime.gopark"}, {Func: "github.com/sim/svc." + site.name + "()"}},
		CreatedBy: "github.com/sim/svc.Start",
	}
}

// Next devuelve el próximo snapshot; ErrExhausted después de n.
func (s *SimSource) Next(ctx context.Context) ([]domain.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.next >= s.n {
		return nil, ErrExhausted
	}
	i := s.next
	s.next++
	var out []domain.Record
	for _, site := range s.sites {
		if c := site.counts[i]; c > 0 {
			out = append(out, s.record(site, c))
		}
	}
	return out, nil
}
