package domain

import "math"

// MannKendall devuelve el estadístico S, el Z con corrección de continuidad y
// por empates, y el p-valor de dos colas (aproximación normal).
func MannKendall(xs []float64) (s int, z, p float64) {
	n := len(xs)
	for i := range xs {
		for j := i + 1; j < n; j++ {
			switch {
			case xs[j] > xs[i]:
				s++
			case xs[j] < xs[i]:
				s--
			}
		}
	}
	// Varianza con corrección por grupos de empates.
	nf := float64(n)
	v := nf * (nf - 1) * (2*nf + 5)
	sorted := sortedFloats(xs)
	for i := 0; i < n; {
		j := i
		for j < n && sorted[j] == sorted[i] {
			j++
		}
		t := float64(j - i)
		v -= t * (t - 1) * (2*t + 5)
		i = j
	}
	v /= 18
	// Si todos los valores empatan, v = 0 pero también S = 0 y Z queda en 0.
	switch {
	case s > 0:
		z = (float64(s) - 1) / math.Sqrt(v)
	case s < 0:
		z = (float64(s) + 1) / math.Sqrt(v)
	}
	p = math.Erfc(math.Abs(z) / math.Sqrt2)
	return s, z, p
}

// TheilSen es la mediana de las pendientes entre todos los pares de puntos
// (x = índice). Con menos de dos puntos vale 0.
func TheilSen(xs []float64) float64 {
	n := len(xs)
	if n < 2 {
		return 0
	}
	var slopes []float64
	for i := range xs {
		for j := i + 1; j < n; j++ {
			slopes = append(slopes, (xs[j]-xs[i])/float64(j-i))
		}
	}
	return median(slopes)
}

func median(xs []float64) float64 {
	s := sortedFloats(xs)
	m := len(s) / 2
	if len(s)%2 == 1 {
		return s[m]
	}
	return (s[m-1] + s[m]) / 2
}
