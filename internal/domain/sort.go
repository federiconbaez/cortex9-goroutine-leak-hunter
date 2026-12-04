package domain

import "sort"

func sortStrings(s []string) { sort.Strings(s) }

func sortedFloats(xs []float64) []float64 {
	c := append([]float64(nil), xs...)
	sort.Float64s(c)
	return c
}
