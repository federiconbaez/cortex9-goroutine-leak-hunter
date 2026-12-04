// Command cx9-goroutine-leak-hunter detecta fugas de goroutines a partir de
// snapshots de /debug/pprof/goroutine.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/federiconbaez/cortex9-goroutine-leak-hunter/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := app.Main(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
