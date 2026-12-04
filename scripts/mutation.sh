#!/usr/bin/env bash
# mutation.sh MIN_DOMAIN MIN_ADAPTERS: corre gremlins sobre el dominio y los
# adaptadores y falla si la eficacia (muertos / muertos + vivos) de cada
# paquete queda debajo de su mínimo. Cada paquete tiene un tope de 15
# minutos para que un cuelgue se vea en el log en lugar de cortar el job.
set -euo pipefail
timeout 15m gremlins unleash --workers 2 --timeout-coefficient 10 --threshold-efficacy "$1" ./internal/domain
timeout 15m gremlins unleash --workers 2 --timeout-coefficient 10 --threshold-efficacy "$2" --exclude-files "sim\.go$" ./internal/adapters
