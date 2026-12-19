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
| `start --offline` (walk) | 7995 ms | 909 ms | **868 ms (−89 %)** |
| `abort` | 3338 ms | 380 ms | **323 ms (−90 %)** |
| `finish` (walk, con una edición) | 6768 ms | 1028 ms | **972 ms (−86 %)** |
| `start` con red (walk, remoto local) | 11600 ms | 1389 ms | **1386 ms (−88 %)** |
| `walkthrough draft --offline` (esqueleto nuevo) | 1763 ms | 383 ms | **269 ms (−85 %)** |
| `walkthrough draft --build --offline` | 2873 ms | 337 ms | **282 ms (−90 %)** |

Las filas de step son de corridas del 08/12/2026 (`BENCH_ONLY=step`, 10 muestras;
next y prev alternados, 20). Las filas de `start` y `abort` son de corridas del 08/12/2026 (`BENCH_ONLY=start` y `BENCH_ONLY=abort`, 10 muestras). Las de `walkthrough draft` son de una corrida del 08/12/2026 (`BENCH_ONLY=draft`, 10 muestras, fuera de una review). La de `start` con red es de una corrida del 08/12/2026 (`BENCH_ONLY=start-net`, 10 muestras, remoto bare local). La de `finish` es de una corrida del 08/12/2026 (`BENCH_ONLY=finish`, 10 muestras: cada una abre la review y edita un archivo sin medir, mide el finish y deshace con `finish --abort` y `abort`). Las cuatro lecturas del panel son de una corrida del 08/12/2026 (`BENCH_ONLY=panel`, 15 muestras, review walk recién abierta). Las filas de `continue` son de una corrida del 08/12/2026 (`BENCH_ONLY=continue`, 10 muestras, retomando la review walk que se guarda sin medir entre muestra y muestra). Las filas de `save` son de otras corridas del 07/12/2026 (10 muestras, guardando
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
  a una rama o que vive en un checkout administrado (suelta el HEAD), con o
  sin `--porcelain` y `--expect-state <token>`, desde cualquier
  subdirectorio. En ese step el snapshot, el commit guardado y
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
  `continue-guard`) y la config (base, remoto, remotos, candidatos, borradores
  sueltos, guías y el walkthrough ausente), con 3 procesos `git` en lugar de 14. La arma en un
  buffer y sólo la escribe si la completó; si no, la pide al shell. Como es de
  sólo lectura y llega después de guardar, volver al shell es siempre seguro
  (en el log, `go+reply-shell:`). Le quedan al shell el walkthrough del autor,
  una base de fixes que no es una rama local, una guía con bytes no ASCII y
  cualquier error de lectura.
  Los borradores sueltos (`emit_draft_records`, `drafts.go`) son las filas
  `draft` y `draft-title` de cada orden de lectura de `review-walkthrough/`:
  la enumeración de `walk_draft_list` (los `.md` heredados que no migraron a
  `.names`, después los de `.names`), el progreso del awk de
  `walk_draft_progress` (el mismo parser que ya usaba el walkthrough del
  autor, ahora con fuente, rango, punta y título) y el estado de
  `walk_draft_state`. Las marcas `reviewworkflow(local).<src>.reviewed` salen
  de la misma lectura de config, sin otro proceso. Como el shell lee la línea
  del awk con `IFS=<tab>`, una punta vacía hace que el título caiga en la
  variable de la punta: sin punta no hay `draft-title`, y Go hace lo mismo.
  Un enlace en el árbol, un borrador que no es un archivo regular o con NUL o
  UTF-8 inválido, y un título con tabs vuelven al shell.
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
  Una review administrada guardada (whole, walk o step con `reviewstep=tip`)
  también entra: si `reviewworkspacepath` está puesto, no exige árbol limpio
  en el origen, abre otro checkout (la semilla es la punta guardada) y reabre
  ahí la rama. No reejecuta con `GIT_REVIEW_MANAGED_CHECKOUT`. La fila
  `review-checkout` es `rev-parse --show-toplevel`. La carpeta anterior,
  presente o borrada, no se reutiliza. Un `reviewstep` distinto de `tip`
  vuelve al shell antes de crear el directorio.
- **Lecturas del panel** (`list --porcelain`, `config --porcelain`,
  `comments paths --porcelain` y `comments status --porcelain`).
  Son de sólo lectura: la salida se arma en un buffer y, si algo no está
  cubierto, no se escribió nada y corre el verbo en shell. `list` y `config`
  reutilizan el informe de la respuesta de `save` (`listBody`, `configBody`).
  Fuera de `save` puede haber una review activa, y `config` sí informa el
  walkthrough del autor (en `save` ese caso sigue en el shell, `go+reply-shell:`).
  El nombre de cada review es `%(refname:short)`: si un tag choca, Git
  antepone `heads/`.
  `comments paths` exige una review activa; sin sesión emite las filas
  `legacy`. `comments status` acepta `--all` y un `--context <id>` distinto
  del actual. La identidad de una review activa sin contexto en la sesión
  sale del mismo `resolve` de `comments add` y `start`, con los contextos
  guardados incluidos: uno que continúa la resuelve, también con un
  resultado retenido. Fuera de una review, el estado es el de
  `comments_repository_state`: el Shared del repositorio
  (`.review/comments.md` del checkout) con su marcador, las entregas de
  esta rama y este checkout que lo atan a un contexto (una entrega pendiente
  pasa al alcance `result`), una review interrumpida por undo que prepara
  ese contexto y una review guardada del mismo contexto, que aporta su
  Local mientras el Shared sigue siendo el del checkout (y el panel
  principal no muestra el Shared guardado; `--all` sí). Sin marcador
  válido, el contexto es el hash del gitdir y la rama. Un documento enlace,
  dentro de un `.review` que no es carpeta, en conflicto o con bytes no
  cubiertos vuelve al shell. El guard y el contorno de los documentos no
  lanzan `git hash-object`. Una forma de argumentos que no entra a Go deja el log vacío.
  En un checkout administrado, los borradores que informan `list` y `config`
  son los del gitdir de origen, como en el shell.
- **`config` entero** (`config_verb.go`): leer todo o una clave, escribirla
  (el mismo `git config` del shell), `--unset` y los rechazos del parser.
  `--porcelain` con una rama agrega las filas `delta` y las ofertas de
  lectura (`emit_reading_offers`) del remoto, `--local`, `--offline`,
  `--delta`, `--deltas-only` y `--from-draft` (el rango pinado del
  borrador); con `--compare`, las de dos revisiones o las de un borrador de
  comparación. Un rechazo tardío conserva las filas ya impresas.
- **`list` para una persona**: activas, guardadas, huérfanas y
  `review-fixes/*`. La base de `review-fixes` puede ser además un SHA, un tag
  o la copia remota, también en `list --porcelain`.
- **`abort`** de una review whole, walk o step con `reviewstep=tip`, en el
  lugar o en un checkout administrado, con o sin `--expect-state <token>`. El
  token es el guard de `status`. En el lugar vuelve a la rama de
  `reviewreturn` (o a `reviewbase` si esa rama ya no existe); en un checkout
  administrado suelta el HEAD y conserva el checkout (`retained <dir>`). Borra
  `review/<src>`, las hojas de `review-edits` y `review-undo`, y
  `review-fixes` si existe, y repone el marcador de delta anterior. La
  custodia no transfiere comentarios: con el lock tomado descarta la sesión
  (`rm` del directorio), igual que el verbo. Un token válido que no coincide
  vuelve al shell antes de escribir (sale 4, `error: review state changed`).
  También el de una review de compare (`compare.go`), en los tres modos y en
  un checkout administrado: no toca el marcador de delta y suelta la ref de
  sesión de `review-compare` en lugar de la de `review-start`. Antes de
  borrar la sesión, con el lock tomado, `comments_retain_compare` publica
  las notas de una sesión con contexto como una generación de
  `results/<contexto>/` (el `comments_publish` de kind compare, sin
  `previous_result`) y, si la comparación tiene su ref de sesión o ya
  retenía revisiones, deja en `refs/worktree/review-compare/comments/<contexto>`
  el lease con los commits base/head de los comentarios (de la generación
  nueva y de la anterior; después del puntero lo recorta a la nueva).
  `finish` de una review de compare, o sin `reviewsource` o `reviewtip`, da
  en Go el rechazo del shell (sale 1). `status`, `next`/`prev`, `save` y
  `continue` de una comparación ya estaban en Go por el camino de cada modo.
- **Fuera de una review.** `abort`, `save` y `status --porcelain` sin
  `--expect-state`, con HEAD en otra rama, separado o en una rama sin
  commits, dan en Go el rechazo del shell (`not on a review/* branch (HEAD is
  …)`, sale 2; `status` sin el `error: ` y, fuera de un repo, `error: not a
  git repository`, sale 1). `notreview.go` corre el mismo `symbolic-ref`
  sólo cuando el `rev-parse` de Go ya dijo que HEAD no es `review/*`, así que
  el camino común no paga otro proceso. Si `symbolic-ref` sí nombra una
  `review/*` (una rama sin commits), vuelve al shell.
- **Checkouts administrados** (`start --isolated`, `compare --isolated`,
  `reviewworkflow.checkout=isolated`; `workspace.go`). Son worktrees
  enlazados bajo `$XDG_STATE_HOME/git-review/reviews/`; su gitdir lleva
  `review-checkout-origin` con el gitdir que guarda comentarios y borradores
  (`review_persistence_gitdir`) y la rama lleva `reviewworkspacepath`.
  `status --porcelain`, `next`/`prev`, `save`, `abort`, `comments add` y las
  lecturas `comments paths`/`comments status` leen y escriben comentarios y
  borradores en ese gitdir de origen (el dueño de la sesión, el lock y las
  rutas `draft`), mientras el guard de la review sigue usando el gitdir del
  checkout. Resolver el origen cuesta dos `rev-parse --git-common-dir` (el
  propio y el del origen), y sólo cuando el marcador existe. `save` y `abort`
  de una review con `reviewworkspacepath` no buscan rama de retorno ni
  protegen el checkout: `git -c core.hooksPath=/dev/null update-ref
  --no-deref HEAD <head> <head>` (`review_detach_checkout`) y la nota
  `retained <dir>`. La respuesta de `save --porcelain` en ese checkout la
  sigue armando el shell (`go+reply-shell:`).
- **`start` y `start --prepare`**, con red o `--offline`, en whole
  (`--no-walk`), walk (el default) y `--step`. Con red el fetch del caso
  común corre en un gitdir temporal fuera del árbol y con
  `GIT_OBJECT_DIRECTORY` apuntando al almacén real, con una copia byte a byte
  del `config` del repo (como la vista del shell, conserva credenciales,
  `core.sshCommand`, `http.*` y el resto de la config local, incluido
  `remote.<nombre>.uploadpack`): no mueve `refs/remotes`,
  ni `FETCH_HEAD`, ni el reflog. `ls-remote` lee esa clave en el repo y el
  fetch en la vista; si llega por un `include` o `includeIf`, `writeFlat` la
  deja en el mismo ámbito. Un uploadpack que falla es el `ls-remote` que ya
  volvía al shell, antes de escribir. Sólo sigue en Go si el remoto (el de
  `reviewworkflow.remote`, o `origin`) tiene una sola url cruda y al menos un
  refspec, y `git fetch -h` conoce `--no-write-fetch-head`. La fuente sale de
  los refspecs del remoto como en `review_fetch_source` (exclusiones `^`,
  fuentes abreviadas, comodines, `refs/heads/<rama>` si ninguno la mapea): la
  vista suma `<fuente>:<tracking privado>` y, si ningún refspec llena
  `refs/remotes/<remoto>/<base>`, el de la base. La base resuelve en ese
  tracking de la vista (etiqueta `remote`, `<remoto>/<base>`) o, si no, como
  selector en la vista (etiqueta `local`: un tag, `origin/main`). Una rama
  ausente o excluida, o refspecs ambiguos, vuelven al shell.
  `--base` y la base posicional entran con red y con `--offline`, en la
  apertura y en `--prepare`; como en `start_open_review`, la apertura
  offline con base explícita fija el commit de sesión.
  Después del fetch se reutiliza el camino offline. Con red el marcador es
  `reviewworkflow.<src>.reviewed`, no se escribe `reviewlocal`, la etiqueta
  humana es `<remoto>/<base>` y el mismo `update-ref` deja el commit de
  sesión en `refs/worktree/review-start/session-key/<hash>`. `--prepare`
  escribe `pending/<token>` con origen de delta `remote`. `--offline` sigue
  siendo una rama local, marcador `reviewworkflowlocal` y `reviewlocal=1`,
  sin commit de sesión. `--local` sin `--offline` usa esa misma marca y la
  punta de `refs/heads/<src>`, con flags `010`, sufijo ` --local` y sin la
  nota de que la rama local difiere. Si no hay base ni `--from`, no hay
  fetch; con base o `--from` el fetch no agrega el refspec de la fuente.
  `--offline` gana si van juntos. Junto a `--isolated` o `--workspace` vuelve
  antes del fetch (`--local con checkout aislado`). El árbol sucio de
  `--local` muere en Go. La salida humana de step hereda `git show --stat`.
  Si el `post-checkout` falla, corre el mismo `review_cancel_open` que el
  shell: con el árbol todavía igual a la punta vuelve al checkout de origen
  y borra la rama y, con red, la ref de sesión; si el hook lo ensució, la
  conserva y dice que quedó. Con HEAD separado ese undo es
  `switch --detach` al commit de origen.
  HEAD separado entra, con red y con `--offline`, en whole, walk, `--step`
  y `--prepare`. `rev-parse --symbolic-full-name HEAD` da `HEAD`: Go deja
  la rama de retorno vacía y guarda `reviewreturncommit` con el oid.
  `save` y `abort` vuelven con `switch -q --discard-changes
  --no-overwrite-ignore --detach`. `continue` reabre `review/<src>` (el
  `--detach` es sólo el undo si ese switch falla). `finish --abort` vuelve
  a `review/<src>`, no al commit de origen. Un checkout administrado no
  mira `reviewreturncommit`: suelta el HEAD y dice `retained`.
  `--delta` (o `-d`) también entra, con red y `--offline`, en la apertura y
  en `--prepare`: el rango parte de la última revisión registrada (el
  marcador de cada modo), la etiqueta es `since last review (<abreviatura>)`,
  no imprime la nota de «previously reviewed», la sugerencia de
  `walkthrough draft` suma `--delta` y la identidad del rango lleva el `1`
  de delta. El `full_base` de la sesión de comentarios sigue siendo el
  merge-base con la base. Sin revisión previa, sin commits nuevos o tras un
  force-push sale en Go con el error del shell, también con red. Si la
  punta local no es la que bajó el fetch, antes va la nota de que la rama
  local difiere. Un review completo sin base, o con una base que no existe,
  muere en Go. `--delta` y `--from` siguen sin exigirla. Una base con nombre
  que el remoto no anuncia vuelve al shell (`base ausente en el remoto`)
  cuando el rango no es el review completo. Si la base ya está mergeada en
  el rango, el límite se pliega en Go (`merge-tree --write-tree` y, fuera de
  `--prepare`, `commit-tree` con la identidad del entorno). Un review
  completo no pliega. Si `merge-tree` no puede excluirla, el límite sigue
  siendo el de partida y va la nota del shell.
  El borrador del revisor (`review-walkthrough/<src>.md` o su `.names`)
  también entra en la apertura: si rige (no vacío ni sólo espacios)
  reemplaza al walkthrough del autor, como `walk_read`, y walk deja
  `reviewwalkfromdraft=1`. Las notas cambian igual que en el shell: «you
  have a walkthrough draft for <src>» en step y en un borrador que no
  aplica (sin la sugerencia de `walkthrough draft`), y un borrador vacío sin
  otro walkthrough sugiere reescribirlo con `--force`. Con `--prepare` las
  ofertas son las de `emit_range_reading_offers`: walk y keys si el orden
  aplica, y una sola de `draft`, `draft-update` o `draft-resume`
  (`draftOffers`, antes de la ref pending). Un borrador al día y completo no
  agrega fila. Uno con NUL o ilegible vuelve al shell antes de esa ref. Uno
  que no es un archivo regular no es un borrador, igual que `[ -f ]`.
  Un `.review/comments.md` en la punta y los contextos de comentarios de
  reviews anteriores también entran. La identidad sale del mismo `resolve`
  de `comments add` (`comments_context_resolve`: la punta, el `full_base` y
  los contextos). Resuelta (un contexto que continúa, o un marcador
  portable) o fresca con semilla, la apertura materializa el contexto y la
  sesión con el mismo `materialize`: Shared sembrado, el Local de un
  resultado retenido, sus baselines, `source-baseline.md` y la clave
  `reviewcommentscontext`. Fresca sin semilla o ambigua (dos contextos que
  continúan, uno que ya no continúa la punta) queda la sesión provisional.
  `materialize` está partido en `planMaterialize` y `writeMaterialize`:
  `start` hace todos sus rechazos antes de crear la rama, y cualquiera de
  ellos (un contexto de otro gitdir, por ejemplo) vuelve al shell para que
  imprima su error. Un lock de comentarios tomado y un documento con bytes
  no cubiertos también vuelven. `--prepare` no abre sesión y no mira nada
  de esto.
  `--from <commit>` (o `--from=<commit>`) entra con red y con `--offline`, en
  la apertura y en `--prepare`. El corte se resuelve como `review_commit_oid`
  (el selector entero y después `^{commit}`; con red, en la vista del fetch,
  como `_rs_fresh_from`), la etiqueta es `since
  <abreviatura>`, no imprime la nota de «previously reviewed» y deja
  `reviewrangefrom`. La identidad de `--prepare` lleva el selector escrito y
  la del borrador no; el corte también es padre del commit de rango. Como en
  el shell, la apertura offline con corte fija además el commit de sesión.
  Un corte desconocido, que no es ancestro de la punta o que es la punta
  se rechaza en Go, con red y con `--offline`. Con red, un commit que la
  vista no anuncia muere antes de la nota (`unknown commit`); si la punta
  local difiere, la nota va delante de «no es ancestro» y de «no commits
  after».
  Los demás rechazos de `--offline` también salen en Go (`refuse`): sin base
  o con una que no existe, sin historia común, nada para revisar, rama
  inválida, inexistente o `review/*`, review ya activa o guardada. El árbol
  sucio se mira primero, como en el shell, y vuelve.
  `--prepared=<token>` no trae el remoto: el manifiesto ya pinó los commits.
  La identidad es la del selector de esta invocación (`rangeIdentity` en modo
  exacto), con las banderas de delta, local y offline. En el lugar, el árbol
  sucio se rechaza antes de leer el token. `--prepare` junto con `--prepared`
  muere con `choose --prepare or --prepared`. Un token que no es hex de 40 o
  64, uno ausente, uno de otra rama, otra base, otro `--from` u otro modo, o
  uno cuya ascendencia ya no coincide, muere en Go. `--isolated` copia las
  refs `pending`, `draft` y `draft-key` del origen y abre con el mismo token;
  el commit de sesión es nuevo. `--prepared` sin `=` no se parsea.
  En un worktree enlazado, el gitdir propio (`worktrees/<id>`) guarda HEAD,
  el índice, las refs por worktree (`refs/worktree`, `refs/bisect`,
  `refs/rewritten`), `modules/`, los comentarios y el borrador. El común
  guarda las ramas, la config, `packed-refs` y los objetos. Con red, la
  vista del fetch copia las refs del común, sin las refs por worktree, y
  encima las refs por worktree del gitdir propio. La config sale del común.
  Dos casos vuelven al shell antes de escribir. Uno es un refspec del remoto
  que escribe en `refs/heads/*` o en `HEAD`: Git lo rechaza nombrando el
  checkout que tiene la rama, y la vista no conoce los otros worktrees. El
  otro es una base o un `--from` relativo al checkout: `HEAD`, `@`, un
  pseudo-ref en mayúsculas, `main-worktree/…` o `worktrees/…`. La vista
  tiene el HEAD de un `init`, no el del checkout.
- **Lanzar un checkout aislado** (`launch.go`, `compare_open.go`, `wsopen.go`).
  `start --isolated`, `reviewworkflow.checkout=isolated` y `compare --isolated`
  crean el worktree bajo `$XDG_STATE_HOME/git-review/reviews/` sin reejecutar
  el verbo. El pending (y, en compare, el pack; el nonce sale de `mktemp` del
  PATH) queda en el worktree nuevo. `start --workspace` y
  `compare --workspace` hacen `workspace open`: compare pasa `--read-only` y,
  en step, `--step`; start en step pasa además `--checkout-base`.
  `workspace open [--step] [--read-only] <dir> -- <base> <target>` y, sobre
  ese checkout, `status`, `next`, `prev` y `diff` están en Go. También
  `checkout`, `finish`, `resume`, `launch` y la ayuda (`wsverb.go`).
  `checkout` de un step con `reviewstep=tip` abre el commit del cursor, o
  rechaza el rango completo y un directorio de más o de menos. `finish` de
  un checkout aislado exporta el árbol, también con otro checkout del mismo
  rango, y el de una review activa whole, walk o step en la punta exporta
  esa punta. Un checkout extra con refs de reemplazo, grafts o un shallow
  propio muere con el texto del shell después de anotar la corrección del
  checkout que lanza el finish. `resume` sigue un finish en formato `tree`;
  el formato `patch` vuelve al shell antes de escribir. `launch` abre el
  verbo que sembró `GIT_REVIEW_LAUNCH_SEED`. El `mkdir` del
  destino y el del directorio de estado salen por `sh`. Un padre que no
  existe vuelve al shell antes de escribir. También vuelven, antes de
  escribir, `start` sin rama, `--local` junto a un checkout aislado,
  `submodule.recurse=true`, grafts, un checkout anidado, un `reviewstep`
  numérico (su `checkout` y su `finish`) y el cierre `--with-shared` de una
  review activa. El modo de checkout inválido sale en Go con el error del shell.
  Una review ya abierta o guardada, con `--isolated`, muere en Go antes del
  worktree; en `compare --isolated` el directorio ya existe y la nota de
  retención acompaña al error. El directorio de estado dentro de un repo
  muere en Go antes del `mkdir`.
  `finish` de un workspace sólo lectura da en Go el rechazo del shell.
- **`finish`** de una review whole, walk o step con `reviewstep=tip`, en el
  lugar. El caso común deja la rama `review-fixes/<src>` con las ediciones
  staged (archivos nuevos y borrados incluidos) y, si no hay ediciones, se
  para en la punta revisada. También `--onto-source` (la rama de origen, que
  se crea si no existía) y `finish --abort` sin `--force` de uno de esos
  dos, desde la rama que dejó el finish, desde `review/<src>` o desde otra
  rama (`resolve_abort_target`: la review/* con undo, o la única con la salida
  registrada). Sin ningún finish que deshacer, Go da el error del shell
  (`no finish to abort`, sale 1). `--force` suelto muere (`--force only
  applies to --abort`) antes de mirar la review. `--abort --force` descarta
  el trabajo posterior en la rama del finish. `--resume` sin salida pendiente
  dice `nothing to resume`, salvo un `reviewresume=conflict` de step numérico
  o una entrega de comentarios pendiente: esos vuelven al shell antes de
  escribir. La lectura `finish --destinations --porcelain` (en los dos
  órdenes) no cambia de directorio ni toma el lock, y cubre también una
  comparación (`comparison is read-only`), los metadatos faltantes y un
  checkout administrado, que no ofrece `separate`. Con o sin
  `--expect-state <token>`; el token es el guard de `status`. Si no coincide,
  Go da el rechazo del dispatcher (`review state changed`, sale 4) antes de
  escribir; después de un finish HEAD ya no es `review/*`, y un `--abort` con
  token sale igual. La custodia es la de `save`:
  lock, relectura, y si otra metadata cambió se suelta el lock y sigue el
  shell. Publica el comentario local y el shared del caso común (modo
  repositorio: `shared` queda `present` aunque el archivo no se copie). Si
  durante el switch `.review/comments.md` deja de coincidir con la base, o
  deja de ser un archivo común, no se pisa: la entrega queda `pending`, se
  publica la generación copiando el shared y se sale 1 con el mensaje del
  shell. `finish --abort` vuelve al shell, antes de escribir, si el documento
  retenido fue borrado o si la preparación de la sesión cambió después del
  cierre (el shell borra o se niega; Go no borra documentos). El id de la
  generación y la fecha del lease de revisiones son «ahora»; la paridad los
  normaliza.
  `--update-source` (`finish_check_source`) exige que la rama de origen
  esté detrás de la punta revisada. Si no, vuelve al shell con `origen
  <estado> con update-source`. Primero hace el guard del árbol sobre la
  cabeza del origen y después sobre la punta. En el undo registra
  `reviewundosourcebefore`, la ref `refs/review-undo/<src>/source-before` y
  `srccreated` 0. Después del commit de sesión:
  - sin ediciones, `reset --soft` a la punta;
  - `switch` al origen y control de que su cabeza no se movió;
  - `reviewundosourcemove 1`;
  - `merge --ff-only --no-squash --no-overwrite-ignore` con
    `merge.autostash=false`;
  - aplica las ediciones.
  Cada falla sale 1 con el mensaje del shell, que indica `git review finish
  --abort`. `finish --abort` de ese cierre rebobina el origen con
  `update-ref` guardado por los dos oids, cuando el origen sigue en la
  punta. Desde otra rama primero cambia al origen y vuelve a hacer el guard.
  Después hace el `switch --discard-changes` a `review/<src>`; si falla,
  devuelve el origen a la punta. Vuelven al shell, antes de escribir:
  - el origen con commits nuevos (`la rama de origen no está en la punta`);
  - el origen abierto en otro worktree;
  - un undo con `reviewundosourcebefore` sin `reviewundosourcemove`, o al
    revés;
  - `reviewundoeditstep` (`undo con paso`, sólo de sesiones con
    `reviewstep` numérico).
- **`finish` a un repositorio de salida** (`wsfinish.go`): el `finish` de un
  checkout administrado y `finish --workspace [<dir>]` en el lugar, que en el
  shell son `workspace finish --close`. Captura el checkout con el snapshot
  de `review_snapshot_worktree` (en el lugar, con el control de HEAD y del
  índice y `reviewworkspace.finishinput`), arma la cola en
  `<gitdir>/workspace-edits.XXXXXX` (un commit de corrección por entrada,
  con el autor `git review` y la fecha vacía, empaquetado con
  `pack-objects`; el Shared preparado es la segunda entrada) y crea la
  salida en `$XDG_STATE_HOME/git-review/finishes/finish.XXXXXX/edits` o en
  `<dir>`: `init`, `fetch` de la punta desde el gitdir del checkout, el
  remoto del checkout que inició la review (URLs relativas a ese checkout),
  `read-tree`, `verify_workspace_tree`, las claves `reviewworkspace.finish*`
  y la repetición de la cola con su progreso (`read-tree -m -u` o
  `merge-recursive`). Un choque deja el progreso `conflict` y la salida
  pendiente, como el shell. Después registra `reviewworkspacepending`,
  entrega los comentarios en modo workspace (el registro `delivery` con
  `workspace 1`, la ref `refs/review-undo/<src>/shared`, la publicación y
  la liberación del Shared contra la entrada staged de la salida) y deja
  `reviewworkspacefinish`. El `finish --abort` de ese cierre restaura la
  preparación (el Shared entregado sale del almacén de objetos), retira la
  publicación, borra la entrega, la ref y las tres claves, y no toca la
  salida.
  `finish --resume` con `reviewworkspacepending`, y `workspace finish
  --resume-close` / `--close-resolved` (`finish --workspace [<dir>]
  --resume`), reanudan ese cierre (`finish_resume.go`). El `mktemp` de la
  cola corre antes de las otras comprobaciones. Si la fase no es `complete`,
  reserva otra salida y corre `workspace resume` (formato `tree`); el formato
  `patch` vuelve al shell antes de ese directorio. Un journal que no es
  «<antes|absent> <ruta>» vuelve antes de publicar. Después de crear la
  salida o de escribir `reviewworkspacepending`, un fallo sale con el error
  del shell. Un step con `reviewstep` numérico vuelve antes del `mktemp`.
  Una salida que no está y un progreso ausente que el shell nombraría con el
  texto de `sh` también vuelven antes de escribir.
  `finish --onto-source` y `--update-source` de un checkout administrado
  (`workspace finish --close-onto-source`/`--close-update-source`,
  `wsource.go`) también: `finish_check_source` antes de escribir (un origen
  que no vale para el destino vuelve al shell, que da su error), la salida
  con `reviewworkspace.finishtarget` y, al completarla,
  `publish_active_source_checkout`: importa el árbol corregido al repositorio
  (`pack-objects` desde la salida e `index-pack`), abre la rama de origen en
  un worktree nuevo `finish.XXXXXX/source.XXXXXX/checkout` (`--detach` en la
  punta si la rama no existe), carga ahí el árbol (`read-tree -m -u`,
  `verify_workspace_tree`), anota el journal
  `reviewworkspacesourceundo` («<punta anterior|absent> <checkout>») y
  recién entonces crea la rama o la adelanta
  (`claim_active_source_checkout`). La salida guarda
  `reviewworkspace.publishedcheckout`; la entrega de comentarios
  (`branch` es la rama de origen) y `reviewworkspacefinish` nombran el
  checkout de origen. Un fallo después del `worktree add` suelta la rama si
  todavía no hay journal e imprime `note: source checkout files retained at
  <dir>`. El abort de ese cierre (`review_undo_workspace_source`) hace la
  fase check antes de escribir y, entre restaurar la preparación y retirar
  la publicación, un solo `update-ref --stdin` desde el gitdir de la review
  que rebobina la rama (o la verifica) y suelta el HEAD del checkout en la
  punta, guardado por los dos oids. Vuelven al shell antes de escribir: un
  origen que no vale para el destino, un cierre pendiente o trabado, step con
  `reviewstep` numérico, checkouts anidados, conflictos en el índice, un
  destino que existe o está dentro de un repositorio, un `<dir>` con `.`,
  `..`, llaves, comodines o comillas (no entra), atributos o conversión de
  fin de línea que podrían cambiar el Shared, `GIT_CONFIG_PARAMETERS` y
  afines (un resultado de comentarios anterior queda como `previous_result`
  y su abort lo vuelve a publicar); y en el abort un journal
  ilegible, un checkout de origen ausente o de otro repositorio, la rama de
  origen movida después del finish o abierta en otro worktree, reftable, y
  una salida que es un worktree enlazado sin journal (los cierres anteriores
  al journal).
- **`walkthrough draft [<rama>]`** (`draft.go`). El esqueleto nuevo y la
  actualización de uno que ya está: lo que sigue en el rango conserva número y
  porqué, lo nuevo entra como placeholder y lo que salió se nombra. Cubre
  `--offline`, `--local`, el modo con red cuando `refs/remotes` ya está (el
  shell no trae el remoto; Go tampoco llama a `fetchRemoteTip`), `--porcelain`,
  `--force` y `--stdout`. Desde un subdirectorio el `targetrel` usa el
  `git-dir` tal como lo devuelve git (`../.git/...`). Dentro de una review, si
  la rama es la activa y la sesión coincide, el borrador publica ese oid
  (`draft-key` y el borrado del legacy) en vez de crear un commit. Si el
  manifiesto trae un from (`start --from`) y la punta es la de la review, ese
  corte reemplaza a `reviewrangefrom` aunque el de la config esté vacío. Un
  directorio `<src>.md/` con un descendiente legacy (un `*.md` que `.names`
  de esa raíz no tapó) escribe el borrador del padre en
  `.names/<src>/.draft.md`; un directorio sin descendiente se queda en su
  ruta y lo rechaza el guard de escritura, en Go. `--build`
  valida, ordena, renumera 1..N y escribe: el archivo guardado, `--from
  <archivo>` y `--from -`. Un rechazo de validación o de rango imprime el
  texto del shell y sale 1 con log `go`. El `mv` del temporal
  `$destino.tmp.<pid>` pasa por `inject.go`. `--delta` parte de la última
  revisión registrada (`reviewworkflow[local].<rama>.reviewed`, o
  `reviewprevreviewed` de la review activa si es la misma punta y el mismo
  origen) y pliega la base con `merge-tree` como `resolve_lower_bound`; las
  entradas del PR fuera del delta se conservan y `--build` mide lo que sobra
  contra el PR entero. La nota y el bullet de la guía de redacción (del equipo
  y propia, con el texto en línea de `--stdout`) y la nota del borrador
  archivado también están en Go.
  `--start-prepared=<token>` (`prepared.go`) toma el rango del manifiesto que
  dejó `start --prepare` (`refs/worktree/review-start/pending/<token>`), y un
  draft suelto usa el de la ref del borrador (`draft-key/<hash>` o la legacy
  `draft/<rama>`) si sigue vigente: identidad, oids, ancestros
  (`review_ancestry_id`) y corte `--from`, con los rechazos del shell.
  `--compare <a> <b>` y `--compare --prepared=<token>` (`wcompare.go`)
  resuelven las dos revisiones, fijan el paquete en
  `refs/worktree/review-compare/draft/<hash>`, emiten `compare-base`,
  `compare-target`, `compare-from` y `compare-to`, y `--build` nombra el
  borrador que lee `git review compare --draft`. Dentro de una comparación
  abierta, `draft` pasa solo a ese modo, como el verbo.
- **Rechazos** (`notreview.go`). Go emite, con el texto, el código y el orden
  del shell: el token vencido de `next`, `prev`, `save`, `abort`, `continue`
  y `finish` (sale 4); un cierre pendiente en `next`, `prev` y `save` (los
  cuatro estados de `require_not_finish_conflict` y
  `require_not_pending_finish`) y el cierre a workspace en `abort`; y
  `comments session ownership does not match` en `save`, `comments paths` y
  `comments add` cuando el manifest de la sesión falta, repite un campo o
  nombra otra sesión.
- **`ui`** (`ui.go`). Resuelve `$GIT_REVIEW_UI` o `git-review-ui` en el
  `PATH` (`command -v`: en Windows basta un archivo regular, porque Go no ve
  el bit de ejecución de un script de Git Bash) y lo ejecuta. En Unix
  `exec`; en Windows lanza y propaga el código, y un script con shebang pasa
  por `sh`. `-h` y `--h` imprimen la ayuda del verbo y no resuelven nada
  (`--help` se reenvía). Sin ninguno de los dos, el rechazo y la pista
  (`uname` y `brew` en el `PATH`, como las pruebas) salen en Go, también el
  código 1. `GIT_REVIEW_WITH_UI` no es una ruta. Si el candidato está puesto
  pero Go no puede lanzarlo, vuelve al shell antes de escribir
  (`fallback: ui: no se pudo ejecutar`) para conservar el error del `exec`.
- **`walkthrough init`, `build` y `guide`** (`walkthrough.go`). El lado del
  autor reusa el plan de `draft`: `init` escribe o actualiza
  `.review/walkthrough.md` (con `--base`, `--force`, `--stdout`,
  `--porcelain`, la nota de un walkthrough superado y la del árbol sucio),
  `build` y `build --check` validan, ordenan y renumeran (también `--from`
  archivo y `-`). `guide` crea o borra la guía propia y crea la del equipo
  (`--team`, `--delete`).
- **`comments add --document local|shared`** (`comments_add.go`) dentro de
  una review o comparación abierta en el lugar, con `--text` o `--stdin`, con
  o sin `--porcelain`. Sigue el orden del verbo en shell: estado, texto, lock
  del contexto, estado con el lock, guards, ubicación, materialización de la
  sesión, candidato hermano `<doc>.md.candidate.XXXXXX` y relectura del
  estado justo antes del `mv`. Cubre el primer comentario (crea el contexto,
  el manifest con `created`, la sesión con su `baseline/`, `source-baseline.md`
  y la semilla de `shared.md` del tip, las tres claves de config, y borra la
  sesión provisional de `start`) y los siguientes. `--context`, `--use-context`
  y `--new-context` (con el texto y el código del shell cuando no coinciden,
  no existen o hay cambios que preservar), `--expect-context` (también por la
  pista del lock de `--stdin --porcelain`), `--expect-document`, `--path`,
  `--side`, líneas y columnas UTF-16 contra el blob, base y head, renombres,
  `--base`/`--head`, `--base-path`/`--head-path` codificados, `--unversioned`
  y la marca implícita de un archivo del trabajo distinto del blob (salvo la
  conversión EOL de Git). La respuesta `--porcelain` son los dos guards de la
  review y el `comments status --porcelain` de la relectura; si otra metadata
  de la review cambió, se omite, como en el shell. Los errores de validación
  salen en Go con el texto y el código del shell (1, 2 o 4). El contorno de
  los documentos (fences, HTML, encabezados `## N.`) y el número siguiente
  son en proceso. El lock (`mkdir` del lock, que el shell silencia), el
  `mktemp`, el `cat`, el `tail -c 1` y el `mv` del candidato pasan por
  `inject.go`. También cubre `--new-context` sobre una semilla con marcador
  portable (`comments_contour_recontext`) y una comparación que retoma un
  resultado retenido, con su Shared y su fuente.
- **Los demás subcomandos de `comments`** (`comments_write.go`,
  `comments_contour.go`, `comments_prepare.go`): `init`, `delete` (documento o
  `--entry`), `renumber`, `save` (publica el resultado de una comparación
  abierta), `prepare` (aplica la entrega que un `finish` dejó pendiente, y
  `--check` humano y porcelain), `entries`, `diff` y `status` para una
  persona. Comparten con `add` el parser, el lock, los guards
  (`--expect-*`, salida 4), la materialización de la sesión y el reemplazo
  del documento: candidato hermano, dos relecturas y `mv`. Fuera de una
  review operan sobre el resultado retenido o el Shared del repositorio,
  según el alcance del shell.
- **`clean`** (`clean.go`): `clean [--keep-fixes | --fixes-only] [rama]`.
  Borra `review/<rama>` y `review-fixes/<rama>` (o sólo una de las dos), las
  refs de edición que ya no tienen rama, el banco de undo salvo la hoja
  `shared` mientras la review sigue, y la sesión de comentarios. Si la review
  no terminó, repone o borra la marca `reviewed` como el shell
  (`reviewprevreviewed`, o la clave local si `reviewlocal=1`). `--fixes-only`
  se detiene antes de ediciones, undo, sesión y delta. Salta la rama actual
  y la que está en otro worktree con el mismo texto. La custodia incompleta
  descarta la sesión; una comparación sin `reviewundoouthead` publica con el
  mismo plan que `abort`. No imprime los nombres de ref que el shell sólo
  captura para saber si borró algo. La ayuda, las opciones inválidas y un
  directorio que no es un repo salen en Go (este último, `go-error:`, con el
  `fatal` de git en stderr). El cierre a workspace de una salida que es un
  directorio ordinario está en Go (`clean_ws.go`): aceptar o volver, carpeta
  ya borrada, salida cerrada, conflicto que se salta, checkout administrado
  y la vuelta al inicio. El `mv -f` del índice pasa por el PATH, como el
  shell, y un `git` de la vuelta que falla sale 1 con el stderr de git.
  Antes de escribir vuelven al shell: un `reviewstep` numérico que se
  borraría (si la review actual sólo se salta, sigue en Go), un cierre con
  journal (`reviewworkspacesourceundo`), un checkout enlazado al origen o
  por symlink, la falta de `reviewtip`, la vuelta por reflog cuando las dos
  claves de retorno están vacías, una custodia que hay que republicar, una
  comparación con undo, una sesión ajena, un nombre con glob o espacio, y
  `GIT_*` puesto fuera de la raíz del worktree.
- **`forget --delta`** (`forget.go`): una rama (también tras `--`), `--all` y
  `--stale` con o sin `--dry-run`. Lee las marcas en el orden de
  `git config --get-regexp` (`reviewworkflow.` y después
  `reviewworkflowlocal.`). `--stale` olvida la local si no queda
  `refs/heads/<src>` y la remota según `ls-remote` y los fetch specs; un
  refspec ambiguo muere en Go con el texto del shell, aunque ya haya
  olvidado marcas anteriores. Los nombres raros se quedan en Go. La ayuda y
  los usos inválidos salen en Go, también fuera de un repo. `--saved` y
  `--draft` (`forget_modes.go`) también: con y sin rama, `--all`, `--dry-run`,
  borradores archivados y pinados, `--reviewed`, la sesión de comentarios y
  las notas de una comparación. Antes de borrar vuelven al shell un borrador
  que no es un archivo regular, ilegible, con bytes no cubiertos o con un
  tab en el título, y una sesión de comentarios ajena o inválida.
- **`preview`** (`preview.go`): whole, walk y step con `reviewstep=tip`, con
  o sin `--stat` (se puede repetir). El diff es el snapshot del índice
  contra el tip; sin cambios imprime la frase del shell. Fuera de
  `review/*` sale 2, sin prefijo `error:`, y el `fatal` de git queda en
  stderr. Un conflicto de merge, un `reviewresume=conflict` y la falta de
  `reviewsource` o `reviewtip` mueren en Go. El snapshot pasa por
  `inject.go` (`mktemp` y `cp -p`). Un repo anidado sin trackear no entra
  en el `--stat`. Antes del snapshot vuelven al shell un `reviewstep`
  numérico (el replay y `--3way`), metadatos de step que `loadStep` no
  acepta, y `GIT_*` puesto fuera de la raíz.
- **`compare <a> <b>`** (`compare_open.go`): abre la comparación en el
  checkout actual, whole, walk, `--no-walk`, `--keys` o `--step`
  (`reviewstep=tip`). El abort de esa comparación ya estaba en `compare.go`.
  Los rechazos (faltan revisiones, el mismo commit, árbol sucio, la rama ya
  existe, rango vacío, `--keys` sin entradas) salen en Go. `--sources
  --porcelain` lista los remotos como el awk del shell: salta un symref, usa
  el remoto configurado más largo, y un remoto configurado sale como
  `remote` y como `cached`. `--prepare --porcelain` de dos commits locales
  escribe `pending/<token>` y emite las ofertas y `comparison-prepared`.
  `--release` borra ese pending: un token que no es hex de 40 o 64 muere, y
  borrar uno ausente sale 0, como git. `--prepared=<token>` abre con los
  commits del manifiesto y, en el lugar, deja la ref de sesión en ese mismo
  pack. Un token inválido, ausente, ajeno o con la ascendencia cambiada
  muere antes de mirar el árbol sucio. `--prepare` con un selector `fetch:`
  lista y trae esa rama a una ref privada, sin mover el tracking ni
  `FETCH_HEAD`, y deja el mismo pending. `--draft` lee el borrador ya
  pinado (también si el selector guardado es `fetch:`) y no vuelve a traer
  el remoto. Antes de crear la rama vuelven al shell un `fetch:` que abre
  la comparación (sin `--prepare`), `--draft` junto a `--isolated` (el hijo
  reejecuta `compare --draft`), un checkout administrado, comentarios ya
  presentes, un lock, un envoltorio de inyección, shallow, grafts, refs de
  reemplazo y `GIT_*`. Compare deja `reviewstep` en `tip` o no lo escribe;
  una sesión numérica antigua no se abre en Go.

## Compatibilidad y fallos

Ante cualquier caso que no cubre, Go **no escribe nada** y ejecuta el verbo en
shell, que da su propio diagnóstico. En step, `status`, `next`/`prev` y `save`
vuelven al shell, sin haber escrito: `reviewstep` distinto de `tip` (el
checkout materializado, con bancos), metadatos o cursor ilegibles o fuera de
rango, un cursor cuyo valor decimal y octal no coinciden (`010`, `08`; `test`
es decimal y `$(( ))` es octal), un rango vacío o con forma inesperada y lo
que walk ya delega. También vuelven: un borrador legacy
guardado como carpeta, un marcador `review-checkout-origin` que no es un
archivo o cuyo origen no es un gitdir del mismo repositorio, un
cursor o metadatos de walk
fuera de rango (la recuperación del shell puede escribir), `-h` y los
argumentos inválidos. En
`save`, además: un retorno sin registrar (las dos claves vacías: el shell
busca el commit en el reflog) o un `reviewreturncommit` que ya no pela,
una rama de retorno abierta en otro worktree, la rama
guardada ya existente, un checkout anidado (submódulo poblado o repo sin
trackear) con cambios, cuyo guard rechaza el destino o que el destino
convierte en carpeta, archivo o quita (ver «Checkouts anidados»), refs de
reemplazo o grafts, un ignorado que chocaría con el destino, un borrador reclamado por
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
`review_cancel_open`. Desde un HEAD separado al abrir, `continue` reabre
`review/<src>`: no vuelve al commit. El `--detach` de ese commit es el undo
si el switch falla.

En `continue`, antes de cualquier escritura, vuelven al shell: step con
`reviewstep` numérico (el checkout materializado y sus bancos), un workspace
administrado, un tip o un `reviewsavedlower` que no resuelve,
un modo que no es whole, walk ni step, cero o varias reviews guardadas cuando
no se nombra una, un nombre desconocido o con comodines, `review/<src>` ya
activa, un conflicto de ranura entre nombres, una sesión de comentarios
ausente o inválida, un checkout aislado, un borrador legacy en carpeta o uno
que chocaría con el vivo, un checkout anidado que el guard rechaza o que el
tip convierte o quita, refs de reemplazo,
grafts, `core.useReplaceRefs=false`, un ignorado que el checkout del tip
pisaría, rutas con comillas o `~N` en Windows y las variables `GIT_DIR` y
afines. `-h`, `--` y una opción desconocida no entran a Go.

En las lecturas del panel, no entran a Go (el log queda vacío) `list` con un
argumento de más. La ayuda de `config` y una opción desconocida, que imprimen
el uso, entran y vuelven al shell. Si entra y no lo cubre, vuelve al shell:
`comments paths` sin review activa, en `list` humano una rama de review con el
nombre de un tag, en `config` con una rama un aviso de git al resolver un
nombre (`stderr` no vacío), un delta cuya marca no existe, un pliegue de la
base que da conflicto y un rango con rutas que git cita; un checkout
administrado con el marcador inválido, un borrador suelto enlazado o con bytes no cubiertos, una guía con sólo bytes altos, una base de fixes
con sintaxis de revisión (`~`, `^`, `@{…}`), una sesión de comentarios ajena o con un documento
huérfano, un Shared del repositorio enlazado, fuera de una carpeta
`.review` o en conflicto, un candidato de una identidad ambigua con el
manifest (o el de su resultado) mal formado, un
cursor de step como `000`, una review con `reviewworkspacefinish`, y un
`--context` que no tiene documentos.

En `abort`, antes de escribir, vuelven al shell: un finish en conflicto o con
undo (`reviewresume`, `reviewundohead`), que el verbo deshace, `reviewstep`
numérico, un retorno sin registrar o un `reviewreturncommit` que ya no
pela, la rama de
retorno en otro worktree, un marcador de checkout aislado inválido o de otro
repositorio, un checkout anidado que el guard rechaza o que el retorno
convierte o quita, refs de reemplazo, grafts,
`core.useReplaceRefs=false`, un ignorado que el checkout de retorno pisaría,
una sesión de comentarios ajena, un resultado de comentarios de compare
ilegible o inseguro, las variables `GIT_DIR` y afines, y un token fuera de una review. `-h`, un argumento de más y un nombre con
llaves, comodines o comillas no entran a Go. Después del lock, un fallo de
custodia imprime el mensaje del shell, suelta lo escrito y queda como
`go-error:`. Si la metadata de la review cambió con el lock tomado, borra lo
suyo y le pasa el verbo al shell.

En `start`, no entran a Go (el log queda vacío):
`--delta` con una base explícita (el shell la rechaza), `--from` junto con
`--delta` o una base explícita, `--keys`, `--workspace`, `--compare`,
`prepare` junto con `--step` o
`--no-walk`, `-h`, `--expect-state` y un argumento con llaves, comodines o
comillas. Después de un fetch que sí ocurrió, Go da el rechazo del shell. La nota de
que la rama local difiere va delante cuando las puntas no coinciden, salvo
en los que el shell muere antes: rama ausente, commit desconocido, review
ya abierta o guardada. Entran así sin base, base ausente, nada para
revisar, `--from` que no es ancestro o que es la punta, y un delta sin
previa, sin commits nuevos o tras un force-push. El árbol sucio se mira
antes del fetch y sigue en el shell (no en `--prepare`).
Si entra y no lo cubre, vuelve antes de crear la rama: Git sin
`--no-write-fetch-head` (el camino `review_fetch_legacy` queda en el shell),
en un worktree enlazado un refspec que escribe en una rama local, una
base o un `--from` relativo al checkout (`HEAD`, `main-worktree/…`,
`worktrees/…`) o un archivo suelto del gitdir fuera de `refs/`
(`custom/checkpoint`, `ORIG_HEAD@{0}` si el archivo existe: la vista no lo
copia), shallow, grafts, refs de
reemplazo, refspecs ambiguos o que excluyen la rama, otra clave del remoto
(`pushurl`, `tagopt`, `mirror`, `prune`, `promisor`; `uploadpack` se
conserva), `url.*`,
`extensions.*`, `transfer.*`, un `include` / `includeIf` con un submódulo
en la vista (el shell aplana un config por gitdir) o con un Git sin
`--show-scope` o sin `GIT_CONFIG_GLOBAL`, un remoto sin url, un delta o un
`--from` sin base o con una base que no resuelve en el remoto, un checkout
anidado que el guard rechaza o que la punta convierte o quita, un árbol
sucio (no en `--prepare`), un fetch que falla, un borrador con NUL o
ilegible, un lock de comentarios
tomado, un contexto de otro gitdir, un pliegue
de la base, checkout aislado o administrado, y las variables `GIT_DIR` y
afines y `GIT_CONFIG`. Con `include`/`includeIf`, `-c` o
`GIT_CONFIG_PARAMETERS`/`GIT_CONFIG_COUNT`, la vista del fetch se arma como
`review_view_config`: el config local aplanado en el de la vista, el global
y el de sistema en un `global-config` que sólo los aplica con `includeIf
gitdir:<vista>`, y los valores de línea de comandos en un archivo incluido
antes de los overrides; el fetch corre con `GIT_CONFIG_NOSYSTEM=1`,
`GIT_CONFIG_GLOBAL` apuntando a ese archivo y sin `GIT_CONFIG_PARAMETERS`
(`viewconfig.go`). Un fallo de fetch o un
remoto inexistente vuelven antes de escribir: el mensaje y el código son
los del shell, y no queda ref ni `FETCH_HEAD`. Una rama que el remoto no
anuncia la rechaza Go (`not found`), antes de la nota.
Tres de esos casos se miraron aparte y siguen en el shell a propósito. Un
selector relativo al checkout (`HEAD`, `@{upstream}`, `main-worktree/…`,
`worktrees/…`) se resuelve en la vista, que copia la topología de gitdirs
y worktrees: en el repositorio daría otro commit. Un archivo suelto del
gitdir (`custom/checkpoint`) tampoco se copia, y resolverlo en Go daría
`unknown commit` donde el shell lee la pseudo-ref. Con `extensions.*`
(`worktreeConfig`, reftable, worktrees enlazados con config propia) el
shell arma otra vista según el formato del repositorio, y Go no la
reproduce.
`start` no toma el lock de custodia: la sesión que abre es nueva y el
directorio del lock no queda. El log de un `start` que entró dice `go:
start`, `fallback: start: …` o `go-error: start: …`.

En `finish`, no entran a Go (el log queda vacío): `--porcelain` suelto,
`--force`, `--resume`, `--workspace` combinado con otra opción o con un
`<dir>` que tiene `.`, `..`, llaves, comodines o comillas, `--abort --force`,
`-h` y un argumento con llaves, comodines o comillas. Si entra y no lo cubre, vuelve antes de
registrar el undo: `--update-source` con el origen que no está detrás de la
punta, ausente o abierto en otro worktree (también en un checkout
administrado), un cierre a workspace pendiente, un `reviewstep` numérico, `review-fixes/<src>` ya existente, un checkout
aislado, submódulos o un repo anidado, refs de reemplazo, grafts, shallow,
`core.useReplaceRefs=false`, un ignorado que el checkout pisaría antes de
escribir, una sesión de
comentarios ajena o mal formada, un segundo finish del mismo contexto con la
ref de revisiones ya existente o con el manifest del resultado anterior mal
formado (sin eso, el finish encadena el resultado anterior como
`previous_result` y el puntero se publica sólo si nadie lo cambió, como
`comments_publish`), un `.review/comments.md` distinto de la base de Shared
cuando el checkout puede convertir fines de línea (atributos `text`/`eol` o
`core.autocrlf`: la comparación línea a línea es el `awk` del shell, que
`comments-delivery-eol.bats` intercepta; sin conversión posible, la entrega
que no coincide queda pendiente en Go como en el shell), un `finish --abort` cuyo local retenido fue
borrado o cuya preparación ya no es ni la frontera ni el documento retenido,
y las variables `GIT_DIR` y afines. En `finish --abort`, además: un undo
con paso, un `--update-source` cuyo origen ya no está en la punta, está
abierto en otro worktree o no llegó a moverse, el abort
de un finish a workspace con journal de la rama de origen
(`reviewworkspacesourceundo`, de `--onto-source`) o cuya salida es un
worktree enlazado, un resultado anterior que no es de este contexto o es de
esta misma sesión (el abort de un segundo finish vuelve el puntero a la
generación anterior, con el candidato y la relectura de `comments_replace`,
también en un checkout administrado), varios finish pendientes que la salida registrada no desempata (el
shell los lista), `review/<src>` borrada o abierta en otro worktree, la rama
del finish borrada o con commits nuevos, un finish parado en un conflicto
(sin salida registrada) y una entrega de Shared del repositorio hecha en otra
rama (el shell la recupera con `cat-file`). El trap del
shell sólo suelta el lock: una vez escrito el undo, un error lo conserva,
imprime el mensaje del shell y queda como `go-error:` (no se reejecuta el
verbo). El destino de Shared que cambia durante el switch es de ese tipo: el
undo ya está, y Go no vuelve a lanzar el verbo. Si la metadata cambió con el
lock tomado, antes de ese undo, se suelta el lock y sigue el shell.

En `walkthrough draft`, antes de escribir, vuelven al shell: `--build` dentro
de una review cuando no hay sesión que publicar (crearía un commit con la
fecha de ahora), una guía
de redacción en vigor o presente con el consejo prendido, un borrador
archivado con el consejo prendido, un corte `reviewrangefrom` que la sesión
no vacía (`el rango tiene un corte`), un checkout aislado, `--start-prepared` dentro de una review, un
manifiesto con shallow, grafts o refs de reemplazo (los ancestros los firma el
shell), NUL o una ruta
citada en el diff, un número de más de 15 dígitos, un formato de objeto que
no es sha1 ni sha256, y las variables `GIT_DIR` y afines. Desde el
10/12/2026 la guía y el borrador archivado ya no vuelven: sólo una guía
ambigua o ilegible, una guía en línea (`--stdout`) con CR, NUL o UTF-8
inválido y un symlink colgado. Con `--delta` vuelven una marca de revisión
que git no resuelve y una base que no se puede plegar. En `init`, `build` y
`guide` vuelven un checkout sin raíz de trabajo, una base que empieza con
`-`, un `.review` que no es carpeta y un walkthrough que no es archivo
regular. La ayuda, `--compare` con `--local`, `--offline`, `--delta` o
`--base`, y un argumento con `@{…}`, `*` o comillas no entran. Un `mv` que falla después de publicar la ref deshace
esa ref y queda en `go-error:`.

En `comments`, no entran a Go (el log queda vacío): un subcomando
desconocido, `-h`/`--help`, `--` y, en `add`, el editor (ni `--text` ni `--stdin`). En
Windows, un argumento que MSYS ya convirtió (U+FFFD o el área U+F0xx) tampoco.
Si entra y no lo cubre, vuelve al shell antes de escribir, con la stdin que
ya leyó: texto, documento o blob con NUL, UTF-8 inválido (gawk avisaría) o
`CR CR LF` (el modo texto de Windows se comería un CR); una coordenada no
ASCII o con `:`; una ruta que awk compararía como número; un `diff` o un
`check-attr` con avisos en stderr; un archivo del trabajo que es un enlace o
especial; `.review/comments.md` que no es un blob; refs de reemplazo o
reftable; un marcador de checkout aislado inválido o de otro repositorio;
una review con `reviewworkspacefinish` o que
no es `review/*` activa; un nombre de rama ambiguo; una sesión provisional con más que
su `manifest`; `TMPDIR` que no es un directorio; las variables `GIT_DIR` y
afines; y cualquier envoltorio de prueba que no sea del lock, el candidato o
el rename (`git`, `cp`, `rm`, el temporal del texto, o cualquiera mientras se
crea la sesión). Una vez escrito (la sesión nueva o el candidato), un error
imprime el mensaje del shell, suelta el lock y queda en `go-error:`; el
candidato se conserva, con el texto del shell (`candidate preserved at
…`). Los demás subcomandos siguen la misma regla; además vuelven al shell con
un documento de bytes inválidos, un `--context` sin documentos, un Shared del
repositorio en conflicto y cualquier herramienta falseada por la prueba que no
sea `mkdir`, `mktemp`, `cp` o `mv`.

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

`clean`, `forget`, `preview` y `compare` siguen la misma regla: lo que no
cubren vuelve al shell antes de escribir. En `clean` eso es el cierre con
journal, el checkout enlazado al origen, la vuelta por reflog, republicar
comentarios, una comparación con undo, un `reviewstep` numérico que se
borraría y un nombre que el shell parte. En `forget`, un borrador que no
se lee como archivo de texto y una sesión de comentarios ajena. En
`preview`, el step numérico. En `compare`, un `fetch:` que abre la
comparación y `--draft` junto a `--isolated`. `--sources`, `--prepare`
(local y con `fetch:`), `--draft` de un borrador ya pinado, `--release`,
`--prepared`, `--workspace` y `--isolated` sin `--draft` ya están en Go. La
ayuda y los rechazos de argumentos salen en Go.

## Validación

- `parity-status.sh`: 19 escenarios de `status --porcelain`. Los de step cubren
  el principio, el medio y el final del rango, un subdirectorio, un cursor
  fuera de rango, `reviewstep` numérico y `compare --step`.
- `parity-nav.sh`: 43 casos de `next`/`prev`. Los de step cubren `--porcelain`,
  `--expect-state` válido y distinto, los dos extremos y el medio, la salida
  humana, un subdirectorio y un fallback. Compara stdout, stderr, el código
  de salida y el `.git/config` que queda, contra el shell.
- `parity-clean.sh`: 50 casos de `clean`. Review abierta, guardada y con
  `review-fixes`; cada opción; con y sin rama; rama inexistente; comentarios
  locales y compartidos; delta; undo; checkout administrado; worktree
  enlazado; desde otra rama y desde un subdirectorio. El cierre a workspace
  cubre la carpeta ya borrada, la salida cerrada, el conflicto, el checkout
  administrado retenido y la vuelta al inicio. El step numérico que sólo se
  salta queda en `go`; el que se borraría, el cierre con journal, el cierre
  hacia el origen y un nombre con glob o espacio vuelven al shell.
- `parity-forget.sh`: 67 casos de `forget`. `--delta` (rama puntual, `--`,
  `--all`, `--stale` con y sin `--dry-run`, nada que olvidar, marcas viejas
  y vigentes, nombres con barra, `+`, acento y `..`). `--saved` y `--draft`
  con y sin rama, `--all`, `--dry-run`, borradores archivados y pinados,
  `--reviewed`, comentarios guardados y los rechazos.
- `parity-compare.sh`: 37 casos de `compare <a> <b>`. Whole, `--step`,
  `--no-walk` y `--keys`; refs inexistentes, el mismo commit y sin historia
  común; árbol sucio; review o compare ya abierta; HEAD separado; tag,
  remoto de seguimiento y `HEAD~1`; después `abort` sobre la comparación
  abierta por Go. `--sources`, `--prepare` local, `--release` y `--prepared`
  (vigente, ajena, liberada, vencida, ya usada, con árbol sucio, isolated, y
  dentro de una comparación) quedan en Go. `--prepare` con `fetch:` (remoto
  igual o movido, fetch que falla, sin porcelain, dentro de una comparación,
  los dos extremos y la misma rama) y `--draft` (apertura, sin walk,
  porcelain, ausente, dentro de una comparación, selector inválido) también.
  Un `fetch:` sin `--prepare` vuelve con `selector fetch`. El id de
  sesión, la ref de sesión del pack y la ruta del checkout aislado se normalizan.
- `parity-preview.sh`: 27 casos de `preview`. Whole, walk y step con
  `reviewstep=tip`, con y sin `--stat`, sin cambios, con correcciones, un
  repo anidado, fuera de una review, en un checkout administrado. El step
  numérico vuelve al shell.
- `parity-save.sh`: 47 casos de `save` (16 de la respuesta porcelain). Los de
  step cubren la salida humana, `--porcelain`, `--expect-state`, el cursor al
  principio y en el medio de un rango de tres commits, un subdirectorio, un
  comentario local y `reviewstep` numérico, que sigue en el shell. Con un
  submódulo poblado: walk, `--porcelain`, whole, step, un subdirectorio, el
  gitlink staged, el hijo en la punta, `submodule.recurse`, un hijo con
  cambios (al shell) y un submódulo junto a un repo anidado sin trackear
  (que ahora sigue en Go). HEAD separado al abrir (walk, whole, step,
  ignorados que no chocan, un submódulo y un checkout administrado que
  además tiene `reviewreturncommit`) vuelve con `switch --detach`. Siguen
  en el shell un ignorado que chocaría, un commit de retorno que no pela y
  las dos claves de retorno vacías. Un `post-checkout` que falla al volver
  es `go-error`. Compara,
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
  guardadas; un HEAD separado al abrir, que reabre `review/<src>`; y los fallbacks de token distinto, step numérico, ninguna review
  guardada, una review ya activa y un borrador que chocaría. Con un
  submódulo que la review movió: walk, whole `--porcelain`, step y
  `submodule.recurse`, y un hijo con cambios (al shell). Compara lo mismo
  que `parity-save.sh`.
- `race-continue.sh`: las mismas 7 carreras, sobre una review ya guardada. La
  falla entra en el segundo `config --null`, que es la relectura de custodia.
  Para que la escritura del destino ocurra, el caso vacía antes las tres
  claves de comentarios que `save` deja en `review/<src>`.
- `parity-panel.sh`: las cuatro lecturas del panel. Sin reviews; review activa
  whole, walk, step y compare; reviews guardadas con y sin borrador;
  `review-fixes` y un `finish` pendiente; remotos con ramas; guías y
  walkthrough del autor presentes y ausentes; borradores sueltos (heredados,
  en `.names`, vacíos, completos con y sin marca de revisado, con la marca
  del otro sabor, a medias, con heads-up, de compare con y sin punta, con
  BOM y CRLF, con NUL y enlazados); sesión de
  comentarios con local y shared, vacía, mal formada y con metadata; varios
  contextos, `--all` y `--context` válido e inválido; sesión legacy sin las
  tres claves; un tag que choca con `review-saved/*`; desde un subdirectorio;
  y las formas que quedan en el shell. En cada estado corre además el `list`
  humano y `config --porcelain --offline feature`.
  Compara stdout, stderr, el código y el prefijo del log. Como son lecturas,
  `status --porcelain=v1 -uall`, HEAD y `git config --local --list` tienen que
  quedar iguales.
- `parity-config.sh`: 294 casos. `config` leyendo, escribiendo (con la
  config tomada, claves repetidas, valores vacíos) y con cada rechazo; las ocho
  lecturas porcelain de una rama sin remoto, con remoto, con y sin marcas de
  delta, tras un force-push, sin base, con la base por SHA o plegada, con el
  borrador en diez estados, el rango pinado y el walkthrough del autor;
  `--compare` por rama, SHA, expresión o id, con borrador propio, de la rama,
  atrasado o alterado; fuera de un repo; el `list` humano con todos los modos,
  guardadas, huérfanas y `review-fixes`; y todo en un checkout administrado.
- `parity-abort.sh`: whole, walk y step con `reviewstep=tip`, cada uno humano
  y con `--expect-state` válido y vencido; comentarios local y shared; un
  subdirectorio; árbol sucio; delta anterior; hojas anidadas de edits que se
  conservan; `reviewworkspacepath` en el lugar (suelta el HEAD); fuera de una
  review (otra rama, HEAD separado, rama sin commits, un subdirectorio); el
  retorno a un `reviewreturncommit` que pela (walk, whole, step, ignorados
  que no chocan, administrado y tras un `continue`); y los
  fallbacks (step numérico, retorno sin registrar o commit que no pela, otro worktree, repo
  anidado, compare, fuera de una review con token). También `@{…}`, `*` y
  comillas, que no entran a Go. Compara lo mismo que `parity-save.sh`.
- `parity-managed.sh`: dentro de un checkout administrado (`start
  --isolated`): `status --porcelain` en walk, whole y step y con borrador del
  revisor; `next`/`prev` (humano, `--porcelain`, `--expect-state`, step);
  `comments paths`, `comments status` y `comments add` sobre una sesión del
  gitdir de origen; `save` y `abort` en los tres modos, con `--expect-state`
  válido y vencido, desde un subdirectorio, con comentarios y con borrador;
  `save --porcelain` (`go+reply-shell`); un gitlink en el índice o un repo
  anidado (en Go, con las exclusiones del snapshot); un marcador que nombra otro
  repositorio o que es una carpeta (al shell); y que el `continue` de una
  review administrada sigue en el shell. El `finish` administrado lo compara
  `parity-wsfinish.sh`.
- `parity-wsfinish.sh`: el `finish` de un checkout administrado (walk, whole,
  step, sin ediciones, un archivo borrado, desde un subdirectorio,
  `--expect-state` válido y vencido, comentario local, Shared con y sin
  código, step con Shared, `--workspace <dir>`, remoto relativo y push URL
  propia, una corrección que choca con el Shared y queda pendiente),
  `finish --workspace [<dir>]` en el lugar (los tres modos, subdirectorio,
  comentarios) y el `finish --abort` de esos cierres (con y sin
  comentarios, en el lugar, con la salida borrada, de un cierre pendiente y
  después de un finish de Go). También los fallbacks: repo anidado,
  `--onto-source` y su abort, destino existente o dentro del repo, un cierre
  pendiente, y `--workspace ../out`, que no entra. Compara el repo de
  origen, el checkout administrado y la salida entera (HEAD, refs, config,
  índice, árbol, la cola de `review-workspace-finish` con el árbol y el
  padre de cada corrección, y los objetos). El id de la corrección, los
  marcadores de conflicto y el lease de comentarios llevan la fecha de
  «ahora»; `finish.XXXXXX` y `source.XXXXXX` se normalizan.
- `race-wsfinish.sh`: cinco carreras de custodia con un `git` falso, cada una
  con el shell y con Go desde la misma copia: `pack-objects` de la cola
  falla, `index-pack` de la repetición falla (salida retenida y pendiente),
  el Shared cambia durante el `fetch` (la salida queda pendiente), y en el
  abort fallan el `config --unset-all` de `reviewworkspacefinish` o el
  `update-ref -d` de la ref de undo. Compara el código, el stderr, las
  claves, la cola en el gitdir, los locks, la entrega y la salida. Sólo en
  Linux. Compara la salida, el código y el
  estado de los dos checkouts (HEAD, refs, índice, status, archivos, config
  y los comentarios y borradores del gitdir de origen).
- `race-abort.sh`: tres carreras de la custodia de `abort` (otro dueño, una
  lectura que falla y otra metadata cambiada), inyectadas en el segundo
  `config --null`. Sólo en Linux.
- `parity-start.sh`: `--prepare` y la apertura en whole, walk y step, con y
  sin walkthrough, con consejo apagado, con marca previa, desde un
  subdirectorio, `--prepare --base`, un walkthrough que no aplica, y un
  `post-checkout` que falla con el árbol limpio y con el árbol ensuciado por
  el hook. `--delta` (y `-d`) en walk, whole, step, `--prepare`, sin
  walkthrough, con consejo apagado y desde un subdirectorio. El borrador del
  revisor en walk, step, `--no-walk`, desde un subdirectorio, sin
  walkthrough del autor, que no aplica, vacío (con y sin walkthrough del
  autor, en step, con `--delta`, consejo apagado) y sólo con espacios.
  Con `--prepare`: el que aplica (sin fila de draft), vacío, sólo espacios,
  el que no aplica, `tip` al día y de otra punta, un directorio en el lugar
  del archivo, NUL (`fallback: start: borrador con NUL`) y el
  `--prepared=` posterior, con el token escrito por Go, por el shell o por
  los dos. Un `.review/comments.md` en la punta: manual (walk, step, `--no-walk`,
  `--prepare`, sin walkthrough, con `--delta`), con marcador portable (walk y
  step), con un marcador inválido, heredado igual de la base y un marcador
  heredado con prosa nueva. Contextos de reviews anteriores (preparados con
  el shell): uno que continúa con la misma punta (walk, step, `--prepare`) y
  con una punta nueva, uno con resultado retenido tras `finish` y `clean
  --keep-fixes` (walk y step), dos que continúan (ambiguo), uno tras un
  force-push, uno de otra rama, y un contexto con un `comments.md` nuevo.
  Los rechazos de `--offline` (rama ausente, inválida o de review, review
  activa o guardada, sin base, nada para revisar; delta sin revisión previa,
  sin commits nuevos y tras un force-push; `--from` desconocido, ajeno o en la
  punta). HEAD separado (walk, whole, step, `--prepare`, con submódulo; un
  `post-checkout` que falla es `go-error`). Los fallbacks de antes de escribir (sucio,
  borrador con NUL, lock de comentarios tomado, contexto de otro
  gitdir) y los que ni entran (red, `--delta` con base
  explícita, `@{…}`, `*`, comillas, `-h`,
  `--expect-state`). La base explícita al abrir (`--base`, `--base=`,
  posicional, `feature~1`; walk, step y `--no-walk`). Checkouts anidados (`deps/child` poblado, que la punta
  avanza): walk, step, `--no-walk`, `--prepare` y desde `src/`; con
  `submodule.recurse` (walk, step, un ignorado del hijo sin choque y uno que
  choca, un hijo con cambios bajo `diff.ignoreSubmodules=all`); el commit
  del submódulo ausente con y sin recursión (`go-error` y `go`); el
  submódulo que la punta quita, con y sin recursión; un archivo que lo
  reemplaza; y un repo ignorado `vendor/lib`. El estado suma el HEAD, las
  refs y el reflog del gitdir del módulo y `submodule status --recursive`.
  Normaliza el id de sesión, el de contexto, `created` y
  el commit del rango (su fecha es «ahora») antes de comparar el estado.
  `--prepared` (token inválido o ausente, junto con `--prepare`, con árbol
  sucio, vigente, preparado por el shell o por Go, ajeno, de otro modo,
  liberado, vencido y ya usado; también `--isolated`) queda en Go.
- `parity-start-net.sh`: lo de arriba con red, más `remote.uploadpack` en el
  config local y por `include.path` (también `--prepare`; la ruta del
  wrapper va entre comillas, con un espacio, y en Windows con `cygpath
  -am`), un uploadpack que falla (`fallback: start: ls-remote`), `pushurl`
  (`fallback: start: remote.pushurl`) y el borrador de `--prepare` (el que
  aplica, vacío, NUL y el `--prepared=` cruzado entre Go y el shell).
- `parity-finish.sh`: whole, walk y step con `reviewstep=tip` (el cursor en
  el medio), cada uno humano y con `--expect-state` válido y vencido;
  `--onto-source` en los tres modos; comentarios local y shared; sin
  ediciones, archivo borrado y archivos nuevos; desde un subdirectorio;
  consejo apagado; `finish --destinations --porcelain` en los dos órdenes;
  `finish --abort` después de un finish del shell (también con comentarios y
  tras `--onto-source`). `--update-source` en walk, whole y step, con
  `--expect-state`, sin ediciones, desde un subdirectorio y con comentario
  local y shared; su `finish --abort` desde la rama de origen, desde la
  review y desde otra rama. Los fallbacks (workspace, step numérico, repo
  anidado, `review-fixes` ya existente, compare, fuera de una review,
  `--update-source` con el origen en la punta, ausente, divergente o abierto
  en otro worktree, el abort de uno cuyo origen recibió un commit o está en
  otro worktree, un ignorado que choca antes de escribir). Dos casos de
  después del commit de sesión: un ignorado que aparece en ese commit (el
  mensaje lleva la ruta) y `--onto-source` cuando el origen ya no está en la
  punta. Los que ni entran (`-h`,
  `--force`, `--resume`, `--workspace`, `--abort --force`, `@{…}`, `*`,
  comillas, `--porcelain` suelto). `finish --abort` de una review abierta
  con HEAD separado vuelve a `review/<src>`, igual que el shell. Normaliza el id de generación, la fecha
  del lease de revisiones y el `finish.XXXXXX` de un finish aislado.
- `parity-worktree.sh` (36 casos, nuevo): `start` desde un worktree enlazado
  (`$R/wt`, en la rama `other`). Offline: walk, `--no-walk`, step, prepare,
  base explícita, `--from`, subdirectorio, sin walkthrough, borrador del
  revisor (también sólo en el principal), la fuente abierta en el
  principal, marca previa, `--delta`, `.review/comments.md` en la punta y un
  contexto anterior. Con red contra un bare: walk, step, prepare, `--from`,
  base `refs/worktree/…` propia, refs empaquetadas y una rama local
  distinta. La ref por worktree del principal, que este checkout no ve, la
  rechaza Go después del fetch (`not found`). Fallbacks: base `HEAD`,
  `main-worktree/` y `worktrees/`, un archivo suelto del gitdir
  (`custom/checkpoint`, `pseudo-ref del gitdir`) y un refspec hacia
  `refs/heads/main`.
  Desde el principal con un enlazado presente: walk, step, la fuente abierta
  en el enlazado, con red y prepare con red. Además la review abierta en el
  principal, el árbol sucio (fallback), HEAD separado (en Go) y las llaves
  (no entran). El estado suma la config común y, por checkout, HEAD, refs,
  índice, status, archivos, comentarios, borrador y restos del gitdir.
  Normaliza los ids de sesión y contexto, `created` y el nombre al azar de
  la vista del shell en los errores de fetch.
- `race-finish.sh`: las tres carreras de la custodia (otro dueño, una lectura
  que falla y otra metadata cambiada), en el segundo `config --null`. finish
  no borra `review/<src>` ni la sesión. Si la metadata cambió, el shell
  termina y HEAD queda en `review-fixes/<src>`. Sólo en Linux.
- `parity-draft.sh`: esqueleto nuevo y actualización (entra y sale un archivo),
  `--force`, `--stdout`, `--porcelain`, `--offline`, `--local`, con red contra
  un bare local, desde un subdirectorio y desde dentro de una review (offline
  y con red). `--build` del guardado, de `--from` archivo, de `--from -` y de
  un archivo CRLF que normaliza igual. Errores de validación: ruta repetida,
  archivo fuera del rango, archivo que falta, entrada `?.`, comentario why
  sin llenar, heads-up sin llenar, `> key` con valor, encabezado mal formado,
  sin entradas, `--from` vacío o ilegible, sin borrador. Un porqué vacío y el
  mismo número en archivos distintos salen 0. `--delta` (offline, `--local`,
  con red, `--stdout`, `--porcelain`, `--force`, sobre un borrador del PR
  entero, `--build` con una entrada del PR fuera del delta, sin base, sin
  revisión previa, sin commits nuevos, tras un force-push, con la base
  mezclada y dentro de una review abierta con `--delta`). La guía con texto y
  vacía y el borrador archivado entran a Go. `--start-prepared` y la ref
  pinada (27 casos: token inválido, sin ref, de otra rama o de otro modo, la
  punta movida, el corte con y sin base, `--build`, `--delta` con la marca
  movida y con red) y `--compare` (33 casos: dos revisiones, un borrador
  existente, `--prepared=`, `--build`, la copia del borrador de la rama,
  selectores e ids que no valen y dentro de una comparación abierta). La ayuda, `@{…}`,
  `*` y comillas no entran. `GIT_DIR`, una marca inválida y `--build` dentro
  de una review offline vuelven al shell antes de escribir.
- `parity-walkthrough.sh`: `init` (nuevo, `--porcelain`, `--stdout`,
  `--base` con tag, sha o desconocida, sin base, desde un subdirectorio, con
  el consejo apagado, existente, `--force`, actualización con entradas que
  entran y salen, sobre el walkthrough del fixture, árbol sucio, sin cambios,
  HEAD separado, sin ancestro común, base en el remoto, walkthrough
  superado), `build` (`--check`, `key`, `--from` archivo y `-`, CRLF, árbol
  sucio, deriva, errores de validación, anclas viejas), las notas de guía
  (equipo, propia, las dos, vacía, larga, con CR y con NBSP), borradores
  archivados (huérfano, reclamado y no), `guide` (`--team`, `--delete`,
  existente, faltante, desde un subdirectorio y dentro de una review) y las
  formas que no entran. Aísla `XDG_STATE_HOME`.
  Compara stdout, stderr, el código, el prefijo del log y el estado, borrador
  incluido, byte por byte.
- `parity-comments-add.sh`: 135 casos de `comments add` (122 en Go, 7 que
  vuelven al shell y 6 que no entran). El primer comentario (crea contexto y
  sesión) y los siguientes; `--text` y `--stdin`; `--porcelain`; local y
  shared; `--context`, `--use-context` y `--new-context` (los que coinciden,
  no existen o chocan con cambios), `--expect-context` (también por la pista
  del lock), `--expect-document`; ruta sola, lado, una línea, rango, columnas
  (con acento y fin de línea), base y head, `--base`/`--head`,
  `--base-path`/`--head-path` codificados, `--unversioned`, un archivo del
  trabajo cambiado y otro que sólo difiere en CRLF; step (antes y después de
  `next`), `--no-walk`, compare, la semilla de `.review/comments.md` del tip
  con y sin marcador portable, desde un subdirectorio, fuera de una review y
  fuera de un repo. Errores: opción repetida, opciones excluyentes, valor que
  falta o vacío, token inválido, argumento de más, `--base` sin `--head`,
  líneas y columnas inválidas o fuera del blob, referencia corta o
  inexistente, ruta absoluta, con `..` o con tab, encabezado, fence o HTML
  abiertos en el texto o en el documento. Texto y argumentos con `@{…}`, `*`,
  comillas, acentos, `$`, barras y saltos de línea. Al shell: ayuda, `--`,
  otro subcomando, el editor, NUL, bytes inválidos o `CR CR LF` en la stdin o
  en el documento, y `GIT_DIR`. Compara stdout, stderr, el código, el prefijo
  del log y el estado (config, árbol, índice y cada archivo de
  `review-comments/` byte por byte). Cuando el caso crea el contexto y la
  sesión, sus ids, la hora de `created` y los tokens que dependen de ellos
  (revisiones y guards) se normalizan, y además se exige que la respuesta
  `--porcelain` de Go sea el `comments status --porcelain` y el guard de
  `status --porcelain` que el shell da sobre lo que Go escribió.

- `parity-comments-write.sh`: 218 casos de `init`, `delete`, `renumber`,
  `save`, `prepare`, `entries`, `diff` y `status`. Review abierta, terminada,
  guardada y borrada; comparación abierta, cerrada y retomada (con el Shared
  retenido y su fuente igual, cambiada o en conflicto); entrega pendiente con
  el destino ausente, igual o ajeno, aplicada y deshecha con `finish
  --abort`; documentos escritos a mano (metadatos rotos o repetidos, fences,
  HTML abierto, BOM, CRLF, sin LF final, vacíos, bytes inválidos); el marcador
  portable con `--new-context`; el Shared del repositorio; guards vigentes y
  vencidos; el contexto tomado; y los rechazos del parser. Compara lo mismo
  que `parity-comments-add.sh`, con los documentos enteros y las refs que
  retienen revisiones por padres, árbol y asunto.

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

El 08/12/2026, ya con `abort` y `start`, `parity-abort.sh`, `parity-start.sh`,
`parity-status.sh`, `parity-nav.sh`, `parity-save.sh`, `parity-continue.sh` y
`parity-panel.sh` dieron 0 fallas en Linux. `race-abort.sh`, `race-save.sh` y
`race-continue.sh` también, en Linux. En Windows (Git Bash) abort, status,
nav, save, continue y panel dieron 0 sobre el binario que ya tenía `abort` y
`start`. El deshacer de un `switch` fallido se agregó después y sólo corre
en `start`; `parity-start.sh` con ese binario dio 0 en Linux y en Windows,
incluidos los dos `post-checkout`. `start` no tiene carrera: no toma el lock.
Un humo `BENCH_ONLY=abort` y `BENCH_ONLY=start` (n=1, en Linux) imprimió
salidas idénticas; los tiempos de Windows están en la tabla de arriba.

El 08/12/2026, ya con `finish`, `parity-finish.sh` dio 0 fallas en Linux y en
Windows (Git Bash). `race-finish.sh` dio 0 en Linux; en Windows sale 2, porque
Go no puede lanzar el `git` falso. En Linux, sobre el mismo binario,
`parity-status.sh`, `parity-nav.sh`, `parity-save.sh`, `parity-continue.sh`,
`parity-panel.sh`, `parity-abort.sh`, `parity-start.sh`, `race-save.sh`,
`race-continue.sh` y `race-abort.sh` también dieron 0. Tras el ajuste del
abort de comentarios y del destino que cambia durante el switch, se
repitieron sobre ese binario: en Linux las ocho paridades y las cuatro
carreras dieron 0; en Windows (Git Bash) las ocho paridades dieron 0 y las
cuatro carreras salieron 2. Un humo `BENCH_ONLY=finish` (n=1, en Linux)
imprimió salidas idénticas; no está en la tabla de tiempos.

El mismo día, en una segunda pasada de `finish`, la clave del solapamiento
pliega `a-z`. Con `core.ignorecase` el shell corre `toupper` de awk con
`LC_ALL=C.UTF-8`, y el resultado sobre bytes no ASCII depende del awk (gawk,
el de Git for Windows, pliega é en É; mawk y busybox no). Por eso, con rutas no
ASCII, Go compara con los dos plegados: si dan el mismo choque (o ninguno) sigue,
y si difieren el caso no está cubierto (al shell antes de escribir; después del
commit de sesión, `go-error`). Así un `café.txt` del árbol ya no manda el finish
al shell en Windows. `parity-finish.sh` suma el ignorado que aparece en el commit de
sesión (`go-error`, con la ruta `src/f3.txt`) y el `--onto-source` cuyo origen
se mueve en ese commit (las dos líneas del shell, también `go-error`). En
Linux las ocho paridades y las cuatro carreras dieron 0 sobre ese binario. Con el doble plegado, el binario final volvió a dar 0 en las ocho paridades de
Linux y de Windows y en las cuatro carreras de Linux, y `run-bats.sh` dio 1793/1820
con las 27 fallas conocidas.
En Windows (Git Bash) las ocho paridades también dieron 0. En
`parity-finish.sh`, «con ignorados que no chocan» quedó en `go` y el choque
de antes de escribir en `fallback: el destino pisaría un archivo ignorado`.
El stub de esas ocho es el de después del pliegue `a-z` y de antes de que la
barrera del gancho pasara a un proceso hijo: ninguna paridad define las
variables del gancho, así que ese tramo no corre. Las 16 pruebas, la suite y
las corridas de Linux usan el binario con la barrera en un hijo.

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

En el repo de `parity-status.sh` con walkthrough (una rama `feature`), el
mismo método, invocando `sh "$BIN/git-review"` para que el `git` falso vea
las llamadas. El `abort` se cuenta después de un `start --offline` del shell
que no entra en la cuenta:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `start --offline` (walk) | 91 | 36 |
| `start --offline --no-walk` | 77 | 32 |
| `start --offline --step` | 93 | 42 |
| `start --prepare --offline` | 34 | 17 |
| `start` (walk, remoto local) | 134 | 52 |
| `start --no-walk` (remoto local) | 120 | 48 |
| `start --step` (remoto local) | 136 | 58 |
| `start --prepare` (remoto local) | 71 | 29 |
| `abort` | 32 | 11 |

Las cuatro filas con red son del 08/12/2026, en el repo de `parity-status.sh`
con walkthrough y un bare local como `origin`. El shim es un `git.exe`: en
Windows `LookPath` no ejecuta un `git` sin extensión, y con ese script Go
contaba 0. El shell da el mismo 134 con los dos shims. Las cuatro salieron 0.
El fetch de la vista, medido aparte en un repo más chico, eran 40 de las 119
llamadas del `start` completo en shell (~4,3 s de ~12 s): por eso el fetch fue
a Go y no a un `sh` híbrido, que se habría quedado con esa vista.

El mismo método, con `trace-finish-count.sh`, después de un `start --offline`
que no entra en la cuenta. El finish tiene una edición, un archivo nuevo y
uno sin trackear. `--abort` deshace un finish del shell. El comentario es uno
local, general:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `finish` | 79 | 33 |
| `finish --destinations --porcelain` | 11 | 3 |
| `finish --abort` | 76 | 33 |
| `finish` con un comentario local | 92 | 34 |

Go junta la lectura de config, el `rev-parse` y las refs en tres procesos
antes de escribir. El undo de índice y árbol sale de un solo `update-ref
--stdin`. El id del blob de un comentario lo calcula en proceso, sin
`hash-object`.

El mismo método, con `trace-draft-count.sh`, fuera de una review, en el repo
de `parity-status.sh` con walkthrough del autor y el consejo prendido. El
`--build` parte de un borrador ya lleno. Las dos de Go quedaron en `go`:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `walkthrough draft --offline` | 24 | 10 |
| `walkthrough draft --build --offline` | 22 | 10 |

El esqueleto junta gitdir, toplevel, formato y HEAD en un `rev-parse`, la
config en un `--null`, la punta y la base en un `^{commit}` cada una, un
`merge-base`, el tipo del límite, el `diff --name-only`, el `cat-file -e` del
sidecar y dos `show-ref` de la ref de borrador. No pliega (el límite ya es el
merge-base) y el id de la identidad sale en proceso, sin `hash-object`. El
`--build` cambia el `cat-file -e` por el `--batch-check` de las anclas y
mira las dos refs antes de armar el rango. El shell pela cada oid en dos
pasos y suma los `merge-base` del pliegue.

El mismo método, con `trace-comments-add-count.sh`, en Linux, en una review
walk recién abierta (`start --offline`, que no entra en la cuenta). Salvo la
primera fila, la sesión ya tiene un comentario local. Las cinco de Go quedaron
en `go`:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| primer comentario (`--document local --text`, crea la sesión) | 48 | 15 |
| `--document local --text` | 28 | 9 |
| `--document local --porcelain --text` | 30 | 9 |
| `--document shared --text` | 26 | 9 |
| rango con columnas (`--path --side head --start-line --end-line --start-column --end-column`) | 35 | 11 |

Cada relectura del estado (antes del texto, con el lock y justo antes del
`mv`) es un `rev-parse` con siete datos y un `config --null`; el primer
comentario suma la de después de crear la sesión y las tres escrituras de
config. La base del rango (`^{commit}` y `merge-base`) se pide una vez y se
reutiliza en las relecturas, porque sus argumentos son OID completos. Los
tipos de base y head y los nombres de la ruta en los dos lados salen de un
`cat-file --batch-check`; la semilla y el marcador del tip, de un
`cat-file --batch`. Un rango suma el `diff --name-status` de los renombres y
el `cat-file blob`. Los hashes (guards, contexto, sesión, revisión) son en
proceso.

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

Otra corrida del mismo día, ya con `abort` y `start`, dio 1792/1820 (código
1); la de verificación, 1793/1820, porque `performance.bats` 990 pasó. En el log: 1825 `go`. Las 26 de arriba siguen, y se suman dos de `abort`
en `close-performance.bats`, del mismo tipo (Go lee `config --null` dos veces,
la carga y la relectura con el lock):

- «guarded cancel batches metadata without removing custody rechecks», línea
  65. Exige 4 lecturas. El abort ya había salido 0 con stderr vacío; falla el
  conteo.
- «cancel rereads ownership after acquiring its lock», línea 90. El `git`
  falso cambia el dueño en la 3.ª lectura (`CLOSE_CHANGE_AT=3`), que Go no
  hace, así que el abort termina en vez de salir 1. `race-abort.sh` inyecta
  en la segunda lectura y da el resultado del shell (rc 1, `comments session
  belongs to another gitdir`, la review sigue abierta).

`errors.bats` línea 207 («start leaves work written by a failing checkout
hook intact») pasa: el hook ensucia el árbol, Go conserva `review/feature/x`
y el stderr lleva `was kept`.

Otra corrida del mismo día, ya con `finish` y sin el gancho de entrega, dio
1777/1820 (código 1). En el log: 2133 `go`. `performance.bats` línea 180 pasó.
Las 27 de la corrida de verificación seguían, y se sumaban 16 que inyectan
`mv`, `cp` o `mktemp`.

Esas 16 quedaron en Go en la segunda pasada, sin tocar `tests/`. `inject.go`
es un gancho sólo de prueba: en cada `mktemp`, `cp` o `mv` que el shell haría
sobre archivos de comentarios, Go le pasa la operación y la misma ruta (la
plantilla `*/.generation.XXXXXX`, el candidato
`.review/comments.md.candidate.*`, `*/current`). Lee `COMMENTS_INJECT_ROOT`,
`COMMENTS_INJECT_PATTERN` y `COMMENTS_INJECT_ACTION` (`fail` o `barrier`), y
actúa sólo si existe `$COMMENTS_INJECT_ROOT/<operación>`. El patrón es un
glob de shell (`*` cruza las barras). El disparo es único, el `mkdir` de
`hit`. `fail` escribe `injected operation failure` y no hace la operación.
`barrier` lanza el mismo `timeout sh` del envoltorio: el lector del FIFO es
un proceso hijo, así que un `SIGKILL` del finish no lo mata y la prueba puede
escribir `release` después. `RACE_DESTINATION` y `RACE_BARRIER` esperan ese
FIFO después del rename al destino. Sin esas variables no hace nada. Una
migración real lo reemplazaría por un punto de inyección propio.

Qué punto cubre cada prueba:

- Candidato de la entrega (`mktemp`, `cp`, `mv` de
  `.review/comments.md.candidate.XXXXXX`, y la pausa de `RACE_DESTINATION`
  después del rename): `comments-delivery-io.bats` 59, 60 y 61;
  `comments-audit-regressions.bats` 69, 122 y 139; `comments-delete-entry.bats`
  151; `comments-delivery-race.bats` 74 y 75.
- `mktemp -d` de `*/.generation.XXXXXX`, al empezar a publicar:
  `comments-delivery-race.bats` 89 y 119.
- `mv` de `*/current`, antes del rename del puntero:
  `comments-finish-partial.bats` 20, `comments-team-restart.bats` 21 y
  `comments-delivery-race.bats` 199, 200 y 201.

También pasan por el gancho, sin que esas 16 los apunten, el `mktemp` y el
`mv` del registro `delivery`, y el `cp` y los `mv` del manifiesto y del
directorio de generación.

Corridas solas sobre el overlay, las 16 pasan. El finish inyectado queda en
`go-error:` (ya escribió). `comments-team-restart.bats` mata al publicador
dentro de la barrera: ese proceso no llega a escribir el log, y el
`finish --abort` de después vuelve al shell (`finish sin salida registrada`,
porque el kill es anterior a `reviewundoouthead`). El shell imprime
`error: comments context is locked`.

La corrida completa de esa pasada dio 1793/1820 (código 1). En el log: 2126
`go`, 22 `go-error:` sin texto (el verbo ya imprimió el error) y cuatro
`go-error:` con mensaje (`could not switch to review/feature/x`, `could not
read review metadata`, `could not create review-saved/feature/x`, `comments
session belongs to another gitdir`). `performance.bats` línea 180 no falló.
Siguen las 27 conocidas; no apareció ninguna nueva.

Otra corrida del 08/12/2026, ya con el `start` de red y el log `go: start`,
dio 1792/1820 (código 1). De los `start` que entraron a Go: 730 `go: start`,
400 `fallback: start:` y 1 `go-error: start: could not switch to
review/feature/x` (1131 en total). Los que no entran (`@{…}`, `*`, comillas,
`--delta`, `--local` sin `--offline`, `--workspace`, `--from`, `-h`) no dejan
línea. Los fallbacks más repetidos son `comments.md` en la punta (93),
borrador del revisor (85), `config protocol` (70), contextos de comentarios
(45) y módulos (37). Siguen las 27 conocidas. Se suma `performance.bats`
línea 180 («finish does not create a process per ignored directory»): 335
procesos con 20 directorios ignorados y 419 con 420, por encima de
`small + 40`. Es la falla de carga ya vista; no es un conteo de `start`.
Ninguna otra prueba nueva falló.

El mismo día, en Windows, las ocho paridades salieron `SUITE_FAILS=0` (código
0) y `parity-start-net.sh` salió `fallas: 0`. En Linux (Docker), las ocho,
`parity-start-net.sh` y las cuatro carreras salieron `LINUX_FAILS=0`. Esas
paridades corrieron con el binario de justo antes de etiquetar `start` en el
log: el prefijo antes de los dos puntos no cambia, y la paridad corta por
ahí. La suite de Bats sí usó el binario etiquetado.

Al revisar, la vista de Go armaba su `config` sólo con la url y el refspec, y
perdía la config local que la vista del shell conserva (`review_view_config`):
credenciales, `core.sshCommand`, `http.*` (el `extraheader` de `actions/checkout`),
proxies, `fetch.*`. Ahora copia el `config` del repo; `remoteEligible` ya descarta
`include`, `includeIf`, `extensions` y `-c`, así que es autocontenido. Comprobado a
mano con `fetch.unpackLimit=1` local: el fetch de Go deja un pack (sin la clave,
objetos sueltos). Con ese binario, las nueve paridades dieron 0 en Linux y en
Windows, las cuatro carreras 0 en Linux, y `run-bats.sh` 1792/1820: las 27
conocidas más `performance.bats` línea 180, que sola pasó tres de tres (cuenta
todos los procesos del sistema y en paralelo suma los de otras pruebas).

Los de `comments-finish-undo.bats` líneas 41 y 58 pasan: si el local retenido
fue borrado, o la preparación cambió después del cierre, el abort vuelve al
shell antes de escribir. Los seis de `comments-delivery-conflict.bats` (el
destino cambia durante el switch) también: Go no pisa el archivo y sale 1.

El mismo día, ya con `walkthrough draft`, `parity-draft.sh` dio `fallas: 0` en
Windows (Git Bash) y en Linux (Docker). En Windows las nueve paridades
anteriores salieron 0 (`WIN_SUITE_FAIL=0`). En Linux esas nueve y las cuatro
carreras salieron 0. `run-bats.sh` dio 1793/1820 (código 1).
`performance.bats` línea 180 («finish does not create a process per ignored
directory») pasó. Siguen las 27 conocidas; no apareció ninguna nueva. De los
`walkthrough` que entraron a Go: 259 `go: walkthrough` y 21 `fallback:
walkthrough:` (guía de redacción 9, borrador legacy en carpeta 3, ref de
borrador pinada 2, borrador de compare 2, borrador archivado 2, review de
comparación 1, mkdir 1, la sesión recorta el rango 1). No hubo
`go-error: walkthrough`. Un humo `BENCH_ONLY=draft` (n=1, en Linux) comparó
stdout y stderr por separado y los dos casos salieron idénticos. En Windows,
con 10 muestras, dio las filas de la tabla de tiempos.

El 09/12/2026, ya con `comments add`, `parity-comments-add.sh` dio `fallas:
0` (135 casos) en Linux (Docker) y en Windows (Git Bash). Con el mismo binario,
las diez paridades anteriores dieron 0 en Linux y en Windows, y las cuatro
carreras 0 en Linux. `run-bats.sh` dio 1792/1820 (código 1): las 27 conocidas
más `performance.bats` línea 180 («finish does not create a process per
ignored directory», 312 procesos con 20 ignorados y 362 con 420); ninguna
otra. Las seis suites de `comments add` (`comments-add.bats`,
`comments-add-boundaries.bats`, `comments-atomic.bats`,
`comments-columns.bats`, `comments-concurrency.bats` y
`comments-safety.bats`) pasan enteras, también solas (54/54). En el log, 684
`comments add` entraron a Go: 668 `go: comments add`, 15 `fallback: comments
add:` (checkout aislado 7, marcador portable con `--new-context` 2, y uno de
cada uno: review sin captura de comentarios, reftable, refs de reemplazo, un
`git` falseado por la prueba, marcador portable de comentarios y un manifest
con campos repetidos) y 1 `go-error: comments add: comments document is
stale; candidate preserved at …`, que es la barrera de `tail` de
`comments-concurrency.bats` (el shell sale 4 con ese mismo texto). La ayuda,
el editor y los otros subcomandos no dejan línea. Un humo
`BENCH_ONLY=comments-add` (n=1, en Linux) comparó las tres salidas y salieron
idénticas.

El 09/12/2026, ya con `start --delta`, `parity-start.sh` (14 casos nuevos de
delta) y `parity-start-net.sh` (6 nuevos) dieron `fallas: 0` en Windows y en
Linux (Docker). Las diez suites Bats que usan `--delta` pasaron enteras por
Go (361/361). `run-bats.sh` dio 1793/1820 (código 1): las 27 conocidas y
ninguna otra; esta vez no falló `performance.bats` línea 180. En el log, 737
`go: start` (730 antes) y 6 fallbacks propios de delta (force-push 3, sin
revisión previa 2, sin commits nuevos 1), que el shell rechaza con su error.

El mismo día, ya con el borrador del revisor en `start`, `parity-start.sh`
(14 casos nuevos), `parity-start-net.sh`, `parity-status.sh` y
`parity-nav.sh` dieron `fallas: 0` en Windows y en Linux (Docker): estas dos
últimas porque `status` y la navegación comparten ahora `draftBody`.
`run-bats.sh` dio 1793/1820, con las mismas 27 fallas y los mismos
`go-error`. En el log, 821 `go: start` (737 antes); de los 87 `fallback:
start: borrador del revisor` sólo quedan 3, con `--prepare`.

Después, con `.review/comments.md` en la punta, `parity-start.sh` (12 casos
nuevos) y `parity-start-net.sh` (2 nuevos) dieron `fallas: 0` en Windows y en
Linux (Docker). `run-bats.sh` dio 1792/1820: las 27 conocidas y
`performance.bats` línea 180, que corrió con la paridad de Windows en
paralelo y sola pasó (8/8). Los mismos `go-error`. En el log, 899 `go:
start` (821 antes) y ningún `fallback: start: comments.md en la punta` (eran
93); el siguiente de `start` es `contextos de comentarios` (61).

Luego, con los contextos de comentarios anteriores, `parity-start.sh` (12
casos nuevos) dio `fallas: 0` en Linux (Docker) y en Windows. `run-bats.sh`
dio 1792/1820: las 27 conocidas y otra vez `performance.bats` línea 180 (491
procesos con 420 ignorados contra 306 con 20), que también falló en la
corrida base, antes de estos cambios, y que sola pasó tres veces de tres.
Los mismos `go-error`. En el log, 960 `go: start` (899 antes) y ningún
`fallback: start: contextos de comentarios` (eran 61). Los fallbacks de
`start` que quedan son sobre todo de red y configuración: `config protocol`
(70), módulos (37) y refspecs (14).

Después, `start --from` con `--offline` (16 casos nuevos en
`parity-start.sh`): `fallas: 0` en Linux y en Windows, `parity-start-net.sh`
también en 0, y `run-bats.sh` en 1793/1820, la base exacta, con los mismos
`go-error`. La suite casi no usa `--from` offline: `go: start` pasa de 960 a
964.

Y `comments status --porcelain` resuelve la identidad con los contextos
guardados (6 casos nuevos en `parity-panel.sh`): `fallas: 0` en Linux y en
Windows, `parity-comments-add.sh` y `parity-start.sh` también en 0.
`run-bats.sh` dio 1792/1820: las 27 conocidas y la intermitente de
`performance.bats` (sola, tres de tres). Los mismos `go-error`. `fallback:
hay contextos de comentarios que resolver` (26) desaparece y queda `fallback:
candidatos de comentarios` (11), la identidad ambigua con candidatos.

Después, `comments status --porcelain` fuera de una review resuelve el Shared
del repositorio (`comments_repository_state`, 19 casos nuevos en
`parity-panel.sh`, con una review guardada del mismo contexto): `fallas: 0`
en Linux y en Windows; `parity-comments-add.sh` y `parity-status.sh`, en
Linux, también en 0.
`run-bats.sh` dio 1792/1820: las 27 conocidas y la intermitente de
`performance.bats`. Los mismos `go-error`. `fallback: marcador portable de
comentarios` (84) desaparece; quedan 2 `shared del repositorio inseguro` y 1
`en conflicto`.

Y los borradores sueltos en `config --porcelain` y en la respuesta de `save`
(17 casos nuevos en `parity-panel.sh`; el de `parity-save.sh` pasa de
`go+reply-shell` a `go`): `fallas: 0` en Linux y en Windows para
`parity-panel.sh` y `parity-save.sh`, y en Linux para `parity-status.sh`. `run-bats.sh` dio
1792/1820: las 27 conocidas y una nueva del mismo tipo que las de navegación,
`walkthrough-draft-progress.bats` «the number of awk invocations does not grow
with the number of drafts». Cuenta los `awk` con un stub en el `PATH` y Go
no lanza ninguno: con 0, `grep -c .` sale 1 y aborta la asignación antes de
comparar (0 = 0 se cumpliría). En una migración ese test también debería
exigir «a lo sumo uno». Los mismos `go-error`. `fallback: borradores sueltos`
(77) desaparece.

Después, `start` con red y config (2026-12-10). `protocol.*` deja de volver al
shell: la vista copia el config local y lee los mismos archivos global y de
sistema que el repo, así que la regla de transporte es la misma. Los
submódulos se traen como en `review_view_open`: la vista lleva
`--work-tree`, una copia del índice y, en `modules/`, un gitfile por cada
gitdir real (`viewModules`, igual que `review_view_modules`). Sus overrides
(`core.hooksPath` vacío, `gc.auto`, `maintenance.auto`,
`fetch.writeCommitGraph`, `core.logAllRefUpdates`) ya no van por `-c`, que
llega a cada fetch de submódulo: van en un archivo que `include.path` sólo
aplica con `includeIf gitdir:<vista>` (`review_view_config_include`). Así el
fetch de un submódulo corre con sus hooks, su gc y sus reflogs. `submodule.*` y
`fetch.recurseSubmodules` dejan de volver al shell. Lo que sigue en el shell:
un gitlink en el índice fuera de `--prepare`, porque `guardCheckout` no cubre
los checkouts retenidos de un submódulo. `start` lo rechaza antes del fetch
para que no se haga dos veces. `parity-start-net.sh` (13 casos nuevos:
`protocol` global y local que niega `file`, submódulo poblado, con recursión
apagada, con `submodule.recurse`, desinicializado y con un hook del submódulo
que rechaza el fetch, y `modules/` vacío, que ahora entra) dio `fallas: 0` en
Linux (Docker) y en Windows, 61 casos. `run-bats.sh` dio 1792/1820: las 27
conocidas y la de `awk`; `performance.bats` pasó. Los mismos `go-error`. En el
log, `go: start` pasa de 964 a 1036, desaparecen `config protocol` (70) y
`módulos` (37) y aparece `submódulo en el índice` (31).

Pasada del 10/12/2026: workspaces administrados, `finish --abort` desde otra
rama y el rechazo fuera de una review. `parity-managed.sh` (35 casos, nuevo),
`parity-finish.sh` (68, 13 nuevos de `finish --abort`), `parity-abort.sh`,
`parity-save.sh` y `parity-status.sh` (casos nuevos fuera de una review) dieron
`fallas: 0` en Linux (Docker) y en Windows; el resto de las paridades y las
cuatro carreras, 0 en Linux. Una primera corrida de `run-bats.sh` encontró una
regresión que las paridades no cubrían: el `save` administrado se salteaba
también el chequeo de lo que el snapshot no cubre y perdía un gitlink del
índice (`workspace.bats`, «isolated continue preserves transitions…»).
`snapshotCovered` lo separa de la protección del destino y corre también sin
switch; `parity-managed.sh` suma un gitlink y un repo anidado. Con eso,
`run-bats.sh` dio 1792/1820: las 28 conocidas, sin fallas nuevas, y
`performance.bats` pasó. En el log: `go` de 1921 a 1939, `go: comments add` de
668 a 675, y los fallbacks de 599 a 573. Desaparecen `abort desde otra rama`
(35), `comments add: checkout aislado` (7) y la mayoría de `no es una rama
review/*` (13 a 6: quedan `finish`, `next` y `prev`). `workspace administrado`
baja de 36 a 24 (quedan `finish` y `continue` administrados). El abort que
antes cortaba en «otra rama» ahora llega más lejos y cae en motivos ya
conocidos: `abort de un workspace finish` (20, nuevo nombre), `undo con paso o
con update-source` (20 a 25) y `review de compare` (20 a 23).

Segunda pasada del 10/12/2026: checkouts anidados, refspecs, `--from` con red
y la base explícita al abrir offline. `parity-start.sh` (casos de
submódulo, `submodule.recurse`, repo ignorado y base explícita),
`parity-start-net.sh` (submódulo, 14 de refspecs y bases, 5 de `--from`),
`parity-save.sh`, `parity-abort.sh`, `parity-continue.sh` y
`parity-managed.sh` dieron `fallas: 0` en Linux (Docker) y en Windows; el
resto de las paridades también en los dos, y las cuatro carreras 0 en Linux.
`run-bats.sh` dio 1792/1820: las mismas 28 conocidas, sin fallas nuevas. En
el log, `go: start` pasa de 1036 a 1123 y desaparecen `submódulo en el
índice` (31), `refspec` (14), `base ausente en el remoto` (8 a 4) y `base
inválida` (3). El total de fallbacks sube de 573 a 593 porque `--from` con
red y la base explícita al abrir offline, que antes ni entraban a Go (log
vacío), ahora entran y algunos caen en motivos que ya existían: `worktree
enlazado` (11 a 30), `config includeif` (9 a 15) y `GIT_CONFIG_PARAMETERS`
(6 a 13). Quedan de los anidados `un checkout anidado pasa a ser una carpeta
del padre` (3), `un archivo reemplaza un checkout anidado` (1) y los
rechazos del guard, que el shell resuelve con su `hold`/`restore`.

Tercera pasada del 10/12/2026: `start` en un worktree enlazado y
`finish --update-source` con su `finish --abort`. `parity-worktree.sh` (36
casos, nuevo) y `parity-finish.sh` (90 casos, 22 nuevos) dieron `fallas: 0`
en Linux (Docker) y en Windows. El resto de las paridades también dio 0 en
los dos, y las cuatro carreras 0 en Linux. La primera corrida de
`run-bats.sh` encontró una divergencia que las paridades no veían: si el
`switch` de vuelta a `review/<src>` falla (otro worktree la tomó), el shell
sale 1 y Go salía con el código de git (128)
(`comments-finish-delivery.bats`, «in-place Undo keeps Shared published…»).
Con eso corregido, `run-bats.sh` dio 1792/1820: las mismas 28 conocidas, sin
fallas nuevas. En el log, `go` pasa de 1941 a 1950, `go: start` de 1123 a
1129 y los fallbacks de 593 a 574. Desaparecen `start: worktree enlazado`
(30) y `undo con paso o con update-source` (25). En su lugar aparecen
`undo con paso` (15, sólo de sesiones con `reviewstep` numérico),
`selector relativo al checkout` (10), `refspec hacia una rama local` (2) y
los rechazos de `--update-source`: `origen occupied con update-source` y
`origen diverged con update-source` (1 cada uno), `la rama de origen no
está en la punta` (2) y `update-source sin mover la rama` (1).
`workspace administrado` sube de 24 a 30, probablemente porque pruebas que
antes se cortaban en el `start` de un worktree enlazado ahora llegan al
`finish` o al `continue` administrado.

Cuarta pasada del 10/12/2026: el `finish` a un repositorio de salida (el de
un checkout administrado y `finish --workspace [<dir>]`) y su `finish
--abort`. `parity-wsfinish.sh` (38 casos, nuevo) dio `fallas: 0` en Linux
(Docker). En Windows la corrida completa (unas dos horas) dio una sola
falla, en el caso que choca: la nota `workspace files retained at <dir>` del
shell lleva la ruta de `pwd -P` (`/c/...`) y la de Go salía como `C:/...`.
`shellPath` (`cygpath -u`, sólo en ese camino de error) la escribe como el
shell; con eso, y con el camino esperado corregido a `go-error:`, ese caso y
los de abort y cierre pendiente pasaron con `PARITY_ONLY` (filtro nuevo del
script). `race-wsfinish.sh` (5 carreras, nuevo),
`parity-finish.sh` (el `finish --workspace` y el de un
`reviewworkspacepath` ahora entran a Go), `parity-managed.sh`,
`race-finish.sh` y `trace-finish-count.sh`, 0 en Linux. La primera corrida
de `race-wsfinish.sh` encontró que una repetición que falla en la salida no
dejaba el progreso como el shell (`ready` o `conflict` según el índice);
con eso, la corrección que choca con el Shared también entra a Go (sale 1,
`go-error:`, con la salida pendiente, como el shell). `parity-finish.sh`
ahora fija `XDG_STATE_HOME` en su directorio de trabajo: antes, el cierre
del caso `workspace administrado` (en el shell) dejaba salidas en
`~/.local/state/git-review/finishes` del usuario. `run-bats.sh` dio
1791/1820 con las mismas 29 fallas que una corrida del commit anterior
hecha a continuación (las 28 conocidas y `performance.bats`, intermitente):
sin fallas nuevas. En el log, `go` pasa de 1950 a 1968 y los fallbacks de
574 a 578: desaparece `abort de un workspace finish` (20) y `workspace
administrado` baja de 30 a 4 (el `continue` administrado). Aparecen
`workspace finish hacia el origen` (22, `--onto-source`/`--update-source`
en un checkout administrado), `workspace finish con journal de origen`
(14, su abort), `checkout anidado en un workspace finish` (3), `workspace
finish en un checkout enlazado` (2) y `historia que un workspace no admite`
(1), y `reviewstep distinto de tip` sube de 113 a 121: son `finish
--workspace` que antes no entraban a Go (log vacío).

Compare y el cierre hacia el origen. `parity-abort.sh` suma 16 casos de una
review de compare (walk, whole, step, subcarpeta, árbol sucio,
`--expect-state`, con comentarios, con un resultado anterior, sin ref de
sesión, guardada y un bloque ilegible que vuelve al shell); compara también
las refs `refs/worktree/review-*/comments/*` (los commits del lease con las
fechas normalizadas) y el listado del gitdir, con los ids de generación
normalizados. `parity-finish.sh`, `parity-continue.sh` y `parity-save.sh`
cubren compare (7 casos en `continue`, 5 en `save`; en `finish`, los
rechazos ahora en Go). `parity-wsfinish.sh` pasa `--onto-source` y su abort
a `go` y suma `--update-source`, comentarios, Shared sin código, rama
ausente, step, whole, `--expect-state`, los cuatro orígenes que no valen
(vuelven al shell), el abort de un `--update-source`, de un cierre que creó
la rama, con el checkout de origen suelto, con la rama movida (al shell) y
el de un cierre hecho por Go; su estado incluye `worktree list` y el árbol
del checkout de origen. Todas las paridades y `race-*.sh` dan 0 en Linux.
`run-bats.sh` dio 1791/1820 con las mismas 29 fallas que la corrida
anterior: sin fallas nuevas. En el log, `go` pasa de 1968 a 2018 y los
fallbacks de 578 a 524: desaparecen `workspace finish hacia el origen` (22),
`workspace finish con journal de origen` (14, salvo 4 aborts con reftable,
que ahora dicen `reftable`), `review de compare` (23) y `metadatos o
compare` (4); `go-error:` sube de 26 a 30 por los fallos simulados del cierre hacia el
origen (los tests de reintento, que pasan).

Cuarta pasada del 10/12/2026: comentarios y config de `start`. `comments
status --porcelain` resuelve la identidad ambigua con candidatos y arma las
filas `comments-candidate` con la descripción de
`comments_candidate_description` (número, fecha, conteos de Local y Shared
retenidos y el asunto de la última punta). `start` arma la vista del fetch
como `review_view_config` cuando hay `include`/`includeIf`, `-c` o
`GIT_CONFIG_PARAMETERS`/`GIT_CONFIG_COUNT` (`viewconfig.go`). `finish`
encadena un resultado de comentarios anterior como `previous_result`, y su
`finish --abort` (también administrado) vuelve el puntero a esa generación.
Un `.review/comments.md` distinto de la base de Shared queda pendiente en Go
como en el shell, salvo que el checkout pueda convertir fines de línea: la
primera corrida de `run-bats.sh` encontró que `comments-delivery-eol.bats`
intercepta el `awk` de esa comparación con un stub en el `PATH`
(«…does not adopt a destination edited after its EOL comparison»), así que
ese caso sigue en el shell. `parity-panel.sh` (6 casos nuevos),
`parity-start-net.sh` (16), `parity-finish.sh` (21) y `parity-wsfinish.sh`
(4) dieron `fallas: 0` en Linux (Docker) y en Windows (en Windows,
`parity-finish.sh` completo con el binario anterior al último ajuste de fin
de línea y los casos de destino otra vez con el final). Las demás paridades
y las cinco carreras, 0 en Linux. `parity-finish.sh` suma `REFRESH`: con
`core.autocrlf`, git avisa una conversión por cada archivo que vuelve a leer,
y la copia del repo (otro inodo y ctime; mtime truncada en Windows) hacía
que sólo un lado releyera; con `REFRESH` los dos arrancan con el índice al
día y sin entradas racy. `run-bats.sh` dio 1792/1820: las 28 conocidas, sin
fallas nuevas. En el log, `go` pasa de 2018 a 2051 y los fallbacks de 524 a
453. Desaparecen `ya hay un resultado de comentarios` (15), `destino de
comentarios distinto de la base` (11), `candidatos de comentarios` (11),
`baseline de comentarios que no es el primero` (11), `start: config
includeif` (15) y `start: variable GIT_CONFIG_PARAMETERS` (13); quedan
`start: config include con submódulos` (3), `destino de comentarios con
conversión de fin de línea` (2) y `límite de comentarios inválido` (1).
`go-error:` sin mensaje sube de 29 a 41: son entregas que quedan pendientes
(el error ya lo imprimió Go, como el shell) en pruebas que esperan ese fallo
y pasan.

El 10/12/2026, con `walkthrough init`, `build`, `guide` y `draft --delta` en
Go, `parity-walkthrough.sh` (100 casos) y `parity-draft.sh` (con 20 casos de
`--delta`) dieron `fallas: 0` en Windows (Git Bash) y en Linux (Docker). En
Linux, las 15 paridades dieron 0 con el mismo binario. `run-bats.sh` dio
1791/1820 (código 1): las 28 conocidas más `performance.bats` línea 180 (325
procesos con 20 ignorados y 425 con 420); ninguna nueva. En el log, `go:
walkthrough` pasa de 257 a 432 y los fallbacks de 453 a 442: desaparecen
`walkthrough: guía de redacción` (9) y `walkthrough: borrador archivado` (2).
Quedan en `walkthrough` borrador legacy en carpeta (3), ref de borrador
pinada (2), borrador de compare (2), review de comparación (1), mkdir (1) y
la sesión recorta el rango (1); no hubo `go-error: walkthrough`. La línea
`go` (los otros verbos) queda en 2051 y `go-error:` sin mensaje en 41.
Medidas en la suite, las formas de `walkthrough` eran 499: `draft` 116,
`build` 71, `draft --build` 64, `init` 39, `--delta` unas 22, `guide` unas
15, `--start-prepared` unas 12 y `--compare` unas 11; las dos últimas siguen
sin entrar.

El 12/12/2026, con `walkthrough draft --start-prepared`, `draft --compare`,
la ref de borrador pinada, los rechazos de token vencido y de cierre
pendiente, todos los `finish --destinations --porcelain` sobre `review/*` y
la custodia con manifest inválido en Go, las 15 paridades y las cinco
carreras dieron `fallas: 0` en Linux (Docker) con el binario final. Casos
nuevos: `parity-draft.sh` (60), `parity-nav.sh` (7), `parity-save.sh` (11),
`parity-abort.sh` (4), `parity-finish.sh` (6), `parity-wsfinish.sh` (2),
`parity-panel.sh` (4) y `parity-comments-add.sh` (3). En Windows (Git Bash) dieron
0 las de nav, save, abort, continue, finish, comments-add, panel, managed,
draft y walkthrough completas, y `parity-wsfinish.sh` con `PARITY_ONLY` sobre
los casos tocados; status, start, start-net y worktree, cuyo código no
cambió, sólo se corrieron en Linux.
`run-bats.sh` dio 1791/1820 (código 1): las 28
conocidas más la intermitente de `performance.bats`, el mismo conjunto que la
pasada anterior. En el log, `go` pasa de 2051 a 2087, `go: walkthrough` de 432
a 457 y los fallbacks de 442 a 402: desaparecen `guard distinto` (10), `cierre
pendiente` (9), `manifest con campos repetidos` (8), `destinos fuera del caso
común` (8) y, en `walkthrough`, la ref pinada y el borrador de compare. Quedan
arriba `reviewstep distinto de tip` (121), `undo con paso` (15), `selector
relativo al checkout` (10), `config extensions` (10), `refs de reemplazo` (7),
`start: sin base` (6), el pliegue de la base en `start` (6) y `workspace
administrado` (4, el `continue`).

Otra pasada del 12/12/2026: los subcomandos de `comments` que no son `add`,
`config` entero, el `list` humano y los rechazos de `start --offline`. Las 17
paridades y las cinco carreras dieron `fallas: 0` en Linux (Docker) con el
binario final; son nuevas `parity-comments-write.sh` (218 casos) y
`parity-config.sh` (294). En Windows (Git Bash), 0 fallas en comments-write,
comments-add, config, panel, start, finish, wsfinish, abort, managed y save;
status, nav, continue, draft, walkthrough, start-net y worktree sólo se
corrieron en Linux.
`run-bats.sh` dio 1792/1820 (código 1): las 28 conocidas; la intermitente de
`performance.bats` pasó. En el log, los verbos resueltos en Go pasan de 4375 a
4981: `go` de 2087 a 1970 (esas lecturas ahora llevan su nombre), y aparecen
`go: config` (192), `go: comments diff` (148), `init` (101), `renumber` (86),
`entries` (70), `delete` (37), `prepare` (30), `save` (18) y `status` (11) y
`go: list` (23). Los fallbacks pasan de 402 a 410: son formas de `comments`
que antes ni entraban. `go-error:` pasa de 52 a 61, con el mismo texto y el
mismo código que el shell. Los primeros fallbacks son los de antes
(`reviewstep` numérico 121, `undo con paso` 15, `selector relativo al
checkout` 10, `config extensions` 10): los rechazos de `start` que la suite
prueba son casi todos con red, y esos siguen en el shell.

Dos defectos que aparecieron al escribir las paridades: `list` y `config`
informaban, dentro de un checkout administrado, los borradores del gitdir
enlazado y no los del origen; y `revision` de `parity-comments-add.sh` leía
el contexto en lugar de la revisión, así que los `--expect-document` vigentes
nunca se habían probado (dieron igual al shell).

El 18/12/2026, con HEAD separado y los rechazos de `start` con red
posteriores al fetch. `build.sh` limpio (`gofmt`, `go vet`). Las 17
paridades y las cinco carreras dieron `fallas: 0` en Linux (Docker) con el
binario final (`LINUX_FAILS=0`). En Windows (Git Bash) dieron 0 las tocadas
(`parity-start.sh`, `parity-start-net.sh`, `parity-save.sh`,
`parity-abort.sh`, `parity-continue.sh`, `parity-finish.sh`,
`parity-worktree.sh`) más `parity-status.sh` y `parity-nav.sh`. Casos
nuevos, todos con el prefijo pedido en el log: `start` desde HEAD separado
(offline y con red; walk, whole, `--step`, con y sin `--prepare`; también
con un submódulo) en `go`, y el `post-checkout` que falla al abrir en
`go-error`. `save` y `abort` vuelven a ese commit con `switch --detach`
(`go`); un ignorado que no choca también, y uno que chocaría sigue en el
shell antes de escribir. El `post-checkout` que falla al volver es
`go-error` (en `abort`, sólo el stderr del hook). `continue` reabre
`review/<src>` (`go`); su hook al reabrir es `go-error`. `finish --abort`
vuelve a `review/<src>` (`go`). Un `reviewreturncommit` que no pela, y las
dos claves de retorno vacías, vuelven al shell antes de escribir (el shell
puede encontrar el commit en el reflog, o salir 1 si tampoco queda la
rama). Con red, después del fetch y de la nota «la rama local difiere»:
sin base (también `--prepare`, punta local distinta, consejo apagado por
el entorno y por `reviewworkflow.advice`), base ausente, nada para
revisar, `--from` que no es ancestro o que es la punta, y delta sin
commits, sin previa o tras un force-push. Review ya abierta o guardada
sale en Go sin esa nota, como el shell. Un checkout administrado con
`reviewreturncommit` sigue el camino `retained` (`go`). Los checkouts
anidados de `parity-start.sh` y `parity-managed.sh` no cambiaron de
camino. En un worktree enlazado, HEAD separado es `go`; la ref por
worktree del principal que este checkout no ve es `go` (`not found`); un
archivo suelto del gitdir es `fallback: start: pseudo-ref del gitdir`.

`run-bats.sh` dio 1819/1820 (código 1). El único `not ok` es el de siempre,
intermitente: `tests/performance.bats` línea 180 («finish does not create a
process per ignored directory»; 325 procesos con 20 directorios ignorados
y 429 con 420). Una corrida anterior de la misma sesión, con el binario
previo a la pseudo-ref, también fue 1819/1820 y el único `not ok` fue
`tests/errors.bats` línea 1577 (`--from custom/checkpoint`); con el
fallback ese test pasa. Las otras 27 del piso del 12/12 (1792/1820, o
1791 con la intermitente) no salieron `not ok` en ninguna de las dos
corridas. No las tocó este tramo: el piso documentado no se reprodujo.

En el log, los verbos resueltos en Go pasan de 4981 a 5005. De los nombres
que esa pasada desglosó, `go` pasa de 1970 a 1971 y `go: config` de 192 a
193; `comments diff` (148), `init` (101), `renumber` (86), `entries` (70),
`delete` (37), `prepare` (30), `save` (18), `status` (11) y `list` (23)
quedan igual. Medidos ahora, además: `go: start` 1176, `go: comments add`
679, `go: walkthrough` 459 y `go: comments paths` 3. Los fallbacks pasan de
410 a 383. `go-error:` pasa de 61 a 72. `go+reply-shell:` sigue en 4. Los
primeros fallbacks son los de antes (`reviewstep` numérico 121, `undo con
paso` 15, `selector relativo al checkout` 10, `config extensions` 10).
`start: sin base` baja de 6 a 5. En esta corrida hay `start: pseudo-ref
del gitdir` (2), `sin retorno registrado` (1) y `sin rama de retorno` (1).

El 18/12/2026, con `clean`, `forget --delta` y `preview`. `build.sh` limpio
(`gofmt`, `go vet`). Las 20 paridades y las cinco carreras dieron `fallas: 0`
en Linux (Docker) con el binario final. Son nuevas `parity-clean.sh` (42),
`parity-forget.sh` (38) y `parity-preview.sh` (27). En Windows (Git Bash)
dieron 0 esas tres más `parity-status.sh` y `parity-nav.sh`.
`run-bats.sh` dio 1820/1820 (código 0). La intermitente de
`tests/performance.bats` línea 180 (`finish does not create a process per
ignored directory`) pasó en esta corrida (`ok 990`); no hubo otro `not ok`.

En el log, los verbos resueltos en Go pasan de 5005 a 5201. `go` sigue en
1971. Aparecen `go: clean` (117), `go: forget` (58) y `go: preview` (21).
`start` (1176), `comments add` (679), `walkthrough` (459), `config` (193),
`comments diff` (148), `init` (101), `renumber` (86), `entries` (70),
`delete` (37), `prepare` (30), `list` (23), `save` (18), `status` (11) y
`comments paths` (3) quedan igual. Los fallbacks pasan de 383 a 465: los 82
nuevos son `forget: modo draft` (30), `clean: cierre a workspace` (21),
`forget: modo saved` (18), `preview: reviewstep distinto de tip` (9),
`preview: faltan metadatos de step` (2), `preview: variables GIT_* al entrar
a la raíz` (1) y `clean: reviewstep distinto de tip` (1). `go-error:` sigue
en 72 y `go+reply-shell:` en 4. El primer fallback sigue siendo `reviewstep`
numérico (121); después entran los de `forget` y `clean`.

El 18/12/2026, con el cuerpo de `forget --saved`/`--draft`, el cierre a
workspace de `clean` y la apertura de `compare`. `build.sh` limpio
(`gofmt`, `go vet`). Las 21 paridades y las cinco carreras dieron
`fallas: 0` en Linux (Docker) con el binario final. Es nueva
`parity-compare.sh` (37). `parity-forget.sh` pasa a 67 y `parity-clean.sh`
a 50. En Windows (Git Bash) dieron 0 `parity-forget.sh`, `parity-clean.sh`,
`parity-compare.sh`, `parity-status.sh` y `parity-nav.sh`. `run-bats.sh`
dio 1820/1820 (código 0). La intermitente de `tests/performance.bats` línea
180 pasó (`ok 990`); no hubo otro `not ok`.

En el log, los verbos resueltos en Go pasan de 5201 a 5335. `go` sigue en
1971. `go: clean` pasa de 117 a 131, `go: forget` de 58 a 105 y aparece
`go: compare` (73). El resto de los `go:` queda igual. Los fallbacks pasan
de 465 a 457. Salen `forget: modo draft` (30), `clean: cierre a workspace`
(21) y `forget: modo saved` (18). Entran `compare: consulta` (27),
`compare: --prepared` (12), `compare: --isolated` (5), `compare: comentarios
previos` (4), `compare: --draft` (4), `compare: --workspace` (3),
`clean: vuelta por reflog` (2), `clean: cierre con journal` (2),
`compare: el guard de un checkout anidado rechaza el destino` (1) y
`forget: sesión de comentarios ajena o inválida` (1). `go-error:` pasa de
72 a 75 y `go+reply-shell:` sigue en 4. Los tres `go-error` nuevos son de
ese cierre a workspace: dos `git` de la vuelta que fallan (el stderr ya lo
escribió git) y el lock de comentarios.

`preview` es la lectura de la barra de título («Preview edits»). Medido en
Linux con `trace-preview-count.sh`, en una review whole, el armado no entra
en la cuenta:

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `preview` con correcciones | 16 | 11 |
| `preview --stat` con correcciones | 16 | 11 |
| `preview` sin cambios | 15 | 10 |

Go junta las cuatro lecturas de metadata en un `config --get-regexp` y, ya
en la raíz, no lanza `rev-parse --git-dir` ni `--show-toplevel`.

El 18/12/2026, con el lanzamiento de checkouts aislados (`workspace open`,
`start`/`compare` `--isolated` y `--workspace`, y `continue` de una review
administrada). `build.sh` limpio (`gofmt`, `go vet`). Las 22 paridades y las
cinco carreras dieron `fallas: 0` en Linux (Docker) con el binario final.
Es nueva `parity-workspace.sh`. `parity-start.sh`, `parity-compare.sh` y
`parity-managed.sh` suman los casos de checkout aislado (whole, walk y
`--step`, sólo lectura, rechazos, `abort` del compare lanzado, y `continue`
con la carpeta presente y borrada). En Windows (Git Bash), con el mismo binario, dieron 0 `parity-workspace.sh`,
`parity-start.sh`, `parity-compare.sh`, `parity-managed.sh` (con los cuatro
`continue` administrados), `parity-status.sh` y `parity-nav.sh`. `run-bats.sh` dio 1820/1820 (código
0). La intermitente de `tests/performance.bats` línea 180 no salió en esta
corrida. Una corrida anterior falló además en la línea 57 (`isolated start
skips path transfers…`): Go no releía la config después de escribir la rama,
y `comments_begin_session` del shell sí lo hace. El binario final la pasa
(`go: start`).

En el log, los verbos resueltos en Go pasan de 5335 a 5404. `go` pasa de
1971 a 1973. `go: start` pasa de 1176 a 1205, `go: compare` de 73 a 81 y
aparece `go: workspace` (30). `comments add` sigue en 679, `clean` en 131,
`forget` en 105 y `preview` en 21. `continue` no pone etiqueta: un acierto
sigue siendo `go`. Los fallbacks pasan de 457 a 508. Salen
`compare: --isolated` (5) y `compare: --workspace` (3). Entran los
subcomandos del verbo `workspace` que siguen en el shell: `checkout` (38),
`finish` (14) y `resume` (5). `go-error:` pasa de 75 a 77 y
`go+reply-shell:` sigue en 4.

Medidos en Linux con `trace-isolated-count.sh` y `trace-workspace-count.sh`
(`start --isolated --offline` en walk, con walkthrough; `workspace open` de
`main` a `feature`). La traza cuenta líneas: cada `commit-tree -m` de start
parte el mensaje y `wc -l` suma cuatro líneas de más en cada lado.

| Llamada | Procesos `git` del shell | Procesos `git` de Go |
|---|---|---|
| `start --isolated --offline` (walk) | 140 | 57 |
| `workspace open` | 29 | 29 |

El 18/12/2026, con los subcomandos `checkout`, `finish`, `resume` y
`launch` de `workspace`, las consultas de `compare` y `--prepared` en
`compare` y en `start` (también con red y con `--isolated`). `build.sh`
limpio (`gofmt`, `go vet`). Las 22 paridades y las cinco carreras dieron
`fallas: 0` en Linux (Docker) con el binario final. `parity-workspace.sh`
suma checkout, finish, resume y launch: caminos comunes, rechazos, ayuda,
checkouts abiertos por Go y por el shell, y un extra con refs de reemplazo.
`parity-compare.sh` suma `--sources`, `--prepare` local, `--release` y
`--prepared`. `parity-start.sh` y `parity-start-net.sh` suman `--prepared`
con el `start --prepare` previo hecho por Go y por el shell. En Windows
(Git Bash), con el binario final, dieron 0 `parity-workspace.sh` (incluidos
los dos finish con reemplazo), `parity-status.sh` y `parity-nav.sh`.
`parity-compare.sh`, `parity-start.sh` y `parity-start-net.sh` dieron 0 en
la corrida anterior a la comprobación de historia del checkout extra; ese
cambio no las toca. `run-bats.sh` dio 1819/1820. La única falla es la
intermitente de `tests/performance.bats` línea 180 (`finish does not create
a process per ignored directory`, `not ok 990`). Corrida sola, pasa (`ok 1`).

En el log, los verbos resueltos en Go pasan de 5404 a 5496. `go` sigue en
1973. `go: start` pasa de 1205 a 1250, `go: compare` de 81 a 108 y
`go: workspace` de 30 a 50. `comments add` sigue en 679, `clean` en 131,
`forget` en 105 y `preview` en 21. Los fallbacks pasan de 508 a 471. Salen
`compare: consulta` (27), `compare: --prepared` (12) y los subcomandos de
`workspace` que el shell resolvía enteros: `checkout` (38), `finish` (14) y
`resume` (5). Entran `workspace: reviewstep distinto de tip` (33) y
`workspace: cierre de la review` (3). `--prepared=` de `start` antes no
dejaba línea: ahora entra a Go, y una parte de esas invocaciones cae en
fallbacks de `start` que el conteo anterior no veía. `go-error:` pasa de
77 a 78 y `go+reply-shell:` sigue en 4. Los quince fallbacks más repetidos
son `reviewstep` numérico (121), `workspace: reviewstep distinto de tip`
(33), `undo con paso` (15), `start: selector relativo al checkout` (10),
`start: config extensions` (10), `compare: prepare fetch` (10),
`preview: reviewstep distinto de tip` (9), `start: habría que plegar la
base` (8), `start: sin base` (7), `start: core.useReplaceRefs=false` (7),
`refs de reemplazo` (7), `start: variable GIT_SHALLOW_FILE` (6), `no es una
rama review/*` (6), `faltan metadatos de step` (6) y `ruta de comentarios
insegura` (5).

El 19/12/2026, con `start --local` sin `--offline`, el pliegue de la base,
`finish --resume` y `--force`, el cierre administrado `workspace finish
--resume-close` / `--close-resolved`, `compare --prepare` con `fetch:` y
`compare --draft`. `build.sh` limpio. Las 22 paridades y las 5 carreras,
`fallas: 0` en Linux (Docker) con el binario final. En Windows (Git Bash),
con ese mismo binario, dieron 0 `parity-start-net.sh`, `parity-start.sh`,
`parity-finish.sh`, `parity-wsfinish.sh`, `parity-workspace.sh`,
`parity-compare.sh`, `parity-status.sh` y `parity-nav.sh`.

`run-bats.sh` dio 1819/1820 (el script sale 1 porque el log tiene fallbacks).
La única falla es la intermitente de `tests/performance.bats` línea 180
(`finish does not create a process per ignored directory`, `not ok 990`:
298 procesos con 20 directorios ignorados y 355 con 420). Corrida sola,
pasa (`ok 1`).

En el log, los verbos resueltos en Go (líneas `go` y `go:`, sin `go-error:`
ni `go+reply-shell:`) pasan de 5496 a 5568. `go` pasa de 1973 a 1994.
`go: start` de 1250 a 1287 y `go: compare` de 108 a 122. `go: workspace`
sigue en 50, `comments add` en 679, `clean` en 131, `forget` en 105 y
`preview` en 21. Los fallbacks pasan de 471 a 458. Salen `compare: prepare
fetch` (10), `start: habría que plegar la base` (8), `start: sin base` (7),
`compare: --draft` (4), `finish pendiente` y `workspace finish pendiente`.
`reviewstep` numérico pasa de 121 a 138: el `finish --resume` de un step
materializado vuelve al shell antes de escribir. `undo con paso` pasa de 15
a 18. `go-error:` sigue en 78 y `go+reply-shell:` en 4. Los fallbacks más
repetidos son `reviewstep` numérico (138), `workspace: reviewstep distinto
de tip` (33), `undo con paso` (18), `start: selector relativo al checkout`
(10), `start: config extensions` (10), `preview: reviewstep distinto de tip`
(9), `start: core.useReplaceRefs=false` (7), `refs de reemplazo` (7),
`start: variable GIT_SHALLOW_FILE` (6), `no es una rama review/*` (6),
`faltan metadatos de step` (6), `ruta de comentarios insegura` (5) y
`cursor o metadatos fuera de rango` (5). Empatados en 4 quedan `variable
GIT_SHALLOW_FILE`, `start: remote.uploadpack`, `start: fetch replace`,
`reftable`, `origen diverged`, `modo whole`, `el destino pisaría un archivo
ignorado` y `compare: comentarios previos`.

El 19/12/2026, con el descendiente legacy del borrador, el from de la sesión
de `walkthrough draft` y el verbo `ui`. `build.sh` limpio. Las 23 paridades
(`parity-*.sh`, incluida `parity-ui.sh`) y las 5 carreras, `fallas: 0` en
Linux (Docker, cwd `/tmp`) con el binario final. En Windows (Git Bash), con
ese binario, dieron 0 `parity-draft.sh`, `parity-ui.sh`, `parity-status.sh`
y `parity-nav.sh`. `run-bats.sh` dio 1819/1820 (el script sale 1). La única
falla es la intermitente de `tests/performance.bats` línea 180 (`finish
does not create a process per ignored directory`, `not ok 990`: 206
procesos con 20 directorios ignorados y 376 con 420).

En el log, los verbos resueltos en Go (líneas `go` y `go:`, sin `go-error:`
ni `go+reply-shell:`) pasan de 5568 a 5582. `go` sigue en 1994. `go:
walkthrough` pasa de 459 a 463 y entra `go: ui` (10). `go: start` sigue en
1287, `comments add` en 679, `go: compare` en 122, `go: workspace` en 50,
`clean` en 131, `forget` en 105 y `preview` en 21. Los fallbacks pasan de
458 a 454. Salen `walkthrough: borrador legacy en carpeta` (3) y
`walkthrough: la sesión recorta el rango` (1). `go-error:` sigue en 78 y
`go+reply-shell:` en 4. Los quince más repetidos que quedan son `reviewstep`
numérico (138), `workspace: reviewstep distinto de tip` (33), `undo con
paso` (18), `start: selector relativo al checkout` (10), `start: config
extensions` (10), `preview: reviewstep distinto de tip` (9), `start:
core.useReplaceRefs=false` (7), `refs de reemplazo` (7), `start: variable
GIT_SHALLOW_FILE` (6), `no es una rama review/*` (6), `faltan metadatos de
step` (6), `ruta de comentarios insegura` (5), `cursor o metadatos fuera de
rango` (5) y, empatados en 4, `variable GIT_SHALLOW_FILE` y `start:
remote.uploadpack` (siguen en 4 `start: fetch replace`, `reftable`, `origen
diverged`, `modo whole`, `el destino pisaría un archivo ignorado` y
`compare: comentarios previos`).

El 19/12/2026, con `remote.uploadpack` y el borrador del revisor en
`start --prepare`. `build.sh` limpio (`gofmt`, `go vet`). Las 23 paridades
(`parity-*.sh`) y las 5 carreras (`race-*.sh`), `fallas: 0` en Linux
(Docker, cwd `/tmp`) con el binario final. En Windows (Git Bash), con ese
binario, dieron 0 `parity-start.sh`, `parity-start-net.sh`,
`parity-status.sh` y `parity-nav.sh`. `run-bats.sh` dio 1820/1820 (código
0). La intermitente de `tests/performance.bats` línea 180 no falló en esta
corrida.

En el log, los verbos resueltos en Go (líneas `go` y `go:`, sin `go-error:`
ni `go+reply-shell:`) pasan de 5582 a 5589. `go` sigue en 1994. `go: start`
pasa de 1287 a 1294. `go: walkthrough` sigue en 463, `go: ui` en 10,
`comments add` en 679, `go: compare` en 122, `go: workspace` en 50, `clean`
en 131, `forget` en 105 y `preview` en 21. Los fallbacks pasan de 454 a
447. Salen `start: remote.uploadpack` (4) y `start: borrador del revisor en
--prepare` (3). `go-error:` sigue en 78 y `go+reply-shell:` en 4. Los
quince más repetidos que quedan son `reviewstep` numérico (138),
`workspace: reviewstep distinto de tip` (33), `undo con paso` (18), `start:
selector relativo al checkout` (10), `start: config extensions` (10),
`preview: reviewstep distinto de tip` (9), `start: core.useReplaceRefs=false`
(7), `refs de reemplazo` (7), `start: variable GIT_SHALLOW_FILE` (6), `no es
una rama review/*` (6), `faltan metadatos de step` (6), `ruta de comentarios
insegura` (5), `cursor o metadatos fuera de rango` (5) y, empatados en 4,
`variable GIT_SHALLOW_FILE` y `start: fetch replace` (siguen en 4
`reftable`, `origen diverged`, `modo whole`, `el destino pisaría un archivo
ignorado` y `compare: comentarios previos`). El resto de los (b) se
revisaron y se dejan: no hay otro camino común barato y seguro. `start: nada
para revisar` (2) es el caso que no es el review completo (`!full &&
fullBase == tip`); el completo ya muere en Go. El selector relativo al
checkout y `extensions.*` siguen a propósito.

## Inventario de lo que sigue en el shell

Conteo de la corrida de Bats del 19/12/2026 con el binario de este tramo
(5589 en Go, 447 fallbacks). El piso de partida, medido en la corrida
anterior del mismo día, era 5582 y 454. Cada fila es una línea `fallback:`
del log. La clase es (a) excluido por diseño (step numérico, undo con paso,
metadatos de step o cursor fuera de rango), (b) caso raro de seguridad o de
configuración que conviene dejar en el shell, o (c) camino común que falta
portar. Donde el log no lleva prefijo de verbo, la línea la comparten
`status`, `next`, `prev`, `save`, `continue`, `abort` y `finish`.

Este tramo sacó del shell, y la corrida ya no los lista: `start:
remote.uploadpack` (4, ahora `go: start`) y `start: borrador del revisor en
--prepare` (3, ahora `go: start`). No queda ningún (c). Siguen en el
código, con 0 en esta corrida: `walkthrough: el rango tiene un corte` (b:
`reviewrangefrom` que ninguna sesión vacía; lo cubre `parity-draft.sh`) y
`ui: no se pudo ejecutar` (b: `$GIT_REVIEW_UI` apunta a algo que Go no
lanza; lo cubre `parity-ui.sh`, el `exec` del verbo imprime el error).

`list` (23 `go: list`) no tiene fallback. `abort`, `continue`, `save`,
`status`, `next` y `prev` no tienen prefijo propio: están en la tabla sin
prefijo.

| Verbo | Motivo | Veces | Clase |
| --- | --- | --- | --- |
| (sin prefijo) | reviewstep distinto de tip | 138 | (a) |
| workspace | reviewstep distinto de tip | 33 | (a) |
| (sin prefijo) | undo con paso | 18 | (a) |
| start | selector relativo al checkout | 10 | (b) la vista del fetch no copia la topología del worktree; resolvería otro commit |
| start | config extensions | 10 | (b) `extensions.*` (`worktreeConfig`, reftable, config de un enlazado) arma otra vista |
| preview | reviewstep distinto de tip | 9 | (a) |
| start | core.useReplaceRefs=false | 7 | (b) |
| (sin prefijo) | refs de reemplazo | 7 | (b) |
| start | variable GIT_SHALLOW_FILE | 6 | (b) |
| (sin prefijo) | no es una rama review/* | 6 | (b) `symbolic-ref` y `rev-parse` no coinciden |
| (sin prefijo) | faltan metadatos de step | 6 | (a) |
| (sin prefijo) | ruta de comentarios insegura | 5 | (b) |
| (sin prefijo) | cursor o metadatos fuera de rango | 5 | (a) |
| (sin prefijo) | variable GIT_SHALLOW_FILE | 4 | (b) |
| start | fetch replace | 4 | (b) |
| (sin prefijo) | reftable | 4 | (b) |
| (sin prefijo) | origen diverged | 4 | (b) |
| (sin prefijo) | modo whole | 4 | (b) `next`/`prev` en whole lo rechaza el shell |
| (sin prefijo) | el destino pisaría un archivo ignorado | 4 | (b) |
| compare | comentarios previos | 4 | (b) la base ya tiene `.review/comments.md` o hay contextos |
| workspace | cierre de la review | 3 | (b) |
| start | un checkout anidado pasa a ser una carpeta del padre | 3 | (b) |
| start | shallow o grafts | 3 | (b) |
| start | config include con submódulos | 3 | (b) |
| (sin prefijo) | sesión de comentarios ajena | 3 | (b) |
| (sin prefijo) | finish sin salida registrada | 3 | (b) |
| (sin prefijo) | entrega de comentarios pendiente | 3 | (b) |
| config | opción de config | 3 | (b) |
| (sin prefijo) | config falló | 3 | (b) |
| (sin prefijo) | checkout anidado en un workspace finish | 3 | (b) |
| (sin prefijo) | abort de un caso raro | 3 | (b) |
| (sin prefijo) | workspace finish en un checkout enlazado | 2 | (b) |
| walkthrough | ancestros con refs de reemplazo | 2 | (b) |
| start | árbol sucio | 2 | (b) |
| start | variable GIT_REPLACE_REF_BASE | 2 | (b) |
| start | variable GIT_NO_REPLACE_OBJECTS | 2 | (b) |
| start | variable GIT_INDEX_FILE | 2 | (b) |
| start | update-ref | 2 | (b) |
| start | ruta citada en el rango | 2 | (b) |
| start | refspec hacia una rama local | 2 | (b) |
| start | pseudo-ref del gitdir | 2 | (b) |
| start | nada para revisar | 2 | (b) |
| start | fetch | 2 | (b) |
| start | copia de refs | 2 | (b) |
| start | base ausente en el remoto | 2 | (b) |
| start | ancestros con refs de reemplazo | 2 | (b) |
| (sin prefijo) | shared del repositorio inseguro | 2 | (b) |
| (sin prefijo) | sesión de comentarios ajena o inválida | 2 | (b) |
| (sin prefijo) | ruta citada en las ediciones | 2 | (b) |
| (sin prefijo) | review-fixes ya existe | 2 | (b) |
| preview | faltan metadatos de step | 2 | (a) |
| (sin prefijo) | otra sesión de comentarios ocupa el destino | 2 | (b) |
| (sin prefijo) | no hay review guardada con ese nombre | 2 | (b) |
| (sin prefijo) | la preparación cambió después del finish | 2 | (b) |
| (sin prefijo) | historia que un workspace no admite | 2 | (b) |
| (sin prefijo) | historia injertada | 2 | (b) |
| (sin prefijo) | el borrador archivado chocaría con el vivo | 2 | (b) |
| (sin prefijo) | destino de comentarios con conversión de fin de línea | 2 | (b) |
| (sin prefijo) | conflicto de nombres de rama | 2 | (b) |
| comments diff | config falló | 2 | (b) |
| clean | vuelta por reflog | 2 | (b) |
| clean | cierre con journal | 2 | (b) |
| (sin prefijo) | claves de walk con otro modo | 2 | (b) |

Una vez cada uno, todos (b) salvo `clean: reviewstep distinto de tip` (a):

- start: `variable GIT_GRAFT_FILE`, `un archivo reemplaza un checkout anidado`, `rev-parse`, `refs de reemplazo`, `el guard de un checkout anidado rechaza el destino`, `el destino quita un submódulo poblado`, `el destino pisaría un archivo ignorado`, `checkouts anidados`.
- walkthrough: `mkdir`.
- compare: `update-ref`, `el guard de un checkout anidado rechaza el destino`, `ancestros con refs de reemplazo`.
- preview: `variables GIT_* al entrar a la raíz`.
- clean: `reviewstep distinto de tip` (a).
- forget: `sesión de comentarios ajena o inválida`.
- comments add: `review sin captura de comentarios`, `reftable`, `refs de reemplazo`, `operación falseada: git`.
- comments prepare: `sesión de comentarios ajena`, `ruta de comentarios insegura`, `operación falseada: git`.
- comments renumber: `operación falseada: git`.
- comments diff: `shared del repositorio en conflicto`, `operación falseada: git`.
- comments entries: `shared del repositorio en conflicto`.
- comments paths: `sin review activa`.
- (sin prefijo) finish y custodia: `árbol de trabajo sucio`, `versión de comentario`, `variable GIT_REPLACE_REF_BASE`, `variable GIT_NO_REPLACE_OBJECTS`, `update-source sin mover la rama`, `tip de comentarios`, `submódulo en las ediciones`, `submódulo en el índice`, `snapshot de undo ausente`, `sin retorno registrado`, `sin rama de retorno`, `shared del repositorio en conflicto`, `revisiones de comentarios retenidas`, `review sin sesión de comentarios`, `rama de retorno en otro worktree`, `rama de la review en otro worktree`, `otra review pausada reclama el borrador`, `origen occupied con update-source`, `origen diverged con update-source`, `origen behind en un workspace finish`, `origen behind`, `no se pudo escribir el cursor`, `límite de comentarios inválido`, `la rama de origen no está en la punta`, `la rama de origen cambió después del finish`, `faltan metadatos`, `falta reviewtip`, `falta reviewsavedlower`, `entrega de comentarios en otra rama`, `el destino tiene rutas dentro de un checkout anidado`, `documento retenido ausente`, `contexto de comentarios ajeno`, `claves de step con otro modo`, `cierre pendiente`, `cero o varias reviews guardadas`.

No queda ningún (c). `start: selector relativo al checkout` (10) y `start:
config extensions` (10) se dejan en el shell a propósito: el primero
resolvería otro commit y el segundo necesita una vista distinta de la que
arma la copia del config. El resto de la tabla es (a) o (b); ninguno de
esos (b) es un camino común que se pueda portar sin cambiar el commit que
se revisa o sin saltear una comprobación.

## Qué falta para una migración real

- **Verbos grandes:** lo que `start` con red todavía no cubre (
  `--keys`,
  refspecs ambiguos, shallow, en un worktree enlazado los refspecs hacia
  una rama local, las bases `HEAD` / `main-worktree/` / `worktrees/` y un
  archivo suelto del gitdir, Git sin `--no-write-fetch-head`, una base con
  nombre que el remoto no anuncia cuando el rango no es el review completo,
  el árbol sucio del start remoto antes del fetch y un fetch que falla).
  `--local` sin `--offline`, el pliegue de una base ya mergeada, un review
  completo sin base y los rechazos posteriores a un fetch que sí ocurrió ya
  salen en Go. Siguen en el shell los casos de `finish`, `save`, `continue`
  y `abort` que hoy vuelven (`--update-source` con el origen abierto en otro
  worktree o movido después del finish, el `finish --resume` de un step con
  `reviewstep` numérico, un `reviewresume=conflict` en el lugar, el formato
  `patch` y un journal de origen ilegible, un retorno sin registrar —el
  shell lo busca en el reflog— y un `reviewreturncommit` que ya no pela).
  `--force` suelto y `--abort --force` ya están en Go. `save` y `abort` de un
  `reviewreturncommit` que sí pela vuelven con `switch --detach`.
  `continue` de una review administrada con `reviewstep=tip` ya está en Go.
- **Workspaces administrados:** el `finish` común de un checkout
  administrado, `finish --workspace`, `--onto-source`/`--update-source` en
  un checkout administrado y sus `finish --abort` ya están en Go
  (`wsfinish.go`, `wsource.go`). Siguen en el shell: el abort de un cierre
  hacia el origen cuya rama se movió o está en otro worktree, o de un cierre
  anterior al journal (salida enlazada sin `reviewworkspacesourceundo`).
  `finish --resume` de un cierre pendiente (`workspace finish --resume-close`
  y `--close-resolved`) ya está en Go, salvo un `reviewstep` numérico, el
  formato `patch`, un journal ilegible y una salida o un progreso que el
  shell nombraría antes de escribir. `start` y
  `compare` con `--isolated` o `--workspace`, `workspace open` (y su
  `status`/`next`/`prev`/`diff`) y el `continue` administrado de
  `reviewstep=tip` ya están en Go, igual que `workspace checkout`, `finish`,
  `resume` (formato `tree`), `launch`, la ayuda y `start`/`compare`
  `--prepared` (también con `--isolated`). Siguen en el shell, antes de
  escribir: un padre de destino que no existe, `start` sin rama, `--local`
  junto a `--isolated`, un `reviewstep` numérico en `checkout` o `finish`,
  el `resume` en formato `patch`, el cierre `--with-shared` de una review
  activa y la respuesta de `save --porcelain`.
- **Checkouts anidados:** `start`, `save`, `abort` y `continue` cubren el
  checkout retenido que queda donde está; vuelven al shell cuando el destino
  lo convierte en carpeta (`--paths`), en archivo (`--replace`) o lo quita
  con recursión (`--remove`), cuando hay que traspasar archivos entre el
  padre y el checkout retenido (el `hold`/`restore` de
  `review_checkout_tree`), cuando su guard lo rechaza y, con `core.ignoreCase`,
  cuando el pliegue ASCII y el Unicode no coinciden. `finish` con submódulos
  sigue en el shell.
- **Lo que la respuesta de `save --porcelain` deja en el shell:** el walkthrough
  del autor. `config --porcelain` suelto sí lo informa.
- **Lo que `comments` deja en el shell:** la ayuda, el editor de `add`, y los
  textos o documentos con NUL, UTF-8 inválido o `CR CR LF`.
- **Step que no es `reviewstep=tip`:** el checkout materializado y su banco
  de ediciones. `status`, `next`/`prev`, `save`, `continue`, `preview` y el
  `clean` que borraría esa review, y el `finish --resume` de esa sesión,
  siguen en el shell. Si `clean` sólo salta
  esa rama porque está checked out, se queda en Go.
- **`clean`, `forget`, `preview` y `compare`:** el camino común ya está en
  Go, incluido el cierre a workspace de un directorio ordinario y
  `forget --saved`/`--draft`. Siguen en el shell, antes de escribir: en
  `clean`, el journal, el checkout enlazado al origen, la vuelta por reflog,
  republicar comentarios de una review terminada, una comparación con
  `reviewundoouthead`, un `reviewstep` numérico que se borraría y un nombre
  que el shell parte; en `forget`, un borrador que no es texto plano y una
  sesión de comentarios ajena; en `preview`, el replay de un `reviewstep`
  numérico y su `--3way`; en `compare`, un `fetch:` que abre la comparación
  (sin `--prepare`), `--draft` junto a `--isolated` y un tip que ya tiene
  comentarios. Las consultas (`--sources`, `--prepare` local y con `fetch:`,
  `--release`), `--draft` de un borrador ya pinado, `--prepared`,
  `--isolated` sin `--draft` y `--workspace` ya están en Go.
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
  verdad hay que portar lo que queda de `start` (`includeIf` con
  submódulos, shallow y refspecs ambiguos), el step materializado y lo que `walkthrough`
  deja afuera (ancestros con reemplazo y un `mkdir` que falla), o achicar el
  armado. El descendiente legacy y el from de la sesión de `draft`, y el
  verbo `ui`, ya entran a Go. `remote.uploadpack` y el borrador del revisor
  en `start --prepare` también.
  `--local` sin `--offline`, el `finish --resume` común y `compare --prepare`
  con `fetch:` ya entran a Go. `draft` con red lee las refs que ya están:
  no llama a `fetchRemoteTip`.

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
experiments/go-dispatcher/parity-abort.sh /tmp/gr-stub /tmp/gr-abort   # en Docker: apk add findutils
experiments/go-dispatcher/parity-managed.sh /tmp/gr-stub /tmp/gr-managed   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/race-abort.sh /tmp/gr-stub /tmp/gr-abort-race
experiments/go-dispatcher/parity-start.sh /tmp/gr-stub /tmp/gr-start   # en Docker: apk add findutils
experiments/go-dispatcher/parity-start-net.sh /tmp/gr-stub /tmp/gr-start-net   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-finish.sh /tmp/gr-stub /tmp/gr-finish   # en Docker: apk add findutils
experiments/go-dispatcher/parity-worktree.sh /tmp/gr-stub /tmp/gr-worktree   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/race-finish.sh /tmp/gr-stub /tmp/gr-finish-race
experiments/go-dispatcher/parity-wsfinish.sh /tmp/gr-stub /tmp/gr-wsfinish   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/race-wsfinish.sh /tmp/gr-stub /tmp/gr-wsfinish-race   # sólo Linux; correr con bash
experiments/go-dispatcher/trace-finish-count.sh /tmp/gr-stub /tmp/gr-finish-trace
experiments/go-dispatcher/parity-draft.sh /tmp/gr-stub /tmp/gr-draft   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-ui.sh /tmp/gr-stub /tmp/gr-ui   # en Docker: apk add bash; correr con bash
experiments/go-dispatcher/trace-draft-count.sh /tmp/gr-stub /tmp/gr-draft-trace
experiments/go-dispatcher/parity-walkthrough.sh /tmp/gr-stub /tmp/gr-walkthrough   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-comments-add.sh /tmp/gr-stub /tmp/gr-cadd   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/trace-comments-add-count.sh /tmp/gr-stub /tmp/gr-cadd-trace
experiments/go-dispatcher/parity-comments-write.sh /tmp/gr-stub /tmp/gr-cwrite   # en Docker: apk add bash findutils; correr con bash. Más de media hora en Git Bash
experiments/go-dispatcher/parity-config.sh /tmp/gr-stub /tmp/gr-config   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-clean.sh /tmp/gr-stub /tmp/gr-clean   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-forget.sh /tmp/gr-stub /tmp/gr-forget   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-preview.sh /tmp/gr-stub /tmp/gr-preview   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-compare.sh /tmp/gr-stub /tmp/gr-compare   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/parity-workspace.sh /tmp/gr-stub /tmp/gr-workspace   # en Docker: apk add bash findutils; correr con bash
experiments/go-dispatcher/trace-isolated-count.sh /tmp/gr-stub /tmp/gr-iso-trace
experiments/go-dispatcher/trace-workspace-count.sh /tmp/gr-stub /tmp/gr-ws-trace
experiments/go-dispatcher/trace-preview-count.sh /tmp/gr-stub /tmp/gr-preview-trace
experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench   # tiempos de las tres variantes
BENCH_ONLY=draft experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-draft
BENCH_ONLY=comments-add experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-cadd
BENCH_ONLY=panel experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-panel
BENCH_ONLY=start experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-start
BENCH_ONLY=start-net experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-start-net
BENCH_ONLY=abort experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-abort
BENCH_ONLY=finish experiments/go-dispatcher/bench.sh 15 /tmp/gr-bench-finish
```

En Linux, usar `build/git-review-go-linux-amd64` en lugar del `.exe`.
