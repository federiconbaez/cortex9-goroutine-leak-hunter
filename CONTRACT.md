# CONTRACT — cortex9-goroutine-leak-hunter

Ref: CX9-527 · Go 1.25+ · binario `cx9-goroutine-leak-hunter`

## 1. Propósito

Encontrar **fugas de goroutines** en un proceso Go en producción: goroutines
que se quedan bloqueadas para siempre (en un canal sin receptor, en un `select`
con un contexto que nadie cancela o en un mutex que nadie suelta) y cuya
cantidad crece sin parar. Una ráfaga de carga, un pool que se llena y se
estabiliza o una rampa que después drena **no** son fugas y no tienen que
generar alertas.

## 2. Alcance

- Fuente: snapshots periódicos de `/debug/pprof/goroutine`, en formato
  `debug=2` (un bloque por goroutine) o `debug=1` (stacks agregados con
  cuenta). Se leen por HTTP, desde archivos guardados o del propio proceso.
- **Firma** de una goroutine: la operación en la que está bloqueada (el estado
  del encabezado en `debug=2`; `debug=1` no lo trae y solo se deduce si el
  perfil muestra la primitiva del runtime, si no queda `unknown`), los primeros `K`
  frames de la aplicación sin argumentos, offsets ni numeración de closures, y
  la función que la creó (`created by`). Los ids de goroutine y los minutos de
  espera no entran.
- **Serie** por firma: la cantidad de goroutines en cada snapshot (0 si no
  aparece).
- **Prueba de crecimiento** por serie, todas tienen que cumplirse:
  1. tendencia monótona: test de Mann-Kendall (con corrección por empates),
     p < α/m, con corrección de Bonferroni sobre las `m` series evaluadas
     (α = 0,01 por defecto);
  2. pendiente de Theil-Sen ≥ `min-slope` goroutines por snapshot (0,1 por
     defecto);
  3. sigue creciendo: pendiente de Theil-Sen de la segunda mitad > 0;
  4. el piso sube: el mínimo del último cuarto supera al máximo del primero.
- Salida humana o `--json`, con la firma, la cuenta inicial y final, la
  pendiente (por snapshot y por minuto) y el p-valor. Códigos de salida: 0 sin
  fugas, 1 hay al menos una fuga, 2 error de uso, de red o de lectura.

## 3. No-objetivos

- Fugas de memoria que no son goroutines.
- Explicar la causa o proponer el arreglo.
- Perfiles binarios (`debug=0`, protobuf).

## 4. Invariantes del sistema

- **I1 Firma estable:** dos goroutines bloqueadas en el mismo lugar tienen la
  misma firma aunque difieran el id, los argumentos, los offsets, los minutos
  de espera o el número de closure.
- **I2 Sin falsos positivos por forma:** una serie que vuelve a su nivel
  (ráfaga, rampa que drena) o que se estabiliza (pool que se llena) no es fuga.
- **I3 Monotonía:** si una serie es fuga, sumarle una constante o
  multiplicarla por un entero positivo no cambia el veredicto.
- **I4 Determinismo:** mismas series, mismo resultado (orden por firma).
- **I5 Parser total:** ningún texto hace entrar en pánico al parser.
- **I6 Dominio puro:** `internal/domain` no hace I/O ni importa red, archivos,
  reloj del sistema ni procesos; `internal/ports` solo importa el dominio. Lo
  verifica `internal/archtest`.

## 5. Errores

| Error | Cuándo | Qué hace quien llama |
|---|---|---|
| `ErrTooFewSamples` | menos de `min-samples` snapshots (8 por defecto) | tomar más muestras |
| `ErrBadParams` | α fuera de (0,1), `top-k` < 1, `samples` < 1, intervalo < 0 | corregir el argumento |
| error de fuente | HTTP no 200, red, archivo ilegible | revisar la URL o la ruta |

Un snapshot sin goroutines reconocibles no es un error: aporta ceros.

## 6. Puertos

| Puerto | Firma | Garantías | Adapters |
|---|---|---|---|
| `ProfileSource` | `Next(ctx) ([]domain.Record, error)` | un snapshot por llamada | `HTTPSource`, `FileSource`, `InProcessSource`, `SimSource` (escenarios con verdad conocida) |
| `Normalizer` | `Signature(domain.Record) string` | I1 | `StackNormalizer` |
| `Detector` | `Detect([]domain.Series) ([]domain.Finding, error)` | I2–I4 para el de tendencia | `TrendDetector` (la prueba de arriba), `NaiveDetector` (último > primero, línea de base) |

## 7. Criterios de aceptación

- [x] **A1** Demo con el runtime real (semilla 527): un workload en el mismo
  proceso siembra 4 fugas (recepción de canal, envío de canal, `select` con
  contexto sin cancelar, mutex sin soltar) junto con ráfagas, un pool que se
  llena, una rampa que drena y workers estables. Se toman 40 snapshots reales
  de `pprof` y se detectan **4 de 4 fugas con 0 alertas** — `make demo`.
- [x] **A2** Simulación de 200 escenarios (semilla 527) con verdad conocida:
  se informan la tasa de detección y las falsas alertas del detector de
  tendencia y del ingenuo.
- [x] **A3** I1–I4 como propiedades — `go test`.
- [x] **A4** I5 con fuzzing nativo de Go — `go test -fuzz`.
- [x] **A5** Dominio puro — `internal/archtest`.

## 8. Límites conocidos

- Una fuga muy lenta (menos de una goroutine cada 10 snapshots) necesita
  muchas muestras para ser significativa.
- Una carga que crece de forma sostenida durante toda la ventana se ve igual
  que una fuga: hace falta una ventana más larga que el ciclo de carga.
- Dos sitios de fuga con la misma firma se suman en una sola serie.
- Una ráfaga que sigue abierta cuando termina la ventana es indistinguible de
  una fuga reciente; los escenarios de prueba cierran sus ráfagas antes del
  último cuarto.
- Los paquetes de la aplicación se reconocen porque su ruta empieza con un
  dominio (`github.com/…`) o son `main`; un módulo local sin dominio
  (`module app`) se confunde con la librería estándar.
- En `debug=1` el estado no viene en el perfil: goroutines del mismo sitio
  bloqueadas en operaciones distintas comparten firma.
