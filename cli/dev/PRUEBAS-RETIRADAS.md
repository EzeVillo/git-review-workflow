# Pruebas retiradas con `workspace` y las sesiones 0.10

El tramo que retiró `workspace` y `reviewstep` numérico sacó 130 pruebas de `tests/`. El texto original está en `da68d5e`.

## Restauradas (20)

Pasan sobre el formato actual. Diez sobre aceptar un `finish --workspace` con `clean --keep-fixes` volvieron tal cual. Las de `save`,
`continue`, `forget --saved` y `finish --resume` sin nada pendiente abrían una sesión 0.10 sólo como escenario y ahora usan `start --step`,
donde lo guardado es la rama `review-saved/<rama>` y no un ref por paso.

Una encontró un error del port: con una rama `review-saved`, `save` mostraba el `fatal` de Git en vez de
`cannot create review-saved/<rama>: branch review-saved already exists`.

## Sin equivalente: el estado ya no se puede producir

- Conflictos de un `finish` en el lugar y su `--resume`/`--abort` a mitad. Salían de reaplicar sobre el tip las ediciones guardadas
  por paso (`finish`, rama `legacy_step`). Una review actual edita el tip.
- Ediciones por paso: `banked` en `status`, `preview` de varios checkouts, solapamientos entre pasos, `refs/review-edits/<rama>/<n>`.
- El verbo `workspace` y `start/compare --workspace`: abrir, navegar, diffs, checkouts por paso.

## Pendientes: hay que decidirlas en la auditoría de casos raros

La regla puede seguir viva y hoy no la cubre ninguna prueba del formato actual.

- `submodules.bats` (22): archivos del PR dentro de un submódulo retenido. Cesión y devolución de archivos entre el padre y el hijo,
  índice del hijo, alias de mayúsculas y nombres cortos de Windows, escrituras por un descriptor abierto, hooks durante el cambio.
- `errors.bats`: `finish --abort` ante archivos ignorados, alias no ASCII y nombres cortos de Windows en `start`, `save` y `abort`.
- `workspace.bats` y `comments-finish-*.bats`: conflicto en `finish --workspace` con `--resume`, y la entrega de Shared en ese conflicto.
- `workspace.bats`: `finish --workspace` de una review normal, con y sin walkthrough, y su rechazo en una comparación de sólo lectura.
- `merge.bats`: `start --step` con `--from` y `--delta` cuando la base se fusionó en el PR.
