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

En los tres casos la salida es idéntica byte a byte. El cuello de botella en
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

## Compatibilidad y fallos

Ante cualquier caso que no cubre, Go **no escribe nada** y ejecuta el verbo en
shell, que da su propio diagnóstico. Vuelven al shell: el modo step, un
borrador legacy guardado como carpeta, un checkout aislado
(`review-checkout-origin`), un cursor o metadatos fuera de rango (la
recuperación del shell puede escribir), un guard que no coincide, un cierre
pendiente o trabado, `-h` y los argumentos inválidos. `GIT_REVIEW_GO_LOG=<archivo>`
registra por qué volvió en cada llamada.

Una vez escrito el cursor, un error ya no puede volver al shell, porque lo
movería dos veces: termina con error. Antes de escribir comprueba todo lo que
la respuesta necesita, así ese caso queda prácticamente inalcanzable.

**Trampa de Windows:** Git for Windows le pasa a un script su `$0` con barras
invertidas, así que un gancho que corta `${0%/*}` no encuentra su directorio.
`stub-hook.sh` acepta los dos separadores.

## Validación

- `parity-status.sh`: 13 escenarios de `status --porcelain`.
- `parity-nav.sh`: 29 casos de `next`/`prev`. Compara stdout, stderr, el código
  de salida y el `.git/config` que queda, contra el shell.

Ambos dan idéntico en Linux y en Windows. Con `run-bats.sh` toda la suite pasa
por el dispatcher en Go. Fallan, y es lo esperado:

- 3 de empaquetado (`dispatcher-only.bats` y `web-install.bats`), porque hay
  un binario extra en `bin/`;
- 2 que cuentan procesos de la navegación (`navigation-state.bats`, «reads …
  only once», y `navigation-why.bats`, «inline prose adds no parser»). Exigen
  exactamente un `symbolic-ref` y un `awk -v mode=fields`, y Go no lanza
  ninguno. Con 0 pasan, y el resto de sus conteos (un `config --null`, un
  `show` del walkthrough, un `diff`) se cumple. En una migración, esos tests
  deberían exigir «a lo sumo uno».

## Qué falta para una migración real

- **Verbos grandes:** `start`, `save`, `continue` y `finish`, con locks,
  custodia y recuperación ante fallos. La medición del piso estimó que pasarían
  de 5–6 s a 2–3 s con las mismas llamadas a `git`.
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
experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench   # tiempos de las tres variantes
```

En Linux, usar `build/git-review-go-linux-amd64` en lugar del `.exe`.
