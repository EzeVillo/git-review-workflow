#!/usr/bin/env bash
# El verbo `workspace open` se retiró. Este conteo ya no mide nada: el
# checkout que queda es `start --isolated`, cubierto por trace-isolated-count.sh.
# Uso histórico: trace-workspace-count.sh <bin-del-overlay> <dir-de-trabajo>
echo "workspace open se retiró; no se cuenta"
exit 0
