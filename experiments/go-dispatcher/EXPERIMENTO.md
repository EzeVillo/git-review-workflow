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
| `list --porcelain` (verbo que sigue en shell) | 751 ms | 674 ms | **610 ms (−19 %)** |
| `save` | 5873 ms | 782 ms | **744 ms (−87 %)** |
| `--expect-state <token> save --porcelain` | 7060 ms | 1951 ms | **1845 ms (−74 %)** |

Las filas de `save` son de otra corrida del mismo día (10 muestras, guardando y
retomando la misma review). Con `--porcelain`, ~1,1 s de lo que queda es la
respuesta, que todavía arma el shell (`review_saved_state`).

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
- **`status --porcelain`** en modos whole y walk. Walk incluye la normalización
  de BOM/CRLF, las entradas numeradas y `?.`, el orden de `sort -k1,1n` con
  desempate por línea, los archivos sin entrada al final, `> key`, `--keys` y el
  borrador del revisor con su registro `draft`.
- **`next`/`prev`** en modo walk, con o sin `--porcelain` y con o sin
  `--expect-state <token>`. Es la primera operación que escribe: mueve el
  cursor. La respuesta agrega `why`/`why-line` y `navigation`/`notice`.
- **Guard.** Lo calcula sin lanzar `git hash-object`: es el id de blob SHA-1 o
  SHA-256 de la misma carga útil que arma `review_guard_capture`. Después de
  mover el cursor actualiza el snapshot de config como `review_config_cursor`,
  así el guard de la respuesta es igual al de un `status` nuevo.
- **`save`** de una review whole o walk que vuelve a una rama, con o sin
  `--porcelain` y `--expect-state <token>`, desde cualquier subdirectorio.
  Incluye la custodia de comentarios (lock, candidato del manifest, metadata
  del destino, relectura en el borde de la publicación y vuelta atrás), el
  borrador del revisor (archivarlo, reemplazar uno huérfano) y los ignorados
  que no chocan con la rama de retorno. Sigue el orden de escrituras del shell
  y, ante un error, deshace lo mismo que su `trap`. Con `--porcelain`, después
  de guardar le pide la respuesta al shell (`review_saved_state`).

## Compatibilidad y fallos

Ante cualquier caso que no cubre, Go **no escribe nada** y ejecuta el verbo en
shell, que da su propio diagnóstico. Vuelven al shell: el modo step, un
borrador legacy guardado como carpeta, un checkout aislado
(`review-checkout-origin`), un cursor o metadatos fuera de rango (la
recuperación del shell puede escribir), un guard que no coincide, un cierre
pendiente o trabado, `-h` y los argumentos inválidos. En `save`, además: un
workspace administrado, un retorno a un commit (HEAD separado o legacy), una
rama de retorno abierta en otro worktree, la rama guardada ya existente,
submódulos o repos anidados, refs de reemplazo o grafts, un ignorado que
chocaría con el destino, un borrador reclamado por otra review pausada, rutas
con comillas o `~N` en Windows y las variables `GIT_DIR` y afines. `GIT_REVIEW_GO_LOG=<archivo>`
registra por qué volvió en cada llamada.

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

- `parity-status.sh`: 13 escenarios de `status --porcelain`.
- `parity-nav.sh`: 29 casos de `next`/`prev`. Compara stdout, stderr, el código
  de salida y el `.git/config` que queda, contra el shell.
- `parity-save.sh`: 24 casos de `save`. Compara, además, HEAD, refs, índice,
  status, el contenido del árbol de trabajo, los comentarios y borradores del
  gitdir y los restos temporales. Fija las fechas de git para que los commits
  del shell y de Go tengan el mismo id.
- `race-save.sh`: 7 carreras de custodia de `save` (otro dueño, el destino
  reclamado, otra sesión, el manifest cambiado, una escritura de config que
  falla, una lectura que falla y otra metadata cambiada), inyectadas por un
  `git` falso con el candidato ya escrito.

Los tres primeros dan idéntico en Linux y en Windows; `race-save.sh` corre
sólo en Linux, porque en Windows Go no puede lanzar un `git` falso escrito en
sh. Con `run-bats.sh` toda la suite pasa
por el dispatcher en Go. Fallan, y es lo esperado:

- 3 de empaquetado (`dispatcher-only.bats` y `web-install.bats`), porque hay
  un binario extra en `bin/`;
- 2 que cuentan procesos de la navegación (`navigation-state.bats`, «reads …
  only once», y `navigation-why.bats`, «inline prose adds no parser»). Exigen
  exactamente un `symbolic-ref` y un `awk -v mode=fields`, y Go no lanza
  ninguno. Con 0 pasan, y el resto de sus conteos (un `config --null`, un
  `show` del walkthrough, un `diff`) se cumple. En una migración, esos tests
  deberían exigir «a lo sumo uno».
- 9 de la custodia de `save` (`comments-transfer-race.bats` y
  `close-performance.bats`). Inyectan la falla desde un `awk` o un `mv` falsos,
  o en la 3.ª o 5.ª lectura de config, y Go no usa `awk` ni `mv` y lee la
  config dos veces: la falla nunca llega. `race-save.sh` repite esas carreras
  en el punto equivalente de Go y da el resultado del shell. El de la escritura
  de config que falla pasa entero salvo la marca que deja el `awk` falso; el
  del `mv` que falla no tiene equivalente sin inyectar en el propio binario.
  Uno más cuenta seis lecturas de config, y Go hace dos.

## Qué falta para una migración real

- **Verbos grandes:** `start`, `continue` y `finish`, y los casos de `save`
  que hoy vuelven al shell (modo step, workspaces, retorno a un commit).
- **La respuesta de `save --porcelain`** en Go: hoy cuesta ~1,1 s en el shell.
- **Modo step** de `status` y de `next`/`prev`.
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
experiments/go-dispatcher/parity-save.sh /tmp/gr-stub /tmp/gr-save
experiments/go-dispatcher/race-save.sh /tmp/gr-stub /tmp/gr-race
experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench   # tiempos de las tres variantes
```

En Linux, usar `build/git-review-go-linux-amd64` en lugar del `.exe`.
