// Package app compone los puertos: toma snapshots, arma las series y corre el
// detector. También tiene la demo de aceptación.
package app

import (
	"context"
	"errors"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/adapters"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/ports"
)

// Sleep espera d o hasta que se cancele el contexto.
func Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Collect toma hasta `samples` snapshots (todos los que haya si samples <= 0
// y la fuente es finita), esperando `interval` entre uno y otro. Una fuente
// finita que se agota termina la toma sin error.
func Collect(ctx context.Context, src ports.ProfileSource, norm ports.Normalizer, samples int,
	interval time.Duration, sleep func(context.Context, time.Duration) error) ([]map[string]int, error) {
	var snaps []map[string]int
	for i := 0; samples <= 0 || i < samples; i++ {
		if i > 0 {
			if err := sleep(ctx, interval); err != nil {
				return nil, err
			}
		}
		recs, err := src.Next(ctx)
		if errors.Is(err, adapters.ErrExhausted) {
			break
		}
		if err != nil {
			return nil, err
		}
		snaps = append(snaps, domain.Count(recs, norm.Signature))
	}
	return snaps, nil
}

// Analyze arma las series y corre el detector.
func Analyze(snaps []map[string]int, det ports.Detector) ([]domain.Finding, error) {
	return det.Detect(domain.BuildSeries(snaps))
}
