// Package ports define los puertos del hexágono. Solo interfaces y tipos del
// dominio; las implementaciones viven en internal/adapters.
package ports

import (
	"context"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// ProfileSource entrega un snapshot de goroutines por llamada.
type ProfileSource interface {
	Next(ctx context.Context) ([]domain.Record, error)
}

// Normalizer calcula la firma de un grupo de goroutines.
type Normalizer interface {
	Signature(r domain.Record) string
}

// Detector decide qué series son fugas.
type Detector interface {
	Name() string
	Detect(series []domain.Series) ([]domain.Finding, error)
}
