package app

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"
)

// Workload genera goroutines reales en este proceso: 4 fugas sembradas y
// cargas que no son fugas (ráfagas, un pool que se llena, una rampa que drena
// y workers estables). Close libera todo.
type Workload struct {
	rng     *rand.Rand
	ticks   int
	rates   [4]float64
	recv    []chan int
	send    []chan int
	cancels []context.CancelFunc
	held    sync.Mutex
	unlocks int                   // goroutines que pasaron el mutex al cerrar (protegido por held)
	bursts  map[int]chan struct{} // tick de cierre -> canal de la ráfaga
	jobs    chan int
	pool    int
	ramp    chan struct{}
	ramped  int
	stop    chan struct{}
	wg      sync.WaitGroup
}

// NewWorkload prepara un workload de `ticks` pasos con la semilla dada.
func NewWorkload(seed uint64, ticks int) *Workload {
	r := rand.New(rand.NewPCG(seed, 27))
	w := &Workload{rng: r, ticks: ticks, bursts: map[int]chan struct{}{},
		jobs: make(chan int), ramp: make(chan struct{}, 1024), stop: make(chan struct{})}
	for i := range w.rates {
		w.rates[i] = 0.5 + 0.5*r.Float64()
	}
	w.held.Lock()
	for i := 0; i < 5; i++ {
		w.wg.Add(1)
		go w.steady()
	}
	return w
}

func (w *Workload) steady() {
	defer w.wg.Done()
	for {
		select {
		case <-w.stop:
			return
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// Fugas: cada una se bloquea en una primitiva distinta y nadie la despierta
// hasta Close.
func (w *Workload) leakyReceive(ch chan int) { defer w.wg.Done(); <-ch }
func (w *Workload) leakySend(ch chan int)    { defer w.wg.Done(); ch <- 1 }
func (w *Workload) leakySelect(ctx context.Context, never chan int) {
	defer w.wg.Done()
	select {
	case <-ctx.Done():
	case <-never:
	}
}
func (w *Workload) leakyLock() {
	defer w.wg.Done()
	w.held.Lock()
	w.unlocks++
	w.held.Unlock()
}

// Cargas que no son fugas.
func (w *Workload) burstWorker(done chan struct{}) { defer w.wg.Done(); <-done }
func (w *Workload) poolWorker() {
	defer w.wg.Done()
	for range w.jobs {
	}
}
func (w *Workload) rampWorker() { defer w.wg.Done(); <-w.ramp }

// Tick avanza un paso: siembra fugas según su ritmo y mueve las cargas.
func (w *Workload) Tick(i int) {
	if w.rng.Float64() < w.rates[0] {
		ch := make(chan int)
		w.recv = append(w.recv, ch)
		w.wg.Add(1)
		go w.leakyReceive(ch)
	}
	if w.rng.Float64() < w.rates[1] {
		ch := make(chan int)
		w.send = append(w.send, ch)
		w.wg.Add(1)
		go w.leakySend(ch)
	}
	if w.rng.Float64() < w.rates[2] {
		ctx, cancel := context.WithCancel(context.Background())
		w.cancels = append(w.cancels, cancel)
		w.wg.Add(1)
		go w.leakySelect(ctx, make(chan int))
	}
	if w.rng.Float64() < w.rates[3] {
		w.wg.Add(1)
		go w.leakyLock()
	}
	// Ráfagas: empiezan antes del último cuarto y duran 2 a 4 pasos.
	if done, ok := w.bursts[i]; ok {
		close(done)
		delete(w.bursts, i)
	}
	if i < w.ticks*3/4-4 && w.rng.Float64() < 0.15 {
		done := make(chan struct{})
		end := i + 2 + w.rng.IntN(3)
		if prev, ok := w.bursts[end]; ok {
			close(prev)
		}
		w.bursts[end] = done
		for k := 0; k < 50+w.rng.IntN(150); k++ {
			w.wg.Add(1)
			go w.burstWorker(done)
		}
	}
	// Pool: +2 workers por paso hasta 20.
	for k := 0; k < 2 && w.pool < 20; k++ {
		w.pool++
		w.wg.Add(1)
		go w.poolWorker()
	}
	// Rampa: sube 3 por paso hasta el 40 % de la ventana y drena 6 por paso
	// desde el 50 %.
	switch {
	case i < w.ticks*2/5:
		for k := 0; k < 3; k++ {
			w.ramped++
			w.wg.Add(1)
			go w.rampWorker()
		}
	case i >= w.ticks/2:
		for k := 0; k < 6 && w.ramped > 0; k++ {
			w.ramped--
			w.ramp <- struct{}{}
		}
	}
}

// Close libera todas las goroutines y espera que terminen.
func (w *Workload) Close() {
	for _, ch := range w.recv {
		close(ch)
	}
	for _, ch := range w.send {
		<-ch
	}
	for _, c := range w.cancels {
		c()
	}
	w.held.Unlock()
	for _, done := range w.bursts {
		close(done)
	}
	close(w.jobs)
	for ; w.ramped > 0; w.ramped-- {
		w.ramp <- struct{}{}
	}
	close(w.stop)
	w.wg.Wait()
}
