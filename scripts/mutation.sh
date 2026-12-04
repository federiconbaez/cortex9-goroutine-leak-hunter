#!/usr/bin/env bash
# mutation.sh MIN_DOMAIN MIN_ADAPTERS: corre gremlins sobre el dominio y los
# adaptadores y falla si la eficacia (muertos / muertos + vivos) de cada
# paquete queda debajo de su mínimo.
set -euo pipefail
gremlins unleash --workers 2 --timeout-coefficient 60 -S lt --threshold-efficacy "$1" ./internal/domain
gremlins unleash --workers 2 --timeout-coefficient 60 -S lt --threshold-efficacy "$2" ./internal/adapters
