# cortex9-goroutine-leak-hunter

Detector de **fugas de goroutines** para procesos Go. Toma snapshots de
`/debug/pprof/goroutine`, agrupa las goroutines por *firma* y marca como fuga
solo las firmas que **crecen de forma sostenida**. Una ráfaga de carga, un pool
que se llena y se queda quieto o una rampa que después drena no son fugas y no
generan alertas.

```bash
go install github.com/federiconbaez/cortex9-goroutine-leak-hunter/cmd/cx9-goroutine-leak-hunter@latest

# 30 snapshots, uno cada 10 s, de un proceso con net/http/pprof
cx9-goroutine-leak-hunter watch http://localhost:6060/debug/pprof/goroutine --samples 30 --interval 10s

# snapshots guardados (uno por archivo, en orden; acepta debug=1 y debug=2)
cx9-goroutine-leak-hunter analyze snaps/*.txt --json
```

Códigos de salida: `0` sin fugas · `1` hay al menos una fuga · `2` error de uso, de red o de
lectura. Sirve directo como paso de CI o como chequeo después de un deploy.

## Ejemplo

`examples/snapshots/` tiene 12 perfiles `debug=2` de un servicio ficticio, generados por
`scripts/gen_examples.py`: `(*Client).watch` deja 2 goroutines bloqueadas por snapshot, `(*Server).handle`
tiene una ráfaga de 40 goroutines en los snapshots 3 a 5 y `(*Pool).worker` se llena hasta 8.

```text
$ cx9-goroutine-leak-hunter analyze examples/snapshots/*.txt --interval 30s
12 snapshots cada 30s, 4 firmas, 1 fugas (detector trend)

[FUGA] chan receive | example.com/shop/internal/client.(*Client).watch.funcN | creada por example.com/shop/internal/client.(*Client).Watch
       3 -> 25 goroutines (máx 25), +2.00 por snapshot (+4.0/min), p=8.3e-06
```

Con `--naive` (último snapshot ≥ 1,5 × el primero y al menos +5) el mismo ejemplo da 2 fugas:
también marca el pool que se llenó. `--json` lista todas las firmas con la razón del veredicto
(`sin tendencia significativa`, `pendiente menor que el mínimo`, `dejó de crecer en la segunda
mitad`, `el piso no subió`, `crece de forma sostenida`).

## Mecanismo

1. **Parser** de los dos formatos de texto de pprof: `debug=2` (un bloque por goroutine, con
   estado y `created by`) y `debug=1` (stacks agregados con cuenta, sin estado).
2. **Firma** de cada goroutine: `estado | frames de la aplicación | creada por`. Se quitan
   argumentos, offsets, ids, minutos de espera y numeración de closures (`func3` → `funcN`); se
   toman los primeros `K` frames que no son del runtime ni de la librería estándar (`--top-k`,
   6 por defecto). Dos goroutines bloqueadas en el mismo lugar caen en la misma firma.
3. **Serie** por firma: cuántas goroutines hay en cada snapshot (0 si no aparece).
4. **Prueba de crecimiento**. Una serie es fuga si se cumplen las cuatro condiciones:
   - Mann-Kendall con corrección por empates: p < α/m (Bonferroni sobre las `m` firmas;
     `--alpha`, 0,01 por defecto);
   - pendiente de Theil-Sen ≥ `--min-slope` goroutines por snapshot (0,1);
   - la segunda mitad sigue creciendo (Theil-Sen > 0);
   - el piso sube: el mínimo del último cuarto supera el máximo del primero.

   Las dos últimas condiciones son las que descartan el pool que se llena (crece y se aplana) y
   las ráfagas (vuelven a la base); Mann-Kendall y Theil-Sen son robustos al ruido y a picos.

## Puertos y adaptadores

```text
              ┌──────────────────────── internal/app ─────────────────────────┐
              │  Collect (snapshots) → BuildSeries → Detect → informe / demo  │
              └───────┬──────────────────────┬──────────────────────┬─────────┘
                      │                      │                      │
              ProfileSource             Normalizer              Detector
                      │                      │                      │
   HTTPSource · FileSource ·          StackNormalizer        TrendDetector ·
   InProcessSource · SimSource                               NaiveDetector
                      └──────────── internal/domain (puro) ─────────┘
            Record, Signature, Series, MannKendall, TheilSen, Detect
```

`internal/domain` no hace E/S ni importa red, archivos, reloj o runtime; `internal/ports` solo
conoce el dominio y los adaptadores no conocen la aplicación. Lo verifica `internal/archtest`
en cada `go test`.

## Demo

`make demo` corre `cx9-goroutine-leak-hunter demo` (semilla 527) y verifica el criterio de
aceptación con `scripts/check-demo.sh`. La demo tiene dos partes:

- **Runtime real:** un workload dentro del mismo proceso siembra 4 fugas (recepción de canal,
  envío de canal, `select` con un contexto que nadie cancela y un mutex que nadie suelta) junto
  con ráfagas, un pool que se llena, una rampa que drena y workers estables. Se toman 40
  snapshots reales con `runtime/pprof`.
- **Simulación:** 200 escenarios con verdad conocida (series estables, ráfagas, pools, rampas,
  periódicas y de 0 a 4 fugas de ritmo variable, con ruido), comparando el detector de
  tendencia con el ingenuo.

Salida medida:

```text
runtime real (semilla 527): 40 snapshots, 11 firmas
  fugas sembradas detectadas: 4 de 4 [leakyLock leakyReceive leakySelect leakySend]
  alertas falsas: 0 (detector ingenuo: 1)
simulación (semilla 527): 200 escenarios, 311 fugas, 1288 series que no son fuga
  tendencia detectadas 306/311 (98.4 %), falsas alertas 2/1288 (0.16 %) [pool que se llena: 2]
  ingenuo   detectadas 304/311 (97.7 %), falsas alertas 329/1288 (25.54 %) [periódica: 22, pool que se llena: 307]
aceptación (4 de 4 fugas reales y 0 alertas falsas): OK
```

La cantidad de firmas del runtime real depende de las goroutines propias del proceso (11 o 12
según la corrida); las fugas detectadas y las alertas falsas dieron lo mismo en 10 corridas
seguidas del binario.

## Números medidos

| Qué | Valor |
|---|---|
| Criterio del PLAN (4 de 4 fugas, sin alertas por ráfagas) | cumplido: 4/4, 0 alertas; 0 alertas por ráfagas también en la simulación |
| Simulación, detector de tendencia | 306/311 fugas (98,4 %), 2/1288 alertas falsas (0,16 %) |
| Simulación, detector ingenuo | 304/311 fugas (97,7 %), 329/1288 alertas falsas (25,54 %) |
| Tests | 32 funciones de test (dominio 12, adaptadores 11 con el fuzz, app 5, arquitectura 4), con `-race` |
| Cobertura de sentencias (`make cover`, `-coverpkg=./internal/...`) | 97,2 % |
| Fuzzing del parser (`make fuzz`, 30 s) | 1.453.887 ejecuciones en 30 s sin fallas en la última corrida local |
| Mutation testing (gremlins) | dominio: 108 muertos, 0 vivos, 3 timeouts → 100 % de eficacia (mínimo 100 %); adaptadores sin `sim.go`: 71 muertos, 0 vivos, 1 timeout → 100 % (mínimo 98 %); gremlins v0.5.1 con el coeficiente de timeout del CI (10) |

Sobre el mutation testing: `sim.go` (el generador de escenarios de la demo) queda fuera. Sus
mutantes cambian la forma exacta de las series, que los tests verifican por propiedades y no
valor por valor; incluido, quedaban 10 vivos (134 muertos, 93,06 %), y los que convierten un
`k++` de sus bucles en `k--` generan escenarios que crecen sin fin: en el runner de CI el
job terminó cortado. gremlins además informa 21 mutantes "no cubiertos" en el dominio: son condiciones de
`case` de `switch`, que el perfil de cobertura de Go no atribuye a ningún bloque; `go test
-cover` sí las cubre. gremlins 0.5 sale con código 0 aunque la eficacia quede debajo de
`--threshold-efficacy`, así que `scripts/mutation.sh` lee el resumen y falla por su cuenta. La
cantidad de timeouts varía entre corridas según la carga de la máquina.

## Límites

- Una fuga muy lenta queda debajo de `--min-slope`. De las 5 fugas que la simulación no
  detecta, 4 sumaron entre 3 y 5 goroutines en 40 snapshots (ritmo observado de 0,077 a 0,128
  por snapshot, Theil-Sen de 0,059 a 0,095) y la quinta no sumó ninguna en sus últimos 18
  snapshots, así que falla la condición de la segunda mitad.
- Las 2 alertas falsas de la simulación son pools que se llenaron en el primer tercio de la
  ventana y después oscilaron ±1: el piso del último cuarto supera el máximo del primero y el
  ruido deja una pendiente de 0,06 a 0,07 en la segunda mitad. Un pool que se llena al principio
  de la ventana se confunde con una fuga lenta; la salida es más ventana o un `--min-slope` mayor.
- Una carga que crece durante toda la ventana se ve igual que una fuga: la ventana tiene que ser
  más larga que el ciclo de carga.
- Una ráfaga que sigue abierta cuando termina la ventana es indistinguible de una fuga reciente.
- Dos sitios de fuga con la misma firma se suman en una sola serie.
- Los paquetes de la aplicación se reconocen porque su ruta empieza con un dominio
  (`github.com/…`) o son `main`; un módulo sin dominio (`module app`) se confunde con la
  librería estándar.
- En `debug=1` no viene el estado: goroutines del mismo sitio bloqueadas en operaciones
  distintas comparten firma. Con `watch` se pide `debug=2`.
- Perfiles binarios (`debug=0`, protobuf) no se leen.

## Desarrollo

```bash
make lint      # gofmt, go vet y golangci-lint (si está instalado)
make test      # go test -race
make cover     # cobertura con mínimo de 95 %
make fuzz      # fuzzing del parser, 30 s
make demo      # criterio de aceptación
make mutation  # gremlins: dominio 100 %, adaptadores 98 % (sin sim.go)
```

Ref: CX9-527
