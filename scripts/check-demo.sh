#!/usr/bin/env bash
# check-demo.sh BIN: corre la demo y verifica el criterio de aceptación del PLAN
# (4 de 4 fugas sembradas, sin alertas por ráfagas) más los umbrales de la
# simulación: al menos 95 % de fugas detectadas, ninguna alerta por ráfagas y
# a lo sumo 1 % de alertas falsas.
set -euo pipefail
bin="$1"
out="$(mktemp)"
trap 'rm -f "$out"' EXIT
"$bin" demo --json > "$out"
"$bin" demo
jq -e '
  .ok == true
  and (.real.detected | length) == 4
  and (.real.false_alerts | length) == 0
  and .sim.trend.detected * 100 >= .sim.leaks * 95
  and (.sim.trend.false_by_kind["ráfagas"] // 0) == 0
  and .sim.trend.false_alerts * 100 <= .sim.non_leaks
' "$out" > /dev/null || { echo "la demo no cumple el criterio"; jq . "$out"; exit 1; }
# Ejemplo del README: una sola fuga (Client.watch); ni la ráfaga ni el pool.
set +e
"$bin" analyze --json examples/snapshots/*.txt > "$out"; code=$?
set -e
[ "$code" -eq 1 ] || { echo "analyze del ejemplo devolvió $code"; exit 1; }
jq -e '.leaks == 1 and ([.findings[] | select(.leak) | .signature | test("Client\\)\\.watch")] == [true])' "$out" > /dev/null \
  || { echo "el ejemplo no marca solo la fuga sembrada"; jq . "$out"; exit 1; }
# Códigos de salida: 0 ayuda, 2 error de uso.
"$bin" --help > /dev/null
set +e
"$bin" nope 2> /dev/null; code=$?
set -e
[ "$code" -eq 2 ] || { echo "código de salida $code para un comando desconocido"; exit 1; }
echo "demo OK"
