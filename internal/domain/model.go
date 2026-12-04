// Package domain tiene el modelo de un snapshot de goroutines, la firma de una
// goroutine y la prueba estadística de crecimiento. No hace I/O.
package domain

import "errors"

// Frame es un frame de un stack de Go, de arriba hacia abajo.
type Frame struct {
	Func string
	File string
	Line int
}

// Record es un grupo de goroutines con el mismo stack en un snapshot. En
// formato debug=2 cada goroutine es un Record con Count 1.
type Record struct {
	Count     int
	State     string // estado del encabezado (debug=2), vacío en debug=1
	Frames    []Frame
	CreatedBy string // función que creó la goroutine, si se conoce
}

// Series es la cantidad de goroutines de una firma en cada snapshot.
type Series struct {
	Signature string
	Counts    []int
}

// Finding es el veredicto sobre una serie.
type Finding struct {
	Signature string
	First     int
	Last      int
	Max       int
	Slope     float64 // Theil-Sen, goroutines por snapshot
	TailSlope float64 // Theil-Sen de la segunda mitad
	P         float64 // p-valor de Mann-Kendall (dos colas)
	Alpha     float64 // umbral usado (con Bonferroni)
	Leak      bool
	Reason    string
}

// Errores del dominio.
var (
	ErrTooFewSamples = errors.New("muy pocos snapshots para decidir")
	ErrBadParams     = errors.New("parámetros inválidos")
)

// BuildSeries arma una serie por firma a partir de los snapshots (firma →
// cantidad). Las firmas ausentes en un snapshot cuentan 0. Orden por firma.
func BuildSeries(snaps []map[string]int) []Series {
	seen := map[string]bool{}
	var sigs []string
	for _, s := range snaps {
		for sig := range s {
			if !seen[sig] {
				seen[sig] = true
				sigs = append(sigs, sig)
			}
		}
	}
	sortStrings(sigs)
	out := make([]Series, 0, len(sigs))
	for _, sig := range sigs {
		counts := make([]int, len(snaps))
		for i, s := range snaps {
			counts[i] = s[sig]
		}
		out = append(out, Series{Signature: sig, Counts: counts})
	}
	return out
}

// Count suma las goroutines de un snapshot por firma.
func Count(records []Record, signature func(Record) string) map[string]int {
	out := map[string]int{}
	for _, r := range records {
		n := r.Count
		if n <= 0 {
			n = 1
		}
		out[signature(r)] += n
	}
	return out
}
