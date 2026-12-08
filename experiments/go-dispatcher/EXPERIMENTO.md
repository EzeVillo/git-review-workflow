# Dispatcher en Go: experimento aislado

Prototipo de la opción de reescribir en Go los caminos más usados de la CLI. No
toca `bin/`, los clientes, el instalador ni la CLI instalada: `make-overlay.sh`
arma una copia de `bin/` fuera del checkout y sólo esa copia usa Go. No es una
dependencia del producto ni una decisión de adoptarlo.

Resultado del 07/12/2026 en Windows 11 (Git 2.52.0, mediana de 15–20 muestras):

| Llamada | Shell | Shell que pasa la llamada a Go | Go como `git-review` |
|---|---|---|---|
| `status --porcelain` (walk) | 1621 ms | 202 ms | **144 ms (−91 %)** |
| `status --porcelain` (whole) | 1263 ms | 202 ms | **146 ms (−88 %)** |
| `--expect-state <token> next/prev --porcelain` | 1630 ms | 209 ms | **153 ms (−91 %)** |
| `next/prev --porcelain` | 1535 ms | 210 ms | **156 ms (−90 %)** |
| `status --porcelain` (step) | 1725 ms | 215 ms | **158 ms (−91 %)** |
| `--expect-state <token> next/prev --porcelain` (step) | 1686 ms | 209 ms | **152 ms (−91 %)** |
| `next/prev` humano (step) | 1034 ms | 213 ms | **138 ms (−87 %)** |
| `list --porcelain` (verbo que sigue en shell) | 751 ms | 674 ms | **610 ms (−19 %)** |
| `save` | 5873 ms | 782 ms | **744 ms (−87 %)** |
| `--expect-state <token> save --porcelain` | 7067 ms | 894 ms | **867 ms (−88 %)** |
| `--expect-state <token> save --porcelain` (step) | 7224 ms | 889 ms | **843 ms (−88 %)** |

Las filas de step son de corridas del 08/12/2026 (`BENCH_ONLY=step`, 10 muestras;
next y prev alternados, 20). Las filas de `save` son de otras corridas del 07/12/2026 (10 muestras, guardando
y retomando la misma review). La de `save --porcelain` es con la respuesta en
Go; cuando la armaba el shell daba 1845 ms.

En todos los casos la salida es idéntica byte a byte. El cuello de botella en
Windows es crear procesos (MSYS emula `fork`): `git` cuesta 28 ms lanzado desde
Go y 57 ms desde sh con `$(...)`, y una subshell vacía 16 ms. Por eso Rust no
ganaría nada sobre Go. El prototipo sigue llamando al binario `git`; no usa
go-git, gitoxide ni libgit2.

## Qué cubre

- **Dispatcher.** Resuelve su directorio real (symlinks incluidos), valida el
  verbo y lo ejecuta directo con `GIT_REVIEW_LIBEXEC`. La ayuda, `--version`,
  los verbos inválidos y los otros usos de `--expect-state` los delega en el
  dispatcher en shell (`git-review.sh` o `git-review` al lado), que conserva sus
  mensajes. Sólo el dispatcher ya ahorra ~140 ms en cualquier verbo.
- **`status --porcelain`** en modos whole, walk y step con `reviewstep=tip`.
  Walk incluye la normalización de BOM/CRLF, las entradas numeradas y `?.`,
  el orden de `sort -k1,1n` con desempate por línea, los archivos sin entrada
  al final, `> key`, `--keys` y el borrador del revisor con su registro
  `draft`. Step emite el estado, una entrada por commit (`banked` 0, porque
  con `reviewstep=tip` el shell no mira el banco), asunto, autor y los
  archivos del commit bajo el cursor. El rango sale de un solo `git log`.
- **`next`/`prev`** en walk y en ese mismo step, con o sin `--porcelain` y
  con o sin `--expect-state <token>`. Escribe el cursor. En walk la respuesta
  agrega `why`/`why-line` y `navigation`/`notice`. En step sólo mueve
  `branch.<cur>.reviewreadstep`; la porcelain sale del estado nuevo y la
  salida humana lanza `git show` como el shell. Antes de escribir está armada
  la respuesta; si algo de eso falla, no escribió. El diffstat no se captura:
  `git show --stat` escribe directo en la salida heredada, porque en una
  terminal git usa su ancho y sus colores, y en un pipe 80 columnas sin color
  (la paridad compara siempre por pipes y no vería la diferencia).
- **Guard.** Lo calcula sin lanzar `git hash-object`: es el id de blob SHA-1 o
  SHA-256 de la misma carga útil que arma `review_guard_capture`. Después de
  mover el cursor actualiza el snapshot de config como `review_config_cursor`,
  así el guard de la respuesta es igual al de un `status` nuevo.
- **`save`** de una review whole, walk o step con `reviewstep=tip` que vuelve
  a una rama, con o sin `--porcelain` y `--expect-state <token>`, desde
  cualquier subdirectorio. En ese step el snapshot, el commit guardado y
  `reviewsavedlower` son los de whole. En la rama guardada quedan `reviewmode
  step` y la copia de `reviewstart`, `reviewcount`, `reviewstep` y
  `reviewreadstep`, en ese orden y en el mismo lugar de la secuencia. La nota
  humana dice `on step $readstep/$count`. `loadStep()` valida el rango antes
  del lock: si no lo cubre, no escribió. Incluye la custodia de comentarios
  (lock, candidato del manifest, metadata del destino, relectura en el borde
  de la publicación y vuelta atrás), el borrador del revisor (archivarlo,
  reemplazar uno huérfano) y los ignorados que no chocan con la rama de
  retorno. Sigue el orden de escrituras del shell y, ante un error, deshace lo
  mismo que su `trap`.
- **Respuesta de `save --porcelain`** (`review_saved_state`, `reply.go`): la
  lista de reviews (guardadas, activas que quedaron, `finish`, `review-fixes` y
  `continue-guard`) y la config (base, remoto, remotos, candidatos, guías y el
  walkthrough ausente), con 3 procesos `git` en lugar de 14. La arma en un
  buffer y sólo la escribe si la completó; si no, la pide al shell. Como es de
  sólo lectura y llega después de guardar, volver al shell es siempre seguro
  (en el log, `go+reply-shell:`). Le quedan al shell el walkthrough del autor,
  los borradores sueltos, una base de fixes que no es una rama local, una guía
  con bytes no ASCII y cualquier error de lectura.

## Compatibilidad y fallos

Ante cualquier caso que no cubre, Go **no escribe nada** y ejecuta el verbo en
shell, que da su propio diagnóstico. En step, `status`, `next`/`prev` y `save`
vuelven al shell, sin haber escrito: `reviewstep` distinto de `tip` (el
checkout materializado, con bancos), metadatos o cursor ilegibles o fuera de
rango, un cursor cuyo valor decimal y octal no coinciden (`010`, `08`; `test`
es decimal y `$(( ))` es octal), un rango vacío o con forma inesperada, un
cierre pendiente y lo que walk ya delega. También vuelven: un borrador legacy
guardado como carpeta, un checkout aislado (`review-checkout-origin`), un
cursor o metadatos de walk
fuera de rango (la recuperación del shell puede escribir), un guard que no
coincide, un cierre pendiente o trabado, `-h` y los argumentos inválidos. En
`save`, además: un workspace administrado, un retorno a un commit (HEAD
separado o legacy), una rama de retorno abierta en otro worktree, la rama
guardada ya existente, submódulos o repos anidados, refs de reemplazo o
grafts, un ignorado que chocaría con el destino, un borrador reclamado por
otra review pausada, rutas con comillas o `~N` en Windows y las variables
`GIT_DIR` y afines. `GIT_REVIEW_GO_LOG=<archivo>` registra por qué volvió en
cada llamada.

Una vez escrito el cursor, un error ya no puede volver al shell, porque lo
movería dos veces: termina con error. Antes de escribir comprueba todo lo que
la respuesta necesita, así ese caso queda prácticamente inalcanzable. `save`
sigue la misma regla desde que toma el lock de comentarios: después, un error
imprime el mensaje del shell, deshace la custodia, suelta el lock y sale con el
mismo código (en el log, `go-error:`). La única excepción es una metadata de la
review que cambió con el lock tomado sin tocar la custodia: Go borra su
candidato, suelta el lock y le pasa el verbo al shell, que todavía no escribió.

**Trampa de Windows:** Git for Windows le pasa a un script su `$0` con barras
invertidas, así que un gancho que corta `${0%/*}` no encuentra su directorio.
`stub-hook.sh` acepta los dos separadores.

## Validación

- `parity-status.sh`: 19 escenarios de `status --porcelain`. Los de step cubren
  el principio, el medio y el final del rango, un subdirectorio, un cursor
  fuera de rango, `reviewstep` numérico y `compare --step`.
- `parity-nav.sh`: 43 casos de `next`/`prev`. Los de step cubren `--porcelain`,
  `--expect-state` válido y distinto, los dos extremos y el medio, la salida
  humana, un subdirectorio y un fallback. Compara stdout, stderr, el código
  de salida y el `.git/config` que queda, contra el shell.
- `parity-save.sh`: 47 casos de `save` (16 de la respuesta porcelain). Los de
  step cubren la salida humana, `--porcelain`, `--expect-state`, el cursor al
  principio y en el medio de un rango de tres commits, un subdirectorio, un
  comentario local y `reviewstep` numérico, que sigue en el shell. Compara,
  además, HEAD, refs, índice, status, el contenido del árbol de trabajo, los
  comentarios y borradores del gitdir y los restos temporales. Fija las fechas
  de git para que los commits del shell y de Go tengan el mismo id.
- `race-save.sh`: 7 carreras de custodia de `save` (otro dueño, el destino
  reclamado, otra sesión, el manifest cambiado, una escritura de config que
  falla, una lectura que falla y otra metadata cambiada), inyectadas por un
  `git` falso con el candidato ya escrito.

`parity-status.sh`, `parity-nav.sh` y `parity-save.sh` comparan contra el
shell; `race-save.sh` corre sólo en Linux, porque en Windows Go no puede
lanzar un `git` falso escrito en sh. La corrida del 08/12/2026 dio 0 fallas:
status y nav en Linux, save en Windows y en Linux, race en Linux. Con
`reviewstep=tip`, `save` lo resuelve Go; con `reviewstep` numérico vuelve al
shell (`reviewstep distinto de tip`).

En step, con `reviewstep=tip` y un rango de dos commits, medido en Linux
invocando el stub directo (un `git review` esconde las llamadas internas
porque git antepone su exec-path al `PATH`):

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `status --porcelain` | 12 | 4 |
| `next --porcelain` (mueve) | 12 | 5 |
| `next` humano (mueve) | 10 | 6 |
| `prev` humano (mueve) | 10 | 6 |

Go junta hash, abreviatura, autor y asunto en un `git log`. El guard no lanza
`hash-object`. La salida humana suma `git show --stat` y el mensaje; la
abreviatura y el autor salen del log.

Con `run-bats.sh` toda la suite pasa por el dispatcher en Go. La corrida del
08/12/2026 dio 1799/1820 (código 1). En el log: 454 `go` y 38
`fallback: reviewstep distinto de tip` (el checkout materializado). `save`,
`status` y `next`/`prev` con `reviewstep=tip` ya no están en el fallback;
`fallback: modo step` no aparece. También hay 5 `fallback: faltan metadatos
de step`. Fallan, y es lo esperado:

- 3 de empaquetado (`dispatcher-only.bats` y `web-install.bats`), porque hay
  un binario extra en `bin/`;
- 2 que cuentan procesos de la navegación (`navigation-state.bats`, «reads …
  only once», y `navigation-why.bats`, «inline prose adds no parser»). Exigen
  exactamente un `symbolic-ref` y un `awk -v mode=fields`, y Go no lanza
  ninguno. Con 0 pasan, y el resto de sus conteos (un `config --null`, un
  `show` del walkthrough, un `diff`) se cumple. En una migración, esos tests
  deberían exigir «a lo sumo uno».
- 10 de la custodia de `save` (`comments-transfer-race.bats`, seis, y
  `close-performance.bats`, cuatro). Inyectan la falla desde un `awk` o un
  `mv` falsos, o en la 3.ª o 5.ª lectura de config, y Go no usa `awk` ni `mv`
  y lee la config dos veces: la falla nunca llega. `race-save.sh` repite esas
  carreras en el punto equivalente de Go y da el resultado del shell. El de
  la escritura de config que falla pasa entero salvo la marca que deja el
  `awk` falso; el del `mv` que falla no tiene equivalente sin inyectar en el
  propio binario. Uno de los cuatro cuenta seis lecturas de config, y Go hace
  dos.
- 4 de `packaging.bats` (el modo 100755 del índice y que `bin/` no esté
  vacío). `run-bats.sh` sustituye el `.git` de un worktree enlazado por un
  repo vacío, así que `git ls-files` no ve el índice. No las introduce el
  dispatcher.
- 2 de workflows (`release-clients.bats`, el `ovsx` pineado, y
  `release-tui.bats`, los tres jobs). Miran el texto de los YAML; este
  cambio no los toca.

Ningún conteo de procesos de step falló. `performance.bats` («finish does not
create a process per ignored directory») pasó en esta corrida; a veces falla
por carga y no es un conteo de step.

## Qué falta para una migración real

- **Verbos grandes:** `start`, `continue` y `finish`, y los casos de `save`
  que hoy vuelven al shell (step con `reviewstep` numérico, workspaces,
  retorno a un commit).
- **Lo que la respuesta de `save --porcelain` deja en el shell:** el walkthrough
  del autor y los borradores sueltos.
- **Step que no es `reviewstep=tip`:** el checkout materializado y su banco
  de ediciones. `status`, `next`/`prev` y `save` de ese caso siguen en el shell.
- **Distribución:** un binario por plataforma, con firma, en npm, Homebrew y el
  instalador web.
- **Tests:** `dispatcher.bats` copia sólo el dispatcher en shell, así que no
  prueba el de Go.

## Reproducir

Requiere Go 1.22 o posterior, Docker con la imagen de `tests/Dockerfile` y, en
Windows, Git Bash.

```sh
experiments/go-dispatcher/build.sh                    # build/ (Linux y Windows)
experiments/go-dispatcher/run-bats.sh                 # toda la suite, en Docker
experiments/go-dispatcher/make-overlay.sh stub experiments/go-dispatcher/build/git-review-go.exe /tmp/gr-stub
experiments/go-dispatcher/parity-status.sh /tmp/gr-stub /tmp/gr-parity
experiments/go-dispatcher/parity-nav.sh /tmp/gr-stub /tmp/gr-nav
experiments/go-dispatcher/parity-save.sh /tmp/gr-stub /tmp/gr-save   # en Docker: apk add findutils
experiments/go-dispatcher/race-save.sh /tmp/gr-stub /tmp/gr-race
experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench   # tiempos de las tres variantes
```

En Linux, usar `build/git-review-go-linux-amd64` en lugar del `.exe`.
