package adapters

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime/pprof"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
)

// ErrExhausted indica que una fuente finita no tiene más snapshots.
var ErrExhausted = errors.New("no hay más snapshots")

// maxProfile limita lo que se lee de una respuesta HTTP.
const maxProfile = 256 << 20

// HTTPSource lee `/debug/pprof/goroutine` de un proceso. Si la URL no trae
// `debug`, pide `debug=2`.
type HTTPSource struct {
	URL    string
	Client *http.Client
}

// Next pide un snapshot.
func (s *HTTPSource) Next(ctx context.Context) ([]domain.Record, error) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return nil, fmt.Errorf("url inválida: %w", err)
	}
	q := u.Query()
	if q.Get("debug") == "" {
		q.Set("debug", "2")
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("url inválida: %w", err)
	}
	c := s.Client
	if c == nil {
		c = http.DefaultClient
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: estado %d", u, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProfile))
	if err != nil {
		return nil, fmt.Errorf("GET %s: %w", u, err)
	}
	return ParseProfile(string(body)), nil
}

// FileSource devuelve un snapshot por archivo, en el orden dado.
type FileSource struct {
	Paths []string
	next  int
}

// Next lee el próximo archivo; ErrExhausted al terminar.
func (s *FileSource) Next(ctx context.Context) ([]domain.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.next >= len(s.Paths) {
		return nil, ErrExhausted
	}
	p := s.Paths[s.next]
	s.next++
	b, err := os.ReadFile(p) //nolint:gosec // la ruta la elige quien corre la herramienta
	if err != nil {
		return nil, err
	}
	return ParseProfile(string(b)), nil
}

// InProcessSource toma el perfil de goroutines del propio proceso.
type InProcessSource struct{}

// Next escribe el perfil debug=2 del proceso y lo parsea.
func (InProcessSource) Next(ctx context.Context) ([]domain.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&b, 2); err != nil {
		return nil, err
	}
	return ParseProfile(b.String()), nil
}
