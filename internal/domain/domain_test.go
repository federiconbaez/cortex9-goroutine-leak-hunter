package domain

import (
	"errors"
	"math"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestNormalizeFunc(t *testing.T) {
	cases := map[string]string{
		"main.(*Server).handle(0xc000010000, {0x4b2a, 0x3})": "main.(*Server).handle",
		"github.com/acme/api/v2/handler.Serve.func2.1(...)":  "github.com/acme/api/v2/handler.Serve.funcN",
		"main.worker.gowrap3()":                              "main.worker.gowrapN",
		"main.Map[...](0x1)":                                 "main.Map",
		"main.(*T)":                                          "main.(*T)",
		"main.f.7":                                           "main.f.7",
		"weird)":                                             "weird)",
		"(x)":                                                "(x)",
		"  runtime.gopark(0x1?, 0x2?, 0x3?)  ":               "runtime.gopark",
		"github.com/a/b.(*Pool[...]).run.func1()":            "github.com/a/b.(*Pool).run.funcN",
		"github.com/a/b.c.funcx()":                           "github.com/a/b.c.funcx",
		"main.func":                                          "main.func",
	}
	for in, want := range cases {
		if got := NormalizeFunc(in); got != want {
			t.Errorf("NormalizeFunc(%q) = %q, quiero %q", in, got, want)
		}
	}
}

func TestIsRuntime(t *testing.T) {
	for _, f := range []string{"runtime.gopark", "sync.(*Mutex).Lock", "net/http.(*conn).serve", "internal/poll.runtime_pollWait", "time.Sleep", "os"} {
		if !IsRuntime(f) {
			t.Errorf("%s debería ser runtime", f)
		}
	}
	for _, f := range []string{"main.main", "main", "github.com/acme/x.f", "example.com/y.(*T).g"} {
		if IsRuntime(f) {
			t.Errorf("%s no debería ser runtime", f)
		}
	}
}

func rec(state string, frames ...string) Record {
	r := Record{Count: 1, State: state}
	for _, f := range frames {
		r.Frames = append(r.Frames, Frame{Func: f, File: "/x.go", Line: 1})
	}
	return r
}

func TestState(t *testing.T) {
	if got := State(rec("chan receive, 12 minutes")); got != "chan receive" {
		t.Fatal(got)
	}
	if got := State(rec("chan receive (nil chan)")); got != "chan receive" {
		t.Fatal(got)
	}
	cases := map[string]string{
		"runtime.chanrecv1(0x1)":              "chan receive",
		"runtime.chansend1(0x1)":              "chan send",
		"runtime.selectgo(0x1)":               "select",
		"runtime.block()":                     "select (no cases)",
		"sync.runtime_SemacquireMutex(0x1)":   "sync.Mutex.Lock",
		"sync.runtime_SemacquireRWMutex(0x1)": "sync.RWMutex.Lock",
		"sync.runtime_Semacquire(0x1)":        "semacquire",
		"sync.runtime_notifyListWait(0x1)":    "sync.Cond.Wait",
		"internal/poll.runtime_pollWait(0x1)": "IO wait",
		"time.Sleep(0x1)":                     "sleep",
		"main.busy()":                         "unknown",
	}
	for f, want := range cases {
		if got := State(rec("", "runtime.gopark(0x1)", f, "main.main()")); got != want {
			t.Errorf("%s: %q, quiero %q", f, got, want)
		}
	}
}

func TestSignature(t *testing.T) {
	r := rec("chan receive, 3 minutes", "runtime.gopark(0x1)", "runtime.chanrecv1(0x2)",
		"github.com/a/svc.(*W).loop.func1(0xc0001)", "github.com/a/svc.(*W).loop.func1(0xc0001)",
		"github.com/a/svc.Start(0x3)")
	r.CreatedBy = "github.com/a/svc.Start in goroutine 1"
	want := "chan receive | github.com/a/svc.(*W).loop.funcN < github.com/a/svc.Start | creada por github.com/a/svc.Start in goroutine 1"
	if got := Signature(r, 6); got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
	if got := Signature(r, 1); !strings.Contains(got, "| github.com/a/svc.(*W).loop.funcN |") {
		t.Fatal(got)
	}
	// Solo runtime: se usan esos frames.
	rt := rec("", "runtime.gopark(0x1)", "runtime.gopark(0x2)", "runtime.bgsweep(0x1)")
	if got := Signature(rt, 6); got != "unknown | runtime.gopark < runtime.bgsweep" {
		t.Fatal(got)
	}
}

// I1: ids, argumentos, offsets, minutos y numeración de closures no cambian la firma.
func TestSignatureStableProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(527, 1))
	for i := 0; i < 500; i++ {
		a := rec("select, "+itoa(r.IntN(90))+" minutes", "runtime.gopark("+hex(r)+")", "runtime.selectgo("+hex(r)+")",
			"github.com/a/b.(*C).run.func"+itoa(1+r.IntN(5))+"("+hex(r)+", "+hex(r)+")", "github.com/a/b.Serve("+hex(r)+")")
		b := rec("select", "runtime.gopark(0x1)", "runtime.selectgo(0x2)", "github.com/a/b.(*C).run.func1()", "github.com/a/b.Serve(...)")
		if Signature(a, 6) != Signature(b, 6) {
			t.Fatalf("%s\n%s", Signature(a, 6), Signature(b, 6))
		}
	}
}

func itoa(n int) string {
	return strings.TrimSpace(strings.Repeat(" ", 0) + string(rune('0'+n%10)) + func() string {
		if n >= 10 {
			return string(rune('0' + n/10%10))
		}
		return ""
	}())
}

func hex(r *rand.Rand) string {
	const d = "0123456789abcdef"
	var b strings.Builder
	b.WriteString("0x")
	for i := 0; i < 1+r.IntN(10); i++ {
		b.WriteByte(d[r.IntN(16)])
	}
	return b.String()
}

func TestCountAndBuildSeries(t *testing.T) {
	sig := func(r Record) string { return r.State }
	c := Count([]Record{{Count: 3, State: "a"}, {Count: 0, State: "a"}, {Count: 2, State: "b"}}, sig)
	if c["a"] != 4 || c["b"] != 2 {
		t.Fatal(c)
	}
	s := BuildSeries([]map[string]int{{"b": 1}, {"a": 2, "b": 3}, {}})
	if len(s) != 2 || s[0].Signature != "a" || s[1].Signature != "b" {
		t.Fatal(s)
	}
	if !equal(s[0].Counts, []int{0, 2, 0}) || !equal(s[1].Counts, []int{1, 3, 0}) {
		t.Fatal(s)
	}
	if len(BuildSeries(nil)) != 0 {
		t.Fatal("vacío")
	}
}

func equal(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestMannKendallKnownValues(t *testing.T) {
	// Serie creciente de 10: S = 45, var = 10·9·25/18 = 125, Z = 44/√125.
	xs := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	s, z, p := MannKendall(xs)
	if s != 45 || !approx(z, 44/math.Sqrt(125)) || !approx(p, math.Erfc(z/math.Sqrt2)) {
		t.Fatal(s, z, p)
	}
	s, z, _ = MannKendall([]float64{10, 9, 8, 7, 6, 5, 4, 3, 2, 1})
	if s != -45 || !approx(z, -44/math.Sqrt(125)) {
		t.Fatal(s, z)
	}
	// Empates: 1,1,2,2 → S = 4; var = (4·3·13 − 2·(2·1·9))/18 = 120/18.
	s, z, _ = MannKendall([]float64{1, 1, 2, 2})
	if s != 4 || !approx(z, 3/math.Sqrt(120.0/18)) {
		t.Fatal(s, z)
	}
	if s, z, p := MannKendall([]float64{5, 5, 5, 5}); s != 0 || z != 0 || p != 1 {
		t.Fatal(s, z, p)
	}
	if _, z, p := MannKendall([]float64{1, 3, 2, 3, 1, 2}); z != 0 && p > 1 {
		t.Fatal(z, p)
	}
	if s, z, p := MannKendall([]float64{2, 1, 2, 1, 2, 1, 2, 1}); s >= 0 && s != 0 || p < 0.5 {
		t.Fatal(s, z, p)
	}
}

func TestTheilSen(t *testing.T) {
	if TheilSen(nil) != 0 || TheilSen([]float64{3}) != 0 {
		t.Fatal("cortos")
	}
	if got := TheilSen([]float64{0, 2, 4, 6}); !approx(got, 2) {
		t.Fatal(got)
	}
	// Un outlier no mueve la mediana de pendientes.
	if got := TheilSen([]float64{0, 1, 2, 100, 4, 5}); !approx(got, 1) {
		t.Fatal(got)
	}
	if got := TheilSen([]float64{0, 1, 3}); !approx(got, 1.5) {
		t.Fatal(got)
	}
}

func ramp(n int, f func(i int) int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = f(i)
	}
	return out
}

func findings(t *testing.T, counts ...[]int) []Finding {
	t.Helper()
	var s []Series
	for i, c := range counts {
		s = append(s, Series{Signature: string(rune('a' + i)), Counts: c})
	}
	f, err := Detect(s, DefaultParams())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestDetectShapes(t *testing.T) {
	n := 40
	leak := ramp(n, func(i int) int { return 5 + i/2 })
	burst := ramp(n, func(i int) int {
		if i >= 15 && i < 19 {
			return 300
		}
		return 4
	})
	plateau := ramp(n, func(i int) int { return min(i, 20) })
	drain := ramp(n, func(i int) int {
		if i < 25 {
			return i * 4
		}
		return max(0, 100-(i-25)*8)
	})
	steady := ramp(n, func(i int) int { return 5 + i%3 })
	slow := ramp(n, func(i int) int { return i / 10 })
	f := findings(t, leak, burst, plateau, drain, steady, slow)
	want := []struct {
		leak   bool
		reason string
	}{
		{true, "crece de forma sostenida"},
		{false, "sin tendencia significativa"},
		{false, "dejó de crecer en la segunda mitad"},
		{false, "sin tendencia significativa"},
		{false, "sin tendencia significativa"},
		{false, "pendiente menor que el mínimo"},
	}
	for i, w := range want {
		if f[i].Leak != w.leak || f[i].Reason != w.reason {
			t.Errorf("serie %d: %+v", i, f[i])
		}
	}
	if f[0].First != 5 || f[0].Last != 5+39/2 || f[0].Max != 24 || !approx(f[0].Slope, 0.5) {
		t.Errorf("%+v", f[0])
	}
	if !approx(f[0].Alpha, 0.01/6) {
		t.Error(f[0].Alpha)
	}
}

func TestDetectErrors(t *testing.T) {
	if f, err := Detect(nil, DefaultParams()); err != nil || f != nil {
		t.Fatal(f, err)
	}
	_, err := Detect([]Series{{Counts: []int{1, 2}}, {Counts: []int{1}}}, DefaultParams())
	if !errors.Is(err, ErrBadParams) {
		t.Fatal(err)
	}
	_, err = Detect([]Series{{Counts: []int{1, 2, 3}}}, DefaultParams())
	if !errors.Is(err, ErrTooFewSamples) || !strings.Contains(err.Error(), "3 snapshots, hacen falta 8") {
		t.Fatal(err)
	}
	for _, p := range []Params{{Alpha: 0, MinSlope: 1, MinSamples: 8}, {Alpha: 1, MinSlope: 1, MinSamples: 8},
		{Alpha: 0.1, MinSlope: -1, MinSamples: 8}, {Alpha: 0.1, MinSlope: math.NaN(), MinSamples: 8}, {Alpha: 0.1, MinSamples: 3}} {
		if _, err := Detect([]Series{{Counts: ramp(10, func(i int) int { return i })}}, p); !errors.Is(err, ErrBadParams) {
			t.Errorf("%+v: %v", p, err)
		}
	}
	if DefaultParams().Validate() != nil {
		t.Fatal("default inválido")
	}
	if err := (Params{Alpha: 0.5, MinSlope: 0, MinSamples: 4}).Validate(); err != nil {
		t.Fatal(err)
	}
}

// I2 e I3: propiedades sobre series aleatorias.
func TestDetectProperties(t *testing.T) {
	r := rand.New(rand.NewPCG(527, 2))
	p := DefaultParams()
	for it := 0; it < 300; it++ {
		n := 12 + r.IntN(40)
		base := r.IntN(20)
		// Ráfagas sobre una base estable que terminan antes del último cuarto
		// de la ventana: nunca son fuga. (Una ráfaga que sigue abierta al
		// final de la ventana es ambigua; ver límites en el CONTRACT.)
		burst := ramp(n, func(int) int { return base + r.IntN(3) })
		for k := 0; k < 1+r.IntN(3); k++ {
			w, h := 1+r.IntN(4), 10+r.IntN(500)
			at := r.IntN(n*3/4 - w)
			for i := at; i < min(n, at+w); i++ {
				burst[i] += h
			}
		}
		// Un pool que se llena en la primera mitad y queda fijo.
		top := 5 + r.IntN(50)
		fill := 1 + r.IntN(n/2)
		plateau := ramp(n, func(i int) int { return top * min(i, fill) / fill })
		// Una fuga con ruido.
		rate := 0.3 + r.Float64()
		leak := ramp(n, func(i int) int { return base + int(rate*float64(i)) + r.IntN(2) })
		f, err := Detect([]Series{{"burst", burst}, {"leak", leak}, {"plateau", plateau}}, p)
		if err != nil {
			t.Fatal(err)
		}
		if f[0].Leak || f[2].Leak {
			t.Fatalf("falso positivo: %+v / %+v\n%v\n%v", f[0], f[2], burst, plateau)
		}
		if !f[1].Leak {
			t.Fatalf("fuga no detectada: %+v %v", f[1], leak)
		}
		// I3: escalar y desplazar no cambian el veredicto de una fuga.
		k, c := 1+r.IntN(5), r.IntN(100)
		scaled := ramp(n, func(i int) int { return leak[i]*k + c })
		g, _ := Detect([]Series{{"burst", burst}, {"leak", scaled}, {"plateau", plateau}}, p)
		if !g[1].Leak {
			t.Fatalf("I3: %+v", g[1])
		}
		// I4: mismo resultado en otra corrida.
		h, _ := Detect([]Series{{"burst", burst}, {"leak", leak}, {"plateau", plateau}}, p)
		for i := range f {
			if f[i] != h[i] {
				t.Fatal("no determinista")
			}
		}
	}
}

func TestMutationEdges(t *testing.T) {
	if got := stripArgs("(x)"); got != "(x)" {
		t.Fatalf("stripArgs: %q", got)
	}
	for _, f := range []string{"main.f.func0", "main.f.func9"} {
		if got := NormalizeFunc(f); got != "main.f.funcN" {
			t.Errorf("%s -> %s", f, got)
		}
	}
	for _, f := range []string{"main.f.func/", "main.f.func:"} {
		if got := NormalizeFunc(f); got != f {
			t.Errorf("%s -> %s", f, got)
		}
	}
	if !IsRuntime("a/.b") || IsRuntime("x.io/.b") {
		t.Fatal("paquete con punto al inicio del último segmento")
	}
	if got := median([]float64{1, 2, 3, 10}); got != 2.5 {
		t.Fatalf("median: %v", got)
	}
	if got := TheilSen([]float64{1, 3}); got != 2 {
		t.Fatalf("TheilSen de dos puntos: %v", got)
	}
	if s, z, p := MannKendall([]float64{4, 4, 4}); s != 0 || z != 0 || p != 1 {
		t.Fatalf("empates: %d %v %v", s, z, p)
	}
	if s, z, p := MannKendall([]float64{1}); s != 0 || z != 0 || p != 1 {
		t.Fatalf("un valor: %d %v %v", s, z, p)
	}
	p := DefaultParams()
	counts := make([]int, p.MinSamples)
	for i := range counts {
		counts[i] = 3 * i
	}
	if _, err := Detect([]Series{{Signature: "x", Counts: counts}}, p); err != nil {
		t.Fatalf("con exactamente MinSamples: %v", err)
	}
	r := Record{State: "select", Frames: []Frame{{Func: "main.a"}, {Func: "main.b"}}}
	if got := Signature(r, 2); got != "select | main.a < main.b" {
		t.Fatal(got)
	}
}
