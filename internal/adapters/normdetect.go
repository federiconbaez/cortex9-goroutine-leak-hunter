package adapters

import (
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// StackNormalizer usa la firma del dominio con los primeros TopK frames.
type StackNormalizer struct{ TopK int }

// Signature implementa ports.Normalizer.
func (n StackNormalizer) Signature(r domain.Record) string {
	return domain.Signature(r, max(n.TopK, 1))
}

// TrendDetector es la prueba de crecimiento del dominio (Mann-Kendall,
// Theil-Sen, segunda mitad y piso).
type TrendDetector struct{ Params domain.Params }

// Name implementa ports.Detector.
func (TrendDetector) Name() string { return "trend" }

// Detect implementa ports.Detector.
func (d TrendDetector) Detect(s []domain.Series) ([]domain.Finding, error) {
	return domain.Detect(s, d.Params)
}

// NaiveDetector es la línea de base: fuga si el último snapshot supera al
// primero por un factor y una cantidad mínima.
type NaiveDetector struct {
	Factor      float64
	MinIncrease int
}

// Name implementa ports.Detector.
func (NaiveDetector) Name() string { return "naive" }

// Detect implementa ports.Detector.
func (d NaiveDetector) Detect(s []domain.Series) ([]domain.Finding, error) {
	out := make([]domain.Finding, 0, len(s))
	for _, x := range s {
		if len(x.Counts) == 0 {
			return nil, domain.ErrTooFewSamples
		}
		first, last := x.Counts[0], x.Counts[len(x.Counts)-1]
		hi := first
		for _, c := range x.Counts {
			hi = max(hi, c)
		}
		f := domain.Finding{Signature: x.Signature, First: first, Last: last, Max: hi, P: 1}
		f.Leak = float64(last) >= d.Factor*float64(first) && last-first >= d.MinIncrease
		f.Reason = "último vs primero"
		out = append(out, f)
	}
	return out, nil
}
