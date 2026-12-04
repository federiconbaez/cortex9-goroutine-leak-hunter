#!/usr/bin/env bash
# mutation.sh MIN_DOMAIN MIN_ADAPTERS: corre gremlins sobre el dominio y los
# adaptadores (sin sim.go, el generador de escenarios de la demo) y falla si
# la eficacia (muertos / muertos + vivos) queda debajo del mínimo. Cada
# paquete tiene un tope de 15 minutos para que un cuelgue se vea en el log.
# El umbral se verifica acá leyendo el resumen: gremlins 0.5 sale con 0
# aunque la eficacia quede debajo de --threshold-efficacy.
set -euo pipefail

run() {
	local min="$1"
	shift
	local out
	out="$(mktemp)"
	timeout 15m gremlins unleash --workers 2 --timeout-coefficient 10 "$@" | tee "$out"
	local eff
	eff="$(awk '/Test efficacy:/ {sub("%", "", $3); print $3}' "$out")"
	rm -f "$out"
	if [ -z "$eff" ]; then
		echo "mutación: gremlins no informó la eficacia" >&2
		exit 1
	fi
	if ! awk -v e="$eff" -v m="$min" 'BEGIN { exit !(e >= m) }'; then
		echo "mutación: eficacia $eff% debajo del mínimo $min% ($*)" >&2
		exit 1
	fi
	echo "mutación: eficacia $eff% (mínimo $min%)"
}

run "$1" ./internal/domain
run "$2" --exclude-files "sim\.go$" ./internal/adapters
