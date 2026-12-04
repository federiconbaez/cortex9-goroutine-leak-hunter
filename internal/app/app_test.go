package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/adapters"
)

// profile arma un perfil debug=2 con `leak` goroutines en f y `flat` en g.
func profile(leak, flat int) string {
	var b strings.Builder
	b.WriteString("goroutine 1 [running]:\nmain.main()\n\t/app/main.go:1 +0x1\n\n")
	for i := 0; i < leak; i++ {
		fmt.Fprintf(&b, "goroutine %d [chan receive]:\nexample.com/svc.f()\n\t/app/f.go:3 +0x1\ncreated by main.main in goroutine 1\n\t/app/main.go:2 +0x1\n\n", 10+i)
	}
	for i := 0; i < flat; i++ {
		fmt.Fprintf(&b, "goroutine %d [select]:\nexample.com/svc.g()\n\t/app/g.go:3 +0x1\ncreated by main.main in goroutine 1\n\t/app/main.go:4 +0x1\n\n", 1000+i)
	}
	return b.String()
}

func run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := Main(context.Background(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func writeSnaps(t *testing.T, leaky bool) string {
	t.Helper()
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		leak := 2
		if leaky {
			leak = 2 + 3*i
		}
		p := filepath.Join(dir, fmt.Sprintf("snap-%02d.txt", i))
		if err := os.WriteFile(p, []byte(profile(leak, 5+i%2)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestHelpAndUsageErrors(t *testing.T) {
	for _, a := range [][]string{{"--help"}, {"-h"}, {"help"}, {"watch", "-h"}, {"demo", "-h"}} {
		code, out, errOut := run(a...)
		if code != 0 || !strings.Contains(out+errOut, "Códigos de salida") && a[0] != "demo" {
			t.Errorf("%v: %d", a, code)
		}
	}
	if code, out, _ := run(); code != 2 || !strings.Contains(out, "Uso:") {
		t.Fatal(code)
	}
	cases := map[string][]string{
		"comando desconocido":           {"nope"},
		"watch necesita una URL":        {"watch"},
		"analyze necesita archivos":     {"analyze"},
		"--top-k y --samples":           {"analyze", "--top-k", "0", "x"},
		"alpha":                         {"analyze", "--alpha", "2", "x"},
		"no such file":                  {"analyze", "/nonexistent/x"},
		"flag provided but not defined": {"analyze", "--zzz"},
	}
	for want, a := range cases {
		code, _, errOut := run(a...)
		if code != 2 || !strings.Contains(strings.ToLower(errOut), strings.ToLower(want)) {
			t.Errorf("%v: %d %q", a, code, errOut)
		}
	}
	if code, _, _ := run("demo", "--zzz"); code != 2 {
		t.Fatal("demo con opción mala")
	}
}

func TestAnalyzeExitCodes(t *testing.T) {
	leaky := writeSnaps(t, true)
	code, out, _ := run("analyze", filepath.Join(leaky, "snap-*.txt"), "--interval", "10s")
	if code != 1 || !strings.Contains(out, "[FUGA] chan receive | example.com/svc.f | creada por main.main") || strings.Contains(out, "svc.g") {
		t.Fatalf("%d\n%s", code, out)
	}
	if !strings.Contains(out, "12 snapshots cada 10s, 3 firmas, 1 fugas") {
		t.Fatal(out)
	}
	code, out, _ = run("analyze", "--json", filepath.Join(writeSnaps(t, false), "snap-*.txt"))
	var v struct {
		Leaks    int `json:"leaks"`
		Findings []struct {
			Leak bool `json:"leak"`
		} `json:"findings"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &v) != nil || v.Leaks != 0 || len(v.Findings) != 3 {
		t.Fatalf("%d %s", code, out)
	}
	code, _, _ = run("analyze", "--naive", filepath.Join(leaky, "snap-*.txt"))
	if code != 1 {
		t.Fatal("el ingenuo también ve esta fuga")
	}
	code, _, errOut := run("analyze", filepath.Join(leaky, "snap-00.txt"))
	if code != 2 || !strings.Contains(errOut, "muy pocos snapshots") {
		t.Fatalf("%d %s", code, errOut)
	}
}

func TestWatch(t *testing.T) {
	var n atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("debug") != "2" {
			http.Error(w, "debug", http.StatusBadRequest)
			return
		}
		i := int(n.Add(1))
		_, _ = w.Write([]byte(profile(2*i, 4)))
	}))
	defer srv.Close()
	code, out, errOut := run("watch", srv.URL+"/debug/pprof/goroutine", "--samples", "10", "--interval", "1ms")
	if code != 1 || n.Load() != 10 || !strings.Contains(out, "[FUGA] chan receive") {
		t.Fatalf("%d %d %s %s", code, n.Load(), out, errOut)
	}
	code, _, errOut = run("watch", "http://127.0.0.1:1/debug/pprof/goroutine", "--samples", "2", "--interval", "0s")
	if code != 2 || errOut == "" {
		t.Fatal(code)
	}
}

func TestCollectAndSleep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Sleep(ctx, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Sleep(ctx, 0); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Sleep(context.Background(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
	norm := adapters.StackNormalizer{TopK: 6}
	snaps, err := Collect(context.Background(), adapters.NewSimSource(1, 9), norm, 0, 0, Sleep)
	if err != nil || len(snaps) != 9 {
		t.Fatal(len(snaps), err)
	}
	var waits []time.Duration
	fake := func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	snaps, err = Collect(context.Background(), adapters.NewSimSource(1, 9), norm, 4, 7*time.Second, fake)
	if err != nil || len(snaps) != 4 || len(waits) != 3 || waits[0] != 7*time.Second {
		t.Fatal(len(snaps), waits, err)
	}
	boom := errors.New("boom")
	failing := func(context.Context, time.Duration) error { return boom }
	if _, err := Collect(context.Background(), adapters.NewSimSource(1, 9), norm, 4, time.Second, failing); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestDemo(t *testing.T) {
	code, out, _ := run("demo", "--json")
	var v struct {
		Seed uint64 `json:"seed"`
		OK   bool   `json:"ok"`
		Real struct {
			Detected []string `json:"detected"`
			False    []string `json:"false_alerts"`
		} `json:"real"`
		Sim struct {
			Scenarios int `json:"scenarios"`
			Trend     struct {
				Detected    int `json:"detected"`
				FalseAlerts int `json:"false_alerts"`
			} `json:"trend"`
		} `json:"sim"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatal(err, out)
	}
	if code != 0 || v.Seed != 527 || !v.OK || len(v.Real.Detected) != 4 || v.Real.False == nil || len(v.Real.False) != 0 || v.Sim.Scenarios != 200 {
		t.Fatalf("%d %s", code, out)
	}
	code, out, _ = run("demo")
	if code != 0 || !strings.Contains(out, "fugas sembradas detectadas: 4 de 4") {
		t.Fatal(out)
	}
}
