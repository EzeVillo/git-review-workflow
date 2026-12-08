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
| `list --porcelain` | 750 ms | 178 ms | **122 ms (−84 %)** |
| `config --porcelain` | 751 ms | 178 ms | **123 ms (−84 %)** |
| `comments paths --porcelain` | 720 ms | 158 ms | **100 ms (−86 %)** |
| `comments status --porcelain` | 1110 ms | 249 ms | **188 ms (−83 %)** |
| `save` | 5873 ms | 782 ms | **744 ms (−87 %)** |
| `--expect-state <token> save --porcelain` | 7067 ms | 894 ms | **867 ms (−88 %)** |
| `--expect-state <token> save --porcelain` (step) | 7224 ms | 889 ms | **843 ms (−88 %)** |
| `continue` | 7080 ms | 992 ms | **937 ms (−87 %)** |
| `--expect-state <token> continue --porcelain` | 7585 ms | 1035 ms | **981 ms (−87 %)** |

Las filas de step son de corridas del 08/12/2026 (`BENCH_ONLY=step`, 10 muestras;
next y prev alternados, 20). Las cuatro lecturas del panel son de una corrida del 08/12/2026 (`BENCH_ONLY=panel`, 15 muestras, review walk recién abierta). Las filas de `continue` son de una corrida del 08/12/2026 (`BENCH_ONLY=continue`, 10 muestras, retomando la review walk que se guarda sin medir entre muestra y muestra). Las filas de `save` son de otras corridas del 07/12/2026 (10 muestras, guardando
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
- **`continue`** de una review whole, walk o step con `reviewstep=tip`
  (`legacy_step=0`), en el lugar: `reviewworkspacepath` vacío y sin
  `GIT_REVIEW_MANAGED_CHECKOUT`. Acepta `continue [--porcelain] [<rama>]`,
  con o sin `--expect-state <token>`. El token es
  `review_continue_guard_capture` (la línea `continue-guard` de
  `list --porcelain`), distinto del guard de `status`. Reabre `review/<src>`
  en el tip, repone las ediciones (`review_restore_edits`), hace
  `reset --soft` al `reviewsavedlower`, copia la metadata en el orden del
  shell, restaura el borrador del revisor con `noclobber` y borra la rama
  guardada. La custodia de comentarios es la de `save` en sentido inverso: la
  sesión sale de `review-saved/<src>` y entra en `review/<src>`. La respuesta
  humana es `resumed review of …`; en step, `git show --stat` escribe directo
  a la salida heredada entre esa línea y la cabecera; en walk,
  `show_walk_entry` se arma después de reponer el borrador. La porcelain es
  `review_continued_state`: el render de `status` que ya está en Go, entre
  `continue-state 1` y `continue-state complete`. Si ese render falla, lo pide
  al shell y sigue saliendo 0 (`go+reply-shell:`).
- **Lecturas del panel** (`list --porcelain`, `config --porcelain` sin rama ni
  opciones, `comments paths --porcelain` y `comments status --porcelain`).
  Son de sólo lectura: la salida se arma en un buffer y, si algo no está
  cubierto, no se escribió nada y corre el verbo en shell. `list` y `config`
  reutilizan el informe de la respuesta de `save` (`listBody`, `configBody`).
  Fuera de `save` puede haber una review activa, y `config` sí informa el
  walkthrough del autor (en `save` ese caso sigue en el shell, `go+reply-shell:`).
  El nombre de cada review es `%(refname:short)`: si un tag choca, Git
  antepone `heads/`.
  `comments paths` exige una review activa; sin sesión emite las filas
  `legacy`. `comments status` acepta `--all` y un `--context <id>` distinto
  del actual. El guard y el contorno de los documentos no lanzan `git
  hash-object`. Una forma de argumentos que no entra a Go deja el log vacío.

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
`continue` usa esa misma custodia y la misma excepción. Su trap, si el checkout
ya se abrió, avisa `resuming <src> stopped after checkout`; un fallo de
`switch`, de reponer las ediciones o del `reset` llama antes a
`review_cancel_open`.

En `continue`, antes de cualquier escritura, vuelven al shell: step con
`reviewstep` numérico (el checkout materializado y sus bancos), un workspace
administrado, un HEAD separado, un tip o un `reviewsavedlower` que no resuelve,
un modo que no es whole, walk ni step, cero o varias reviews guardadas cuando
no se nombra una, un nombre desconocido o con comodines, `review/<src>` ya
activa, un conflicto de ranura entre nombres, una sesión de comentarios
ausente o inválida, un checkout aislado, un borrador legacy en carpeta o uno
que chocaría con el vivo, submódulos, repos anidados, refs de reemplazo,
grafts, `core.useReplaceRefs=false`, un ignorado que el checkout del tip
pisaría, rutas con comillas o `~N` en Windows y las variables `GIT_DIR` y
afines. `-h`, `--` y una opción desconocida no entran a Go.

En las lecturas del panel, una forma que no se reconoce no entra a Go (el log
queda vacío): `list` humano, `config` con `--local`, `--offline`, `--delta`,
`--compare`, `--deltas-only`, `--from-draft`, una rama, una escritura o
`--unset`, y `comments` sin `--porcelain`, con flags repetidos, con `--all` y
`--context` juntos o con un `--context` que no es un token. Si entra y no lo
cubre, vuelve al shell: `comments paths` sin review activa, un checkout
aislado, borradores sueltos, una guía con sólo bytes altos, una base de fixes
que no es una rama local, una sesión de comentarios ajena o con un documento
huérfano, un marcador portable fuera de la review, una entrega shared del
repositorio, contextos cuya continuidad hay que resolver por merge-base, un
cursor de step como `000`, una review con `reviewworkspacefinish`, y un
`--context` que no tiene documentos.

**Trampa de Windows:** Git for Windows le pasa a un script su `$0` con barras
invertidas, así que un gancho que corta `${0%/*}` no encuentra su directorio.
`stub-hook.sh` acepta los dos separadores.

**Trampa de Windows (argumentos):** un programa MSYS como `sh` lanzado por uno
que no es MSYS (Go) expande llaves y comodines en los argumentos sin comillas
(`origin/x@{0}` llegaba como `origin/x@0`, `*` como la lista de archivos) y no
entiende el `\"` suelto con el que Go escapa una comilla, así que partía ese
argumento. `git.exe` no tiene el problema porque cita para MSYS. `shellCmd`
(`exec_windows.go`) arma la línea de comandos con cada argumento entre comillas
dobles. Lo encontró la corrida local de un shard de Bats de Windows (8 fallas
de `errors.bats` con selectores de reflog y `@{upstream}`); `parity-panel.sh`
tiene tres casos que fallan con el binario anterior.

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
- `parity-continue.sh`: 20 casos de `continue`. Whole, walk y step con
  `reviewstep=tip` (el cursor en el medio de tres commits), cada uno humano,
  `--porcelain` y `--expect-state TOKEN continue --porcelain`; ediciones
  staged, unstaged y archivos nuevos; un comentario local; un borrador
  archivado; desde un subdirectorio; `continue <rama>` con dos reviews
  guardadas; y los fallbacks de token distinto, step numérico, ninguna review
  guardada, una review ya activa y un borrador que chocaría. Compara lo mismo
  que `parity-save.sh`.
- `race-continue.sh`: las mismas 7 carreras, sobre una review ya guardada. La
  falla entra en el segundo `config --null`, que es la relectura de custodia.
  Para que la escritura del destino ocurra, el caso vacía antes las tres
  claves de comentarios que `save` deja en `review/<src>`.
- `parity-panel.sh`: las cuatro lecturas del panel. Sin reviews; review activa
  whole, walk, step y compare; reviews guardadas con y sin borrador;
  `review-fixes` y un `finish` pendiente; remotos con ramas; guías y
  walkthrough del autor presentes y ausentes; borradores sueltos; sesión de
  comentarios con local y shared, vacía, mal formada y con metadata; varios
  contextos, `--all` y `--context` válido e inválido; sesión legacy sin las
  tres claves; un tag que choca con `review-saved/*`; desde un subdirectorio;
  y las formas que quedan en el shell.
  Compara stdout, stderr, el código y el prefijo del log. Como son lecturas,
  `status --porcelain=v1 -uall`, HEAD y `git config --local --list` tienen que
  quedar iguales. Una escritura (`config <clave> <valor>`, `--unset`) se corre
  en una copia del repo.

`parity-status.sh`, `parity-nav.sh`, `parity-save.sh`, `parity-continue.sh` y
`parity-panel.sh` comparan contra el shell. `race-save.sh` y `race-continue.sh`
corren sólo en Linux, porque en Windows Go no puede lanzar un `git` falso
escrito en sh. La corrida del 08/12/2026 dio 0 fallas: status, nav, save y
continue en Linux y en Windows (Git Bash); las dos carreras en Linux. Con
`reviewstep=tip`, `save` y `continue` los resuelve Go; con `reviewstep`
numérico vuelven al shell (`reviewstep distinto de tip`). El mismo día,
`parity-panel.sh` dio 0 fallas en Windows y en Linux, incluido un tag que
choca con `review-saved/*`. status, nav, save, continue y las dos carreras se
volvieron a correr en Linux sobre ese binario, también en 0.

Un `continue` walk humano (una edición, un archivo nuevo y uno sin trackear),
medido en Linux con un `git` que anota cada llamada (`trace-continue-count.sh`,
el mismo método que `trace-save.sh`): 68 procesos en el shell y 35 en Go. El
camino humano hace dos lecturas `config --null` antes de la respuesta; la
porcelain suma la de `openReview`.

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

En una review walk recién abierta (el repo de `parity-status.sh`, `start
--offline`), el mismo método, invocando el stub directo:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `list --porcelain` | 8 | 3 |
| `config --porcelain` | 8 | 3 |
| `comments paths --porcelain` | 6 | 2 |
| `comments status --porcelain` | 12 | 6 |

`list` y `config` hacen una lectura de config, un `rev-parse` con cinco datos
y un `for-each-ref`. En esa medición el sidecar no tenía `tip`, así que
ninguno de los dos lanzó `diff`. `comments paths` no lanza el `hash-object`
del guard. `comments status` suma el `rev-parse --verify` de la base, el
`merge-base` y los dos `git show` del marcador, porque el contexto todavía
está vacío. Una fixes no vacía suma `for-each-ref --merged` en `list`. Un
tip en el sidecar suma `diff --quiet` y, si quedó stale, `merge-base
--is-ancestor`. Esos dos extras no están en la tabla.

Con `run-bats.sh` toda la suite pasa por el dispatcher en Go. La corrida del
08/12/2026, ya con `continue`, dio 1794/1820 (código 1). En el log: 537 `go`,
59 `fallback: reviewstep distinto de tip` y 6 `fallback: faltan metadatos de
step`. `save`, `status`, `next`/`prev` y `continue` con `reviewstep=tip` ya no
están en el fallback; `fallback: modo step` no aparece. Otra corrida del mismo
día, ya con las lecturas del panel, dio 1794/1820 otra vez (código 1): las 25
de abajo más `performance.bats` línea 180 («finish does not create a process
per ignored directory», 720 procesos con 20 ignorados y 1494 con 420). En el
log: 1238 `go`. Ningún conteo de `list`, `config` ni `comments paths`/`status`
falló. Fallan, y es lo esperado:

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
- 4 de `continue`, del mismo tipo. Tres de `close-performance.bats`
  (`check_continue_batches`, whole, step y walk) retoman bien: salen 0, dejan
  `review/<src>` y borran la guardada. Fallan el conteo de `config --null`
  (el shell hace 5, y 6 en walk porque vuelve a leer antes de informar; el
  camino humano de Go hace 2). Una de `comments-transfer-race.bats` («continue
  rechecks saved custody after preparing its transfer manifest») inyecta el
  cambio de dueño desde un `awk` falso que busca `COMMENTS_CUSTODIAN`. Go no
  llama a `awk`, la inyección no dispara y `continue` termina. `race-continue.sh`
  la pone en el segundo `config --null` y da el resultado del shell (rc 1,
  `comments session belongs to another gitdir`, candidato conservado, custodio
  `review-saved/<src>`, sin `review/<src>`). Las dos que inyectan con el `git`
  falso en esa segunda lectura («rereads saved ownership» y «failed post-lock
  metadata snapshot») pasan.
- 4 de `packaging.bats` (el modo 100755 del índice y que `bin/` no esté
  vacío). `run-bats.sh` sustituye el `.git` de un worktree enlazado por un
  repo vacío, así que `git ls-files` no ve el índice. No las introduce el
  dispatcher.
- 2 de workflows (`release-clients.bats`, el `ovsx` pineado, y
  `release-tui.bats`, los tres jobs). Miran el texto de los YAML; este
  cambio no los toca.

Ningún conteo de procesos de step falló. `performance.bats` («finish does not
create a process per ignored directory») falló en esta corrida; a veces lo
hace por carga y no es un conteo de step.

## Qué falta para una migración real

- **Verbos grandes:** `start` y `finish`, y los casos de `save` y `continue`
  que hoy vuelven al shell (step con `reviewstep` numérico, workspaces,
  retorno a un commit).
- **Lo que la respuesta de `save --porcelain` deja en el shell:** el walkthrough
  del autor y los borradores sueltos. `config --porcelain` suelto sí informa
  el walkthrough; los borradores sueltos siguen en el shell también ahí.
- **Lecturas del panel que no entran a Go:** el `list` humano, `config` con
  opciones o una rama, y las formas de `comments` que no son las porcelain de
  arriba. `comments status` con identidad ambigua y candidatos (hay manifests
  de contexto que resolver) también vuelve al shell.
- **Step que no es `reviewstep=tip`:** el checkout materializado y su banco
  de ediciones. `status`, `next`/`prev`, `save` y `continue` de ese caso
  siguen en el shell.
- **Distribución:** un binario por plataforma, con firma, en npm, Homebrew y el
  instalador web.
- **Tests:** `dispatcher.bats` copia sólo el dispatcher en shell, así que no
  prueba el de Go. Las pruebas que inyectan fallas con un `git` falso escrito
  en sh no alcanzan a Go en Windows (no puede lanzarlo): habría que inyectar de
  otra forma o correrlas sólo en Linux y macOS.
- **CI:** el shard 20 de 64 de Windows (`errors.bats`, `save.bats` y otros),
  corrido en esta máquina con `scripts/ci-bats.sh` el 08/12/2026, tardó 3216 s
  con el shell y 2996 s con Go (−7 %). Casi todo el tiempo del shard es el
  armado de cada prueba (repos, `start`, `walkthrough`, `git` desde el test) y
  verbos que siguen en shell, no los verbos ya portados. Para que el CI baje de
  verdad hay que portar `start`, `finish` y `walkthrough`, o achicar el armado.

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
experiments/go-dispatcher/parity-continue.sh /tmp/gr-stub /tmp/gr-cont   # en Docker: apk add findutils
experiments/go-dispatcher/parity-panel.sh /tmp/gr-stub /tmp/gr-panel   # en Docker: apk add findutils
experiments/go-dispatcher/race-continue.sh /tmp/gr-stub /tmp/gr-cont-race
experiments/go-dispatcher/trace-continue-count.sh /tmp/gr-stub /tmp/gr-cont-trace
experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench   # tiempos de las tres variantes
BENCH_ONLY=panel experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-panel
```

En Linux, usar `build/git-review-go-linux-amd64` en lugar del `.exe`.
