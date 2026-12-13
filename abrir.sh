#!/usr/bin/env bash
# Sobe o IFV Search em segundo plano e abre no navegador.
# Pra desligar: kill $(cat webdata/ifv-search.pid)
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p webdata
export DISABLE_TELEMETRY=1
nohup ./ifv-search -web -addr :8080 -data-folder webdata > webdata/ifv-search.log 2>&1 &
echo $! > webdata/ifv-search.pid
sleep 2
if command -v xdg-open >/dev/null; then xdg-open http://localhost:8080
elif command -v open >/dev/null; then open http://localhost:8080
fi
