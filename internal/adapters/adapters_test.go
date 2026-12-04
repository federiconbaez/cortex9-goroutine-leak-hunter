package adapters

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/http/pprof"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/domain"
	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/ports"
)

const debug2 = `goroutine 1 [running]:
main.main()
	/app/main.go:10 +0x25

goroutine 18 [chan receive, 3 minutes]:
github.com/acme/svc.(*W).loop(0xc000010000)
	/app/w.go:5 +0x3
...additional frames elided...
created by github.com/acme/svc.Start in goroutine 1
	/app/w.go:3 +0x1

goroutine 19 gp=0xc000 m=nil [select]:
runtime.gopark(0x1?)
	/usr/local/go/src/runtime/proc.go:435 +0xce
github.com/acme/svc.wait()
	/app/x.go:bad
created by main.main
`

const debug1 = `goroutine profile: total 7
3 @ 0x43a4c5 0x406f9c 0x6a4b12
#	0x6a4b11	github.com/acme/svc.(*W).loop+0x31			/app/w.go:5
#	0x6a4b12	github.com/acme/svc.Start+0x2	/app/s.go

# labels: {"k":"v"}
4 @ 0x43a4c5
#	0x43a4c4	runtime.gopark+0xce	/usr/local/go/src/runtime/proc.go:435
#	0x406f9b	runtime.chanrecv1+0x1b	/usr/local/go/src/runtime/chan.go:489
#	bad
`

func TestParseDebug2(t *testing.T) {
	rs := ParseProfile(debug2)
	if len(rs) != 3 {
		t.Fatalf("%d %+v", len(rs), rs)
	}
	if rs[1].State != "chan receive, 3 minutes" || rs[1].CreatedBy != "github.com/acme/svc.Start" || rs[1].Count != 1 {
		t.Fatalf("%+v", rs[1])
	}
	if f := rs[1].Frames[0]; f.File != "/app/w.go" || f.Line != 5 || len(rs[1].Frames) != 1 {
		t.Fatalf("%+v", rs[1].Frames)
	}
	if rs[2].State != "select" || rs[2].CreatedBy != "main.main" || rs[2].Frames[1].Line != 0 || rs[2].Frames[1].File != "/app/x.go:bad" {
		t.Fatalf("%+v", rs[2])
	}
	if got := ParseProfile("goroutine 1 [running]:\r\nmain.main()\r\n\t/a.go:1 +0x1\r\n"); len(got) != 1 || got[0].Frames[0].Line != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestParseDebug1(t *testing.T) {
	rs := ParseProfile(debug1)
	if len(rs) != 2 || rs[0].Count != 3 || rs[1].Count != 4 {
		t.Fatalf("%+v", rs)
	}
	if rs[0].Frames[0].Func != "github.com/acme/svc.(*W).loop" || rs[0].Frames[0].Line != 5 || rs[0].Frames[1].File != "/app/s.go" {
		t.Fatalf("%+v", rs[0].Frames)
	}
	if len(rs[1].Frames) != 2 || domain.State(rs[1]) != "chan receive" {
		t.Fatalf("%+v", rs[1])
	}
	if got := ParseProfile("goroutine profile: total 1\n1 @ 0x1\n#\t0x1\tmain.f+0x1\t/a.go:2"); len(got) != 1 || got[0].Frames[0].Line != 2 {
		t.Fatalf("%+v", got)
	}
	if got := ParseProfile("goroutine profile: total 0\nx @ y\n0 @ 0x1\n"); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

func TestParseRealProfilesAgree(t *testing.T) {
	block := make(chan int)
	done := make(chan struct{})
	for i := 0; i < 3; i++ {
		go func() { <-block; done <- struct{}{} }()
	}
	defer func() {
		close(block)
		for i := 0; i < 3; i++ {
			<-done
		}
	}()
	srv := httptest.NewServer(http.HandlerFunc(pprof.Index))
	defer srv.Close()
	norm := StackNormalizer{TopK: 6}
	count := func(rs []domain.Record) int {
		n := 0
		for sig, c := range domain.Count(rs, norm.Signature) {
			// debug=1 no trae el estado; la firma coincide en los frames.
			if strings.Contains(sig, "| github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/adapters.TestParseRealProfilesAgree.funcN") {
				n += c
			}
		}
		return n
	}
	for _, q := range []string{"/debug/pprof/goroutine", "/debug/pprof/goroutine?debug=1"} {
		rs, err := (&HTTPSource{URL: srv.URL + q}).Next(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got := count(rs); got != 3 {
			t.Errorf("%s: %d goroutines bloqueadas, quiero 3", q, got)
		}
	}
	rs, err := InProcessSource{}.Next(context.Background())
	if err != nil || count(rs) != 3 {
		t.Fatal(err, count(rs))
	}
}

func TestSourcesErrors(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := (&HTTPSource{URL: srv.URL}).Next(ctx); err == nil || !strings.Contains(err.Error(), "estado 404") {
		t.Fatal(err)
	}
	if _, err := (&HTTPSource{URL: "://x"}).Next(ctx); err == nil || !strings.Contains(err.Error(), "url inválida") {
		t.Fatal(err)
	}
	if _, err := (&HTTPSource{URL: "http://127.0.0.1:1/x"}).Next(ctx); err == nil {
		t.Fatal("sin error de red")
	}
	if _, err := (&HTTPSource{URL: "http://a b/"}).Next(ctx); err == nil {
		t.Fatal("url con espacio")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, s := range []ports.ProfileSource{&FileSource{Paths: []string{"x"}}, InProcessSource{}, NewSimSource(1, 8)} {
		if _, err := s.Next(canceled); !errors.Is(err, context.Canceled) {
			t.Errorf("%T: %v", s, err)
		}
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte(debug2), 0o600); err != nil {
		t.Fatal(err)
	}
	fs := &FileSource{Paths: []string{p, filepath.Join(dir, "no")}}
	if rs, err := fs.Next(ctx); err != nil || len(rs) != 3 {
		t.Fatal(rs, err)
	}
	if _, err := fs.Next(ctx); err == nil {
		t.Fatal("archivo inexistente")
	}
	if _, err := fs.Next(ctx); !errors.Is(err, ErrExhausted) {
		t.Fatal(err)
	}
}

func TestSimSource(t *testing.T) {
	norm := StackNormalizer{TopK: 6}
	a, b := NewSimSource(527, 40), NewSimSource(527, 40)
	if len(a.Truth(norm)) == 0 || len(a.Truth(norm)) != len(b.Truth(norm)) {
		t.Fatal("verdad")
	}
	kinds := map[SimKind]int{}
	for s := uint64(0); s < 50; s++ {
		for _, k := range NewSimSource(s, 40).Truth(norm) {
			kinds[k]++
		}
	}
	for _, k := range []SimKind{SimSteady, SimBurst, SimPlateau, SimDrain, SimPeriodic, SimLeak} {
		if kinds[k] == 0 {
			t.Errorf("falta la forma %s", k)
		}
	}
	n := 0
	for {
		ra, err := a.Next(context.Background())
		if errors.Is(err, ErrExhausted) {
			break
		}
		rb, _ := b.Next(context.Background())
		if len(ra) != len(rb) {
			t.Fatal("no determinista")
		}
		n++
	}
	if n != 40 {
		t.Fatal(n)
	}
}

func TestDetectorsAndNormalizer(t *testing.T) {
	r := domain.Record{State: "select", Frames: []domain.Frame{{Func: "main.a()"}, {Func: "main.b()"}}}
	if got := (StackNormalizer{TopK: 0}).Signature(r); got != "select | main.a" {
		t.Fatal(got)
	}
	series := []domain.Series{{Signature: "up", Counts: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}}, {Signature: "flat", Counts: []int{3, 3, 3, 3, 3, 3, 3, 3, 3, 4}}}
	var dets = []ports.Detector{TrendDetector{Params: domain.DefaultParams()}, NaiveDetector{Factor: 1.5, MinIncrease: 5}}
	for _, d := range dets {
		f, err := d.Detect(series)
		if err != nil || !f[0].Leak || f[1].Leak {
			t.Errorf("%s: %+v %v", d.Name(), f, err)
		}
	}
	if dets[0].Name() != "trend" || dets[1].Name() != "naive" {
		t.Fatal("nombres")
	}
	f, _ := dets[1].Detect([]domain.Series{{Signature: "x", Counts: []int{10, 50, 14}}})
	if f[0].Leak || f[0].Max != 50 || f[0].Reason != "último vs primero" {
		t.Fatalf("%+v", f[0])
	}
	f, _ = dets[1].Detect([]domain.Series{{Signature: "x", Counts: []int{10, 15}}})
	if !f[0].Leak {
		t.Fatalf("15 >= 1.5·10 y +5: %+v", f[0])
	}
	f, _ = dets[1].Detect([]domain.Series{{Signature: "x", Counts: []int{2, 6}}})
	if f[0].Leak {
		t.Fatalf("+4 < 5: %+v", f[0])
	}
	if _, err := dets[1].Detect([]domain.Series{{Signature: "x"}}); !errors.Is(err, domain.ErrTooFewSamples) {
		t.Fatal(err)
	}
}

func FuzzParseProfile(f *testing.F) {
	for _, s := range []string{debug1, debug2, "", "goroutine profile: total", "goroutine 1 [", "1 @ 0x\n#\t", "goroutine 1 []:\n\t\ncreated by x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		for _, r := range ParseProfile(s) {
			_ = domain.Signature(r, 6)
			if r.Count < 1 {
				t.Fatalf("cuenta %d", r.Count)
			}
		}
	})
}

func TestParseEdges(t *testing.T) {
	if f, l := splitLocation(":12"); f != "" || l != 12 {
		t.Fatalf("%q %d", f, l)
	}
	if f, l := splitLocation("/a.go:x +0x1"); f != "/a.go:x" || l != 0 {
		t.Fatalf("%q %d", f, l)
	}
	if _, ok := goroutineHeader("goroutine 1 running]:"); ok {
		t.Fatal("sin corchete de apertura")
	}
	rs := ParseProfile("goroutine 1 [select]:\nmain.f()\n\t/a.go:1 +0x1\ncreated by  in goroutine 1\n")
	if len(rs) != 1 || rs[0].CreatedBy != "" {
		t.Fatalf("%+v", rs)
	}
	in := "goroutine profile: total 2\n2 @ 0x1\n#\t0x1\tmain.f+0x1\n\n#\t0x2\tmain.stray+0x1\t/z.go:1\n"
	rs = ParseProfile(in)
	if len(rs) != 1 || len(rs[0].Frames) != 1 || rs[0].Frames[0].Func != "main.f" || rs[0].Frames[0].File != "" {
		t.Fatalf("%+v", rs)
	}
	f, _ := NaiveDetector{Factor: 1.5, MinIncrease: 5}.Detect([]domain.Series{{Signature: "x", Counts: []int{20, 25}}})
	if f[0].Leak {
		t.Fatalf("25 < 1.5·20: %+v", f[0])
	}
}
