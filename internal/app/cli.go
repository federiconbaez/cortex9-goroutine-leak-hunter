package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/adapters"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/ports"
)

const usage = `cx9-goroutine-leak-hunter: detecta fugas de goroutines en un proceso Go.

Toma snapshots de /debug/pprof/goroutine, agrupa las goroutines por firma
(operación bloqueante + frames de la aplicación + quién las creó) y marca como
fuga solo las firmas que crecen de forma sostenida (Mann-Kendall con
Bonferroni, pendiente de Theil-Sen, crecimiento en la segunda mitad y piso que
sube). Ráfagas, pools que se llenan y rampas que drenan no son fugas.

Uso:
  cx9-goroutine-leak-hunter watch URL [opciones]     snapshots por HTTP
  cx9-goroutine-leak-hunter analyze ARCHIVO... [opciones]
                                                     snapshots guardados (uno por archivo, en orden)
  cx9-goroutine-leak-hunter demo [--json]            criterio de aceptación (semilla 527)

Opciones de watch y analyze:
  --samples N        snapshots a tomar (watch; 30 por defecto)
  --interval D       tiempo entre snapshots (watch: espera; analyze: solo para el ritmo por minuto); 10s
  --top-k N          frames de la aplicación en la firma (6)
  --alpha A          nivel de significancia global, con Bonferroni (0.01)
  --min-slope S      pendiente mínima en goroutines por snapshot (0.1)
  --naive            usa el detector ingenuo (último vs primero), como comparación
  --json             salida JSON con todas las firmas

Códigos de salida: 0 sin fugas, 1 hay fugas (o la demo no cumple), 2 error de uso, red o lectura.
`

type options struct {
	samples  int
	interval time.Duration
	topK     int
	alpha    float64
	minSlope float64
	naive    bool
	json     bool
}

func parse(name string, args []string, stderr io.Writer) (*options, []string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = io.WriteString(stderr, usage) }
	o := &options{}
	fs.IntVar(&o.samples, "samples", 30, "")
	fs.DurationVar(&o.interval, "interval", 10*time.Second, "")
	fs.IntVar(&o.topK, "top-k", 6, "")
	fs.Float64Var(&o.alpha, "alpha", 0.01, "")
	fs.Float64Var(&o.minSlope, "min-slope", 0.1, "")
	fs.BoolVar(&o.naive, "naive", false, "")
	fs.BoolVar(&o.json, "json", false, "")
	// Permite opciones antes o después de los argumentos.
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if o.topK < 1 || o.interval < 0 || o.samples < 1 {
		return nil, nil, fmt.Errorf("%w: --top-k y --samples >= 1, --interval >= 0", domain.ErrBadParams)
	}
	return o, pos, nil
}

func (o *options) detector() (ports.Detector, error) {
	if o.naive {
		return adapters.NaiveDetector{Factor: 1.5, MinIncrease: 5}, nil
	}
	p := domain.DefaultParams()
	p.Alpha, p.MinSlope = o.alpha, o.minSlope
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return adapters.TrendDetector{Params: p}, nil
}

// Main corre la CLI y devuelve el código de salida.
func Main(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = io.WriteString(stdout, usage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	fail := func(err error) int {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	switch args[0] {
	case "watch", "analyze":
		o, pos, err := parse(args[0], args[1:], stderr)
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if err != nil {
			return fail(err)
		}
		det, err := o.detector()
		if err != nil {
			return fail(err)
		}
		var src ports.ProfileSource
		samples, wait := o.samples, o.interval
		if args[0] == "watch" {
			if len(pos) != 1 {
				return fail(fmt.Errorf("%w: watch necesita una URL", domain.ErrBadParams))
			}
			src = &adapters.HTTPSource{URL: pos[0], Client: &http.Client{Timeout: 30 * time.Second}}
		} else {
			if len(pos) == 0 {
				return fail(fmt.Errorf("%w: analyze necesita archivos", domain.ErrBadParams))
			}
			paths := expand(pos)
			src, samples, wait = &adapters.FileSource{Paths: paths}, len(paths), 0
		}
		snaps, err := Collect(ctx, src, adapters.StackNormalizer{TopK: o.topK}, samples, wait, Sleep)
		if err != nil {
			return fail(err)
		}
		findings, err := Analyze(snaps, det)
		if err != nil {
			return fail(err)
		}
		res := adapters.Result{Detector: det.Name(), Snapshots: len(snaps), Interval: o.interval, Findings: findings}
		if o.json {
			_, _ = io.WriteString(stdout, adapters.JSON(res))
		} else {
			_, _ = io.WriteString(stdout, adapters.Human(res))
		}
		if len(res.Leaks()) > 0 {
			return 1
		}
		return 0
	case "demo":
		fs := flag.NewFlagSet("demo", flag.ContinueOnError)
		fs.SetOutput(stderr)
		asJSON := fs.Bool("json", false, "salida JSON")
		seed := fs.Uint64("seed", 527, "semilla")
		if err := fs.Parse(args[1:]); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return 0
			}
			return 2
		}
		realRes, err := RunReal(ctx, *seed, 40)
		if err != nil {
			return fail(err)
		}
		sim, err := RunSim(ctx, *seed, 200, 40)
		if err != nil {
			return fail(err)
		}
		if *asJSON {
			_, _ = io.WriteString(stdout, DemoJSON(*seed, realRes, sim))
		} else {
			_, _ = io.WriteString(stdout, HumanDemo(*seed, realRes, sim))
		}
		if !realRes.OK() {
			return 1
		}
		return 0
	default:
		return fail(fmt.Errorf("%w: comando desconocido %q", domain.ErrBadParams, args[0]))
	}
}

// expand resuelve patrones glob (para shells que no los expanden) y ordena.
func expand(args []string) []string {
	var out []string
	for _, a := range args {
		m, err := filepath.Glob(a)
		if err != nil || len(m) == 0 {
			out = append(out, a)
			continue
		}
		sort.Strings(m)
		out = append(out, m...)
	}
	return out
}
