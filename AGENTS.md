# CLAUDE.md

## Flujo de integración

La rama principal de este repositorio es **`main`**. Por preferencia expresa de
Ezequiel, los cambios se commitean y se pushean directamente a `main`. No crear
ramas de trabajo ni pull requests salvo que lo pida explícitamente. El seguimiento
de CI y sus correcciones continúan sobre `main`.

## Qué es esto

Una herramienta para revisar pull requests con un **recorrido guiado y contexto**: por dónde
empezar, por qué cambió cada archivo y qué merece atención. Apunta especialmente a revisar
cambios de agentes de IA, y también sirve para PRs escritos por personas. El walkthrough lo
aporta el autor, un agente o el propio revisor. Leer y dejar observaciones ya es un uso completo;
ejecutar pruebas y corregir código amplía ese flujo cuando hace falta. Para presentación y
adquisición, consultar primero `.agents/product-marketing.md`.

La base es un único binario en Go, `git-review`, con la forma `git review <verbo>`, al estilo
de `git bisect`/`git stash`. `git review start` materializa el diff del PR como cambios
*staged y sin commitear* sobre una rama `review/<branch>` en el checkout actual por defecto.
Leer commit por commit usa el mismo árbol editable del PR completo.
Las sesiones por commits de la 0.10, que materializaban un solo commit, sólo se
pueden descartar.
Start y Compare abren un checkout enlazado con `--isolated` o si
`reviewworkflow.checkout=isolated`. En esas sesiones, `save` y `abort` conservan
la carpeta. `continue` restaura la review en otra carpeta y `git review finish`
prepara las correcciones en una salida aislada. No hace falta editar código para
aprovechar el recorrido. Ver `CLI.md` para la superficie completa de comandos.

Sólo `git review finish --workspace <dir>` crea un repositorio independiente: es la
salida de un cierre, con las correcciones staged sobre el tip fijado y Shared en el
mismo árbol. Se arma en un solo paso y sin conflictos posibles; si no se completa, se
borra. El verbo `workspace` y las opciones `start --workspace` y `compare --workspace`
se retiraron.

## Dónde está cada cosa

| Documento | Qué contesta |
|---|---|
| `AGENTS.md` (este) | Las reglas vinculantes y el mapa del estado. Lo mínimo para no romper nada. |
| `.agents/product-marketing.md` | Público, problema, propuesta principal y límites de las afirmaciones de producto. |
| `CONTRIBUTING.md` (raíz + uno por cliente) | Cómo construir, correr, testear y empaquetar cada pieza. |
| `decisiones.md` | Por qué cada cosa es como es: el bug que la motivó, la alternativa descartada. |
| Comentarios del código | El rationale por función. |
| `contracts/client-product-surface.yaml` | El canónico anti-drift de los tres clientes. |
| `README.md` / `README.es.md` | Presentación, instalación e inicio rápido del producto. |
| `CLI.md` / `CLI.es.md` | Referencia completa de comandos y flujos avanzados. |

**Ante una duda genuina, preguntá.** Si hay una decisión de diseño o una ambigüedad real que no se
resuelve leyendo el código, preguntarle al usuario suele ser más certero y económico que explorar a
ciegas o adivinar y rehacer.

## Comandos

**Todo lo que se puede correr en el contenedor se corre en el contenedor.** No es preferencia: en
Windows crear un proceso cuesta ~50 ms contra ~1 ms en Linux y las dos suites son básicamente
procesos, así que la misma spec mide 15,0 s nativa contra 0,69 s adentro (~22×). CI igual corre todo
en runners reales de ubuntu, macos y windows: el contenedor no saltea nada. Ver `decisiones.md` §1.

```sh
./lint-docker.sh                      # shellcheck: los archivos que lintea CI
./lint-docker.sh algun-script.sh      # uno solo, mientras iterás

./tests/run-docker.sh                 # las dos suites de la CLI, Bats y Go
./tests/run-docker.sh install.bats    # un archivo (o cualquier arg/path de bats)
./tests/run-docker.sh TestCommentsAdd # tests de la suite en Go (como go test -run)
./tests/run-docker.sh --coverage      # qué sentencias de cli/ no corre ningún test (coverage/)

./tests/differential/run-docker.sh    # secuencias al azar contra una versión publicada

./vscode-extension/test/run-docker.sh             # integración de la extensión
./vscode-extension/test/run-docker.sh open-entry  # las specs que matcheen

./tests/sandbox.sh        # PR de juguete para probar --step y walk a mano
./tests/sandbox-min.sh    # el hermano vacío: sin walkthrough ni reviewworkflow.base,
                          # la única forma de ver la pantalla de setup del panel
```

Los tests del instalador de PowerShell (`*-ps1.bats`) necesitan `pwsh`, que no está en el
contenedor: solo corren de verdad en CI / en Windows local.

Gradle (JetBrains), `dotnet`/`build-vsix.ps1` (Visual Studio) y npm (VS Code) van en el
`CONTRIBUTING.md` de cada cliente.

## Arquitectura

La CLI es el módulo Go `cli/`, un solo `package main` sin dependencias. `cli/main.go` entra y
`cli/dispatch.go` elige el verbo; cada verbo tiene su archivo (`start.go`, `finish.go`,
`walk.go`, `comments_*.go`…), que empieza diciendo qué contiene. Git es el único motor: se lo
invoca como proceso.

- **`cli/gitcmd.go`** lanza todo proceso de git, así que también es el punto seguro donde se
  atiende una señal (`signals.go`). Un comando que escribe registra cómo deshacerse con `armUndo`
  y protege con `shield` lo que ya pasó su punto de no retorno. Una operación a medias no queda
  ni por un error ni por un Ctrl+C.
- **`cli/inject.go`** es la inyección de fallas de las pruebas. Sólo existe con `-tags testhooks`;
  el binario que se publica no la tiene.
- **`cli/complete.go`** decide qué ofrece Tab. Los scripts de `completions/` sólo le pasan la línea
  con `git review __complete <shell> <palabra>...`. Un verbo o una opción nueva se agrega ahí:
  `complete_test.go` lo compara con la ayuda y falla si falta. Ver `decisiones.md` §44.
- **`bin/`** es salida de compilación (`cli/build.sh`) y no está en git. Las pruebas Bats corren
  ese binario; la suite en Go compila el suyo.
- Un verbo inexistente da `error:` a stderr y sale distinto de cero. Git mínimo: 2.23, que CI
  prueba en `legacy-git.yml`.

### Modelo de estado — dónde vive el estado del review

Las sesiones son stateful y guardan todo en los datos de git del repo, **nunca en archivos del
working tree**. El detalle de cada pieza está en `decisiones.md` §2-§8; esto es el mapa.

**Ramas**

| Ref | Qué es |
|---|---|
| `review/<branch>` | Review activo |
| `review-fixes/<branch>` | Ediciones extraídas por `finish` |
| `review-saved/<branch>` | Review pausado por `save` |

**Config por rama** (`branch.review/<x>.review*`) — se lee **una vez por comando** y ausente no es
lo mismo que vacío: una clave borrada a mano tiene que dar un diagnóstico.

| Clave | Modo | Qué lleva |
|---|---|---|
| `reviewmode`, `reviewsource`, `reviewtip` | todos | Modo y origen de la review |
| `reviewworkspacefinish` | finish aislado | Carpeta de salida verificada y marcador de sesión cerrada |
| `reviewreturn`, `reviewreturncommit` | revisión in-place | Rama o commit con HEAD separado desde el que se abrió la revisión |
| `reviewworkspacepending` | finish aislado | Carpeta de salida recuperable para reanudar o deshacer |
| `reviewworkspacesourceundo` | finish aislado sobre la rama del PR | Tip local anterior o ausencia y checkout que tiene la rama del PR |
| `reviewrangefrom` | `--from` | Corte de la review que hereda el borrador |
| `reviewstart`, `reviewcount`, `reviewstep` | `step` | Rango y cantidad. `reviewstep` es siempre `tip`; un número es una sesión de la 0.10 |
| `reviewreadstep` | `step` | Cursor de lectura |
| `reviewwalkstep`, `reviewwalkcount`, `reviewwalkbase` | `walk` | Cursor de lectura (1-based), guard y lower bound |
| `reviewwalkfromdraft` | `walk` | El orden caminado salió del borrador del revisor |
| `reviewdraft` | **todos** | Bajo qué nombre vive el borrador de esta review |
| `reviewworkspacepath` | aislado | Ruta del checkout activo o conservado tras guardar |
| `reviewworkspacehistory` | Start / Save / Continue | Registra que la review usó ajustes locales de historia que impiden transferirla a un repositorio independiente |
| `reviewcomparebase`, `reviewcomparetarget` | `compare` | OID inferior fijado y etiqueta original del destino, independientes del cursor |
| `reviewcommentscontext`, `reviewcommentssession`, `reviewcommentsowner` | **todos** | Contexto opaco, sesión exclusiva y gitdir propietario de los comentarios |

El guard de metadata de `finish` **aborta si hay claves de step sin `reviewmode=step`**, y hay un
guard espejo para las de walk. Por eso las claves de walk son propias y nunca se reusan las de step.
`reviewdraft` y las tres claves de comments son comunes a todos los modos y no
se interpretan como metadata de step o walk. El owner de comments es el
`--absolute-git-dir`: encontrar config compartida desde otro worktree no permite
adoptar sus archivos.

**Otros refs y claves**

- **Refs de ediciones:** `refs/review-edits/<src>/<step>` y `refs/review-saved-edits/` son de
  sesiones de la 0.10. Nada las escribe; `abort`, `clean` y `forget` las borran.
- **Marcadores `--delta`:** `reviewworkflow.<src>.reviewed` registra el último tip revisado. Una
  review **completada** los conserva a través de `clean`; un start abandonado los revierte. Se
  borran a mano con `git review forget --delta`.
- **Entradas de config:** `reviewworkflow.base` (dónde se integran los PRs — **sin default**, un
  review completo falla sin él), `reviewworkflow.remote` (default `origin`),
  `reviewworkflow.advice` (default **encendido**, ver *Advice* abajo) y
  `reviewworkflow.checkout` (default `current`, con `isolated` como opción).
  Son claves `git config` por repo.

Start, Compare y Forget comparten `fetchSource` (`cli/refspec.go`) para mapear un nombre de seguimiento
a una ref del servidor, incluidas refs de PR. Start aplica el fetch configurado en una vista
temporal que conserva los gitdirs y las refs de todos los worktrees. Git resuelve las expresiones
completas en esa vista y la CLI fija
los OID que consumen las ofertas, el borrador y Start. Para Delta y
`--from`, una base configurada que falta no impide revisar el rango. Si está disponible,
permite excluir los cambios ya integrados.

La vista conserva las opciones de comando efectivas de cada repositorio,
incluidos los includes condicionales de `git -c` y `GIT_CONFIG_COUNT`. Se
cargan una sola vez, en el mismo orden y ámbito, con condiciones por gitdir:
duplicar los valores heredados altera las opciones acumulativas y reutilizar
los del padre en un submódulo cambia su configuración. Con Git anterior a 2.32
no se puede dar otro archivo global: `aroundGlobals` agrega los valores que la
vista pierde, y rechaza el fetch si no puede conservar su orden.

Start y Compare fijan los rangos de sesión en refs privadas del worktree con una
clave plana por nombre. Cuando la sesión tiene rango fijado, la ref y la rama
se crean en la misma transacción antes del checkout. Se siguen leyendo las
refs anteriores. Las operaciones apuntadas sobre refs de ediciones o Undo
seleccionan únicamente las refs que pertenecen a esa rama.

Save y Continue reservan la rama destino antes de copiar las ediciones y
conservan las refs y el borrador de origen hasta entregar la sesión. Start,
Compare y Continue pueden revertir un checkout fallido mientras se pueda
volver sin pisar trabajo nuevo. Los fallos posteriores conservan las copias
disponibles para recuperar la review. El detalle está en `decisiones.md` §18.

**Archivos del walkthrough** — dos son del **autor** y van trackeados al PR; los tres del **revisor** viven
en el gitdir, así que no se commitean, no se stagean, `git status` no cambia en ningún momento y
`finish` no se los puede llevar a `review-fixes/`:

| Archivo | Dónde | Qué es |
|---|---|---|
| `.review/walkthrough.md` | trackeado | El walkthrough del autor |
| `.review/walkthrough-guide.md` | trackeado | La guía de autoría **compartida** |
| `<gitdir>/review-walkthrough/<src>.md` | gitdir | El **borrador del revisor** |
| `<gitdir>/review-saved-walkthrough/<src>.md` | gitdir | El borrador archivado por `save` |
| `<git-common-dir>/review-walkthrough-guide.md` | gitdir | La guía de autoría **propia** |

Los borradores conservan las rutas existentes. Cuando un componente `.md`
podría ocupar la ruta de otro borrador, el archivo vive bajo
`.names/<src>/.draft.md` en su mismo almacén, activo o archivado.

**Registros porcelain** — `config --porcelain` emite `draft`, `guide` y `walkthrough`;
`status --porcelain` emite `draft` de presencia; `list --porcelain` emite `branch-draft`. Las guías
y el walkthrough se emiten **siempre**, exista o no el archivo: la ausencia se reporta, no se
implica con el silencio. Los `draft` solo cuando hay. Detalle en `decisiones.md` §8.

**Comentarios de revisión** — `git review comments` mantiene Local y Shared
independientes en `<gitdir>/review-comments/`. `contexts/<token>/manifest`
registra la identidad; `sessions/<token>/` guarda preparación y baselines;
`results/<context>/<generation>/` conserva Local y metadata después de entregar
Shared, o el par recuperable si quedó pendiente; `current` lo publica por rename.
Ausente y vacío son distintos. Los tokens se validan antes
de construir rutas y las observaciones nunca se usan como nombres internos.

Cada start/compare obtiene una sesión exclusiva, incluso antes de confirmar
contexto. Consultar una sesión antigua no inicializa custodia. Save/continue
transfieren el custodio del mismo directorio; perder sus claves no permite borrar
una preparación cuyo manifest todavía reclama la rama. Los documentos no entran
en el banco de ediciones. Los comentarios de compare son sólo Local y se conservan automáticamente al cerrar
o limpiar la comparación, sin conservar código. No hay acción Save comments en los
clientes. La CLI conserva `comments save` como checkpoint opcional compatible.

Finish conserva Local privado y entrega Shared modificado, después del
código, como `.review/comments.md` staged junto con las correcciones, sin commit/push adicional. Un fallo
posterior al código registra el cierre parcial y deja una preparación recuperable.
Shared se prepara desde la rama, nunca desde un resultado Shared privado anterior.
Después de entregar y publicar la recuperación se elimina su preparación editable;
las baselines siguen siendo snapshots internos. Fuera de una review, Shared se
lee del `.review/comments.md` del working tree actual, incluso sin estado privado.
Comments vive entre Walkthrough y Compare en el pie del panel principal.
La sección se mantiene visible después de consultar la CLI, con un estado vacío
independiente para Local y Shared cuando no hay documento de ese tipo. Una
consulta pendiente o fallida no se presenta como ausencia de comentarios.
Si hay Shared del repositorio y una preparación guardada, el panel muestra el
del repositorio. Local sigue saliendo de la sesión guardada aunque coincida el
contexto; esa proyección conserva la custodia y los permisos de la sesión.
La consulta `--all` conserva ambas rutas de Shared para custodia.
Agregar requiere una sesión activa. Save/Continue conserva ambas preparaciones;
Undo devuelve la actual sin resucitar entradas borradas y Cancel descarta la pasada,
respetando los comentarios originales de la rama.
Prepare reintenta sólo prosa, sin adoptar un destino concurrente como baseline.
Un marcador portable conocido también contrasta su historia al cambiar de nombre
de rama: una historia incompatible exige el selector existente. Elegir Start a new review
en ese caso conserva el Shared entrante, cambia sólo su identidad y separa Local;
continuar recupera el Local anterior. Un renombre compatible no pide elección.
El selector explica ambas consecuencias sobre Local y dice que Shared viene de
la rama en ambos casos. El formulario aclara el destino privado o compartible
del comentario nuevo; elegir contexto y elegir destino son preguntas distintas.
Esta copy se declara en `comments_composer` y se usa en los cuatro clientes.
La entrega stagea sólo ese path bajo el lock del índice, conservando las demás
entradas y rechazando una versión concurrente ya stageada. Undo incorpora
únicamente la escritura propia al guard de salida; vuelve con
la prosa actual y se niega a sobrescribir una preparación editada desde un
editor antiguo. Las revisiones de publicación quedan en el manifest del resultado.
Undo restaura además el resultado anterior al cierre (o su ausencia), registrado
en ese mismo manifest, para que cancelar después descarte la pasada deshecha.
El blob de entrega sale de la preparación y su OID gobierna tanto el índice
como el manifest publicado; el working tree nunca vuelve a ser la fuente de
staging. Antes de liberar la preparación se comprueban sus bytes, el destino y
la entrada stageada. Una divergencia conserva la preparación pendiente y visible.
La comparación con la baseline entrante acepta sólo la conversión LF/CRLF
habilitada por Git para esa ruta, sin ejecutar filtros y conservando prosa,
espacios y salto final. El blob entregado sigue saliendo de la preparación.
Shared del repositorio con entradas sin resolver en el índice informa una
revisión ilegible, sin conteo, y rechaza Entries/Diff hasta resolver el merge.

Comments tiene consultas porcelain propias: no amplía los registros existentes
de status/config/list. Status informa ambas rutas, revisiones y diagnósticos sin
cuerpos ni resolución histórica por entrada. `unreadable` no habilita escritura.
Entries/diff usan ordinal físico y revisión, nunca número visible como identidad;
entries incluye prosa completa por líneas escapadas y alcance/lado; los clientes
muestran lista y detalle sin exigir el Markdown abierto. Los rangos se señalan
sobre el lado original, y Delete también está disponible para Local conservado
y Shared pendiente después de Finish. Shared ya entregado se consulta desde el
repositorio. Los diffs usan sus OID originales y paths literales desde la raíz, sin fetch
implícito, ext-diff, textconv ni sustitución por HEAD. Ver `decisiones.md` §17.
El explorador no ofrece diff para comentarios generales o sin ubicación. Su
borrado individual usa `delete --entry` con ordinal físico y revisión capturada;
conserva los bytes y números de las demás entradas, el documento y su entrega
pendiente. Recarga la CLI y permanece abierto, incluso vacío.

## Reglas duras

### Código de la CLI

- **`cli/` no tiene dependencias** y sus comentarios van en inglés: dicen lo que el código no
  puede decir, no lo que hace la línea siguiente.
- **Antes de la primera escritura van todos los rechazos.** Lo que se escribe después tiene su
  `armUndo` al lado.
- **Shell sólo en los instaladores, los scripts del repo y los puentes de `completions/`** (cada uno
  en el lenguaje de su shell). El resto, en POSIX (`sh`) con `set -eu`: nada de
  bashisms, nada de `A && B || C` como if-then-else (SC2015), y las ediciones in-place a través de
  un archivo temporal, porque GNU y BSD difieren en `sed -i`.
- **Espejar los idioms de git.** Principio rector: preferir diseños consistentes con git nativo
  (omitir el arg para la rama actual, `--` para terminar el parseo, riesgo asimétrico en los verbos
  destructivos) antes que inventar comandos nuevos.

### La copy de los paneles

Detalle y el porqué de cada una en `decisiones.md` §15. Vale para los tres clientes; **no** para la
CLI, cuyo público eligió la terminal y donde el vocabulario de git es el correcto.

- **El próximo paso se dice sólo si está FUERA del panel.** Si es un botón que ya está en pantalla,
  el botón *es* el texto. Nombrar en prosa un comando que un control de al lado corre está
  prohibido: es lo que hacía el banner de cierre con `finish --abort` y `clean --keep-fixes`.
- **Tres capas, y el mecanismo nunca en la primera.** Etiqueta (1-3 palabras) → contexto (una
  oración, sólo si el resultado no es obvio o no tiene vuelta atrás) → detalle técnico (el comando,
  el stderr, la ruta) siempre a un clic. **Un tooltip no es un lugar para un argv:** dice qué le
  pasa al objeto de su fila, en imperativo.
- **Se confirma lo que no se puede deshacer, y nada más.** Un cartel que aparece siempre deja de
  leerse, y entonces tampoco se lee el que importa. `startReview` no confirma a propósito, y vale
  para los DOS caminos que llegan al start: el asistente y *Validate and start*.
- **Un diálogo de confirmación se abre en UN solo lugar por cliente, y esa puerta toma el id.**
  `UiMessages.confirm`, `GitReviewDialogs.Confirm`, `confirmMutation`. Es lo que hace que
  `confirms:` del canónico **gobierne** en vez de sólo describir: antes la tabla existía y nadie la
  consultaba —un `if` de cuerpo vacío en JetBrains, un `default:` no-op en Visual Studio, nada en
  VS Code—, así que sacar una confirmación no ponía nada en rojo. Tres gates, en los tres:
  la tabla == el canónico, todo id declarado **pasa por la puerta** (leyendo el argumento, no
  buscando el nombre suelto en el archivo) y **no hay ningún otro modal**. Única excepción, y está
  declarada en los tres: `walkthroughInit`, que elige entre dos cursos en vez de confirmar.
  Detalle en `decisiones.md` §15.2.
- **Lo que el panel muestra no se notifica.** Toda mutación refresca el panel antes de hablar, así
  que en el camino feliz el acuse ya está en pantalla y el toast lo repite. No notifican: crear un
  borrador (deja su fila), `walkthrough build` (deja el badge al día y abre el archivo) ni un
  `finish` que quedó `pending` (deja su banner). Sí notifican los que el panel no puede contestar:
  un `update` de borrador (los tres números del registro `merged`), copiar al portapapeles, y el residual de
  `finish` sin banner. **Cuál de los dos es se decide por lo que se pidió, nunca leyendo la salida
  de la CLI** — de ahí el `update` en `DraftFlowState.Create` y el retorno nullable de
  `finishSuccess`.
- **El panel se revela, no se notifica — y sólo cuando nace un bloque que antes no estaba.**
  «Lo que el panel muestra no se notifica» supone que el panel está *a la vista*, y el borrador nace
  en el asistente, que corre sobre el editor. `reveals:` del canónico lista las cuatro mutaciones que
  lo traen al frente **sin robar el foco** (`show(true)`, `ToolWindow.show()`, `ShowNoActivate`), y
  la lista es corta a propósito: un panel que salta siempre deja de significar que pasó algo. Misma
  forma que `confirms:` —una puerta por cliente que toma el id, y tres gates— porque nació con ellos:
  una tabla sin gate nace decorativa. No cubre el scroll.
- **El panel no contesta antes de haber mirado.** Hasta la primera situación resuelta dice
  «Reading the review state…» (`waiting_text` del canónico, con gate en los tres) y nada más — y en
  VS Code el modelo que el webview guardó **no** repinta `cli-missing`/`cli-outdated`/`error`: son
  respuestas sobre el entorno, y repintarlas de memoria es el cartel apareciendo «mientras carga».
  Decir que la CLI no está pide **evidencia** de ausencia (un fallo que la nombre); un timeout, un
  exit code cualquiera o un spawn que falló por otra cosa se **reintentan** antes de publicar nada.
  Detalle en `decisiones.md` §15.5.
- **Advice: en verde, un cliente no reenvía las notas que ya tiene.** La CLI las apaga en el origen
  —los tres invocadores exportan `GIT_REVIEW_ADVICE=0`, un lugar por cliente— porque distinguirlas
  del lado del panel sería parsear salida humana. **Advice es una pregunta, no una lista:** ¿quien
  invoca ya tiene esto? Sí de dos formas —ofrece un comando o un flag (tiene el botón), o es estado
  que ya viaja como registro porcelain (tiene la fila)—. Todo lo demás se imprime igual: una entrada
  que el PR ya no cambia, un cursor que se movió, una rama que difiere de la local. La línea es esa,
  **no** cuán larga es la nota. Una nota mixta conserva su estado y pierde su oferta
  (`adviceSuffix`). Gate: `tests/suite/advice_test.go`, que prueba las dos mitades. Detalle en
  `decisiones.md` §15.2.
- **El `stdout` de un verbo no se reenvía tal cual.** Termina en el comando del paso siguiente
  («…then run `git review walkthrough draft --build`»), que en el panel es un botón. Las notas de
  `stderr` sí, cuando el panel no las cubre.
- **Un solo aviso de estado obsoleto** (`STALE` / `Stale`), sin nombrar el verbo que no corrió: ese
  verbo es el botón que el revisor acaba de apretar. Especializarlo otra vez rompe su test.
- **Los fallbacks de error dicen qué no pasó, no qué comando falló.** Sólo aparecen cuando la CLI
  muere *sin* stderr; con stderr no se toca nada (FR-024).
- **Un nombre por concepto y ninguno prestado de git.** `broken`, `details are gone`, `not covered`,
  `saved edits`, `last review point`; un solo verbo para borrar (`Delete`). *Walkthrough* (el
  archivo del autor) y *reading order* (el del revisor) sí son dos cosas distintas.
- **Todo texto va al `UserCopy` de su cliente**, nunca embebido en un comando: `userCopy.ts`,
  `UserCopy.kt`, `UserCopy.cs`. Lo compartido se declara en `contracts/client-product-surface.yaml`,
  y **todo `tooltip*:` que se declare ahí lo exige CI en los tres paneles**.

### Walk y walkthrough

- **Toda comparación de paths entre el walkthrough y git pasa por dos puntos únicos de
  normalización, y solo por ahí:** `normalize` (bytes del archivo — CR final y BOM UTF-8) y
  `rangePaths` (lado git — `core.quotePath=false`), más el trim de whitespace en `walkParse`.
  Si agregás una superficie nueva donde un path de git se compara contra
  uno escrito a mano, hacela pasar por esas dos: cada byte invisible que se cuela produce el mismo
  síntoma — el mismo archivo a los dos lados del error de drift, o la entrada desapareciendo del
  orden de lectura en silencio.
- **Un walkthrough roto o stale nunca falla una review:** degrada a whole con nota.
- **El borrador en vigor gana sobre el walkthrough del autor**, y eso se resuelve en un único
  punto, al cargar el walk (`cli/walk.go`).
- **«En vigor» y «el archivo existe» son dos preguntas distintas** y hay una función para cada una:
  `draftBody` (vacío o puro whitespace = ausente) y `rowHasDraft` (custodia).
  Mezclarlas hace que `status` mienta o que `forget` se lleve un archivo que nadie listó.
- **Dos prohibiciones duras en el bloque de instrucciones, las dos medidas:** nunca
  `<lower>..<tip>` como un solo argumento (en Windows con cwd profundo `git diff` hace `stat()` del
  argumento y muere con `Filename too long`) y nunca `git log` / `rev-list` / `shortlog` /
  `range-diff` (con un `lower` de tipo tree imprimen la historia entera del repo con exit 0, en
  silencio).
- **Las guías de autoría usan `--git-common-dir`, nunca `--git-dir`:** un worktree enlazado comparte
  la común, y una guía es del repositorio y no del worktree donde estás parado. La guía propia va
  **plana**, fuera de `review-walkthrough/`, o el listado de borradores la tomaría como un borrador
  fantasma.
- **La CLI detecta y apunta; no crea contenido, no valida, no interpreta.** `walkthrough guide` crea
  el archivo **vacío** a propósito.

### Tests

Los comandos de la CLI se prueban en Go (`tests/suite`), contra el binario real y repositorios
reales. En Bats quedan los scripts: instaladores, empaquetado y releases. Un comportamiento de la CLI
se prueba en Go. Ver `decisiones.md` §43.

**Regla total: ni falsos positivos ni asserts flojos.** La suite en Go compara además todo lo que
imprime y deja cada comando con `tests/suite/testdata`. Se reescribe con
`./tests/run-docker.sh --update`, y ese diff se lee entero antes de commitearlo.

Cada test, en Bats o en Go, debe fallar de verdad cuando el comportamiento se rompe:

- Afirmá el `status` esperado *además* de la salida. Nunca dejes pasar un test solo porque el
  comando no abortó.
- Preferí igualdad o aserciones específicas antes que `grep`/globs laxos; si usás
  `[[ "$output" == *"x"* ]]`, que el patrón sea único y significativo.
- Verificá el **efecto real** sobre el estado de git (ramas/refs/config/working tree), no solo el
  texto impreso.
- Para los casos de error, afirmá el exit code *y* el mensaje en `stderr`, y confirmá que el efecto
  colateral NO ocurrió.
- Nada de tests tautológicos ni asserts comentados.
- **Una reescritura se compara con la versión publicada** con `tests/differential/run-docker.sh`,
  sobre el código final. Toda diferencia se explica o se convierte en un test. Un verbo o flag
  nuevo se agrega a `tests/differential/steps.go`. Ver `decisiones.md` §33.
- **Nombres de `@test` en ASCII puro.** Nada de em dashes, acentos ni otros caracteres no-ASCII: bats
  convierte cada nombre en un nombre de función shell escapando byte por byte, y el bats de Windows
  en CI trastabilla con los bytes UTF-8. `tests/test-names.bats` lo verifica sobre toda la suite.
- **bats está pinneado a una única versión** (`bats@1.13.0`) en **cuatro lugares**: los jobs
  `test` y `macos` de `ci.yml`, `release.yml` y `tests/Dockerfile`. Si la subís, subila en los cuatro a la vez.

### Documentación

- **Hay DOS README y siempre se actualizan los dos.** `README.md` (inglés) y `README.es.md`
  (español) son traducciones espejo para la presentación, la instalación y el inicio rápido.
- **La referencia de la CLI también es bilingüe.** `CLI.md` (inglés) y `CLI.es.md` (español) son
  traducciones espejo. Cualquier cambio de comportamiento —flags, superficie de comandos, tabla de
  verbos, ejemplos o flujos avanzados— tiene que reflejarse en *ambos* en el mismo cambio.
- **Los documentos de trabajo se escriben en español**, con ortografía completa (acentos, `ñ`,
  `¿`/`¡`). Cuando se parte de una plantilla en inglés (p. ej. `.specify/templates/`), la plantilla
  **se deja como está** y solo se escribe en español lo que uno completa: los encabezados en inglés
  se conservan verbatim porque Spec Kit localiza las secciones por su nombre. Esto no aplica al
  *producto*: código, mensajes, los README y los nombres de los `@test` siguen sus propias reglas.
- **El README es producto; el desarrollo va en `CONTRIBUTING.md`.** Vale para la raíz y para los cuatro
  clientes.

## Clientes del monorepo (VS Code + IntelliJ + Visual Studio + terminal)

La CLI es la única fuente de verdad. Los cuatro leen solo porcelain/argv; ninguno deriva estado por su
cuenta.

- **`vscode-extension/`** — proyecto npm aparte (TypeScript + esbuild). Nunca deriva estado: todo
  sale de `git review status --porcelain` / `--why` o de la respuesta porcelain de navegación.
  `specs/002-extension-vscode/contracts/cli-invocation.md` es la **lista cerrada** de lo que puede
  invocar.
- **`jetbrains-plugin/`** — módulo Gradle aparte (JDK 21). El pin de platform en
  `jetbrains-plugin/gradle.properties` es la **única** fuente de since-build/versión: mínimo
  **2026.1** / branch **261**, sin techo de `until-build`. La compatibilidad multi-producto sale de
  `plugin.xml` (`platform` + `Git4Idea`, más `incompatible-with`), no de un enum del Marketplace: un
  zip para IDEA, WebStorm, PhpStorm, PyCharm, GoLand, CLion, RubyMine, RustRover y DataGrip; **no**
  Android Studio ni Rider. Dominio puro en `com.ezevillo.gitreview.domain` (**sin `com.intellij`**);
  host/UI invocan la CLI con `GeneralCommandLine` UTF-8.
- **`visualstudio-extension/`** — solución .NET 8 aparte (`GitReview.sln`), mismo split de capas que
  JetBrains: **`GitReview.Domain`** (C# puro, **sin `Microsoft.VisualStudio.*`**),
  **`GitReview.Host`** (invocador, refresh, lock de mutación) y **`GitReview.VS`** (VSIX — WPF
  `PanelView` con el mismo orden y las mismas etiquetas en inglés; solo los colores siguen el tema
  del host).
- **`tui/`** — módulo Go independiente. `internal/domain/` es puro; `internal/host/` contiene
  procesos, git y vigilancia; `internal/ui/` dibuja Bubble Tea; `cmd/git-review-ui/` es el único
  composition root. Se verifica con `gofmt -l .`, `go vet ./...`, `go test ./...` y los 68 golden.
  `GIT_REVIEW_UI_WATCH=1` habilita la vigilancia real; `0` o ausente la apaga para soporte/tests sin
  alterar la corrección del panel. Ver `tui/CONTRIBUTING.md`.

```text
tui/
├── cmd/git-review-ui/       # composition root y binario
├── internal/domain/         # dominio puro, sin os/exec ni filesystem
├── internal/host/           # invocación, gitdirs, lock y fsnotify
├── internal/ui/             # modelo, acciones, dibujo y golden
├── testdata/golden/         # snapshots normales y ASCII, dos tamaños
├── go.mod / go.sum
└── bump-version.sh
```

El canónico anti-drift vive en **`contracts/client-product-surface.yaml`**: la matriz de **28
acciones**, `panel_layout:`, `guide_rows:`, `draft_controls:`, `fixes_rows:`, `icon_vocabulary:`,
`file_filter:`, `title_actions:` y `listing:`. CI lo verifica con `node scripts/check-client-product-surface.mjs`:
`min_cli_version`, npm, strings críticos, las 28 acciones vs el `package.json` de la extensión, las
seis comprobaciones de layout vs `panelHtml.ts`, y los mismos escalares contra los archivos de
dominio de `visualstudio-extension/`. Del lado IntelliJ lo ata además `PanelLayoutContractTest` en
cada `./gradlew test`, del lado Visual Studio `PanelLayoutContractTests` en cada `dotnet test` y del
lado TUI los tests de contrato de `internal/domain`/`internal/ui` en cada `go test`.

Las dos migraciones que incorporaron el cuarto cliente son parte del contrato: `min_cli_version`
es un mapa por cliente (los valores pueden y deben divergir cuando cada release lo necesite), y la
copy antes llamada `multi_root_error` vive como `per_client_strings.no_single_root`, porque una
terminal fuera de un repositorio no tiene el concepto de workspace multi-root.

**Las reglas que el contrato hace cumplir:**

- **Un control cuyo sujeto es una FILA no es una acción del producto.** Los de `draft_controls:`,
  `guide_rows.controls:` y `fixes_rows.controls:` viven en mapas propios y **no tocan el conteo de
  28**: no van a `contributes.commands`, ni al menú *Tools → git review*, ni al `.vsct`. Colar uno
  como acción falla CI.
- **El icono de un control lo declara el contrato, no cada cliente.** `icon_vocabulary:` fija los
  nombres (`prev`, `file`, `search`…) y son semánticos, no del trazo. Cada
  cliente contesta desde **un solo mapa**. Un control con `emphasis: icon` y sin `icon:` falla.
- **Una divergencia deliberada se declara en el contrato, no en el cliente.** `not_in: [<cliente>]`
  se verifica en las **dos** direcciones. Hoy hay una sola: `openAllChanges` no existe en Visual
  Studio. Reponerla sin tocar el contrato falla CI, que es lo que se quiere.
- **La paridad es una regla del monorepo, no una promesa al usuario.** Ninguna superficie que le
  llegue a quien instala nombra a los demás clientes ni dice «paridad con X». Se cuenta en los
  `CONTRIBUTING.md` y acá.
- **De la ficha de cada tienda se comparte la copy corta, no el cuerpo:** el tagline (byte por byte)
  y los keywords (como conjunto normalizado). El cuerpo no se verifica.

**Invariantes del panel, con gate en los tres:**

- **El pie se queda con el 55% del panel y scrollea adentro; nunca lo recorta.** Sin el tope, el pie
  *es* el panel. Gates: `footer:capped` / `footer:scrolls` en el `--verify` de Visual Studio, el test
  del renderer de JetBrains, y un assert estructural del CSS en la extensión.
- **Y la barra es una sola, la del pie.** Cada sección abierta pide el alto de su contenido y
  ninguna scrollea por dentro: repartir el alto entre las abiertas daba una barra por sección,
  ninguna capaz de mostrar la suya entera. En JetBrains, además, el toggle revalida desde el
  `JComponent` más alto del árbol: un `JScrollPane` es validate root, y revalidando la sección el
  alto del pie no se recalcula nunca.
- **La review tiene un pie de comentarios.** La ubicación y el botón de captura quedan fijos por
  debajo del contenido desplazable. En los IDE, los documentos Local y Shared se pliegan y se
  desplazan en su propio espacio por encima del botón. En la TUI, sus filas se desplazan con el
  cuerpo. Las herramientas de autoría siguen en el panel principal, que las lee de
  `config --porcelain`.
- **El resultado del verbo está en stdout, no en stderr.** Los verbos imprimen su resultado por
  stdout y reservan stderr para errores y notas. Un camino que solo lee stderr en verde se queda sin
  la única frase que contesta qué pasó.

**Reglas propias de cada cliente que no avisan si se rompen:**

- **JetBrains — la VFS se toca en un solo lugar, y nunca desde el EDT.** `host/EditorFiles.kt` es la
  única puerta: `refreshAndFindFileBy*` **crea el nodo y dispara el evento**, o sea muta el modelo de
  la plataforma, que pide el write-intent lock que un `ActionListener` de Swing no tiene. Falla solo
  en runtime; el gate es `VfsAccessTest`. Encontrar el nodo tampoco relee el archivo: lo que escriben
  la CLI o un agente se ve viejo hasta un `markDirtyAndRefresh`, que esa puerta hace siempre.
- **Visual Studio — el VSIX es net472 y lo arma MSBuild, no `dotnet build`.** `-p:GitReviewPackVsix=true`
  agrega net472 al lado de net8.0. Lo que el BCL viejo no tiene se rellena en `src/Compat/`;
  `ProcessCompat` es **el único archivo con `#if` del árbol** — si aparece otra incompatibilidad, va
  un shim ahí, no un `#if` en el dominio. El gate es `./build-vsix.ps1`, que corre en CI solo en
  `windows-latest`.
- **Visual Studio — los botones del panel los dibuja `PanelButtons`, no WPF**, y un trigger de
  `Style` **pierde** contra un valor local: los botones `Primary`/`Secondary` no pueden asignar
  `Background`/`Foreground` en la instancia. Lo mismo un nivel más adentro: el glifo va pegado a la
  etiqueta en un solo string, nunca como contenido compuesto con color propio.
- **VS Code — `panelHtml.ts` es un único template literal**: un backtick suelto, aunque sea en un
  comentario, rompe el build con TS1005.
- **VS Code — los links del README empaquetado tienen que ser absolutos**, porque `vsce` reescribe
  los relativos contra la raíz del repo ignorando `repository.directory`.

## Assets del logo

**`assets/logo.svg` es el maestro** — vector puro, `viewBox="0 0 128 128"` y **sin `width`/`height`**.
Todo lo demás sale del mismo generador, `vscode-extension/media/_build_icon.py`, que en una corrida
escribe los PNG y SVG de la extensión, el maestro, `docs/logo.svg`, los cuatro SVG del plugin de
IntelliJ y los de `visualstudio-extension/`. **Ninguno se edita a mano: se cambia el generador y se
regenera** — los comentarios que le pongas a un SVG los borra la próxima corrida.

`npm run check:logo-assets` (`scripts/check-logo-assets.mjs`, en CI junto al check del contrato
multi-cliente) verifica el contrato entero: el maestro sin tamaño fijo ni raster embebido, su
geometría contra `media/icon.svg`, la copia de `docs/` idéntica al maestro, que la landing la use de
favicon, y los 40×40 / 16×16 que exige JetBrains.

## Landing (Cloudflare)

La landing está publicada en **https://git-review.ezevillo.com/**, en la raíz del Worker
`ezevillo-git-review-workflow`. `wrangler.jsonc` declara su Custom Domain. El
portfolio sólo enlaza el sitio: no hay hub, prefijo ni redirects de compatibilidad.
No mantener Netlify ni reactivar GitHub Pages. `docs/robots.txt` anuncia el sitemap.

`.github/workflows/release-landing.yml` publica `docs/` del commit etiquetado
`landing-vX.Y.Z` con Wrangler fijado a una versión. Requiere los secretos
`CLOUDFLARE_API_TOKEN` y `CLOUDFLARE_ACCOUNT_ID`. Un push común a `main` no publica
la landing; la CLI y los clientes conservan sus canales de release.
Consultar `CONTRIBUTING.md` para publicar y verificar.

**Es pitch, no documentación.** A propósito no documenta flags ni la tabla de verbos: para eso
linkea a los README. Pero duplica cuatro cosas, y solo esas hay que revisar cuando el cambio las
toca:

1. la **tabla comparativa** (un recorte de 4 filas de la de los README);
2. los **métodos de instalación** (npm / Homebrew / PowerShell / one-liner);
3. los **comandos de los ejemplos** — `start`, `next`, `finish`, `walkthrough init|build`,
   `reviewworkflow.base`;
4. el **formato del walkthrough** que muestra el demo (el `## Heads-up`, `## N. <path>` + el *why*,
   y el badge `key`).

**Es bilingüe en un solo archivo:** el inglés en el HTML (para los crawlers) y el español en el
diccionario `ES` del `<script>`, emparejados por `data-i18n`. Si editás un texto con `data-i18n`,
editá las dos puntas. La vista mobile del cuadro comparativo se **genera desde la propia `<table>`**:
no la dupliques a mano.

GitHub Pages está desactivado: la landing se publica en Cloudflare. No volver a activar
la publicación desde `/docs` en GitHub. `docs/logo.svg` y `docs/og.png` son generados
(ver *Assets del logo* y `decisiones.md` §13), nunca a mano. `docs/` no está en `files` de
`package.json`, así que no viaja en el tarball de npm.

Las guías de `docs/guides/` y `docs/es/guias/` tienen HTML propio por idioma, canonical propio
y enlaces `hreflang` recíprocos. Comparten `docs/guides/guide.css`. `docs/sitemap.xml` enumera
la landing y las guías; se anuncia desde `https://git-review.ezevillo.com/robots.txt`.
El portfolio anuncia sólo su propio sitemap. `docs/_redirects` lleva las variantes de cada
página a su canonical con 301 y `docs/404.html` (con `noindex`) responde las rutas inexistentes.
`node scripts/check-landing.mjs` comprueba rutas, assets, fragmentos, canonical, traducciones,
JSON-LD, redirecciones, la 404 y el sitemap en CI y antes de desplegar un tag.

El `head` de las tres páginas carga el tracker público de Umami, con el identificador compartido
de `ezevillo.com`, `data-domains="git-review.ezevillo.com"` y `data-tag="git-review-workflow"`. La etiqueta
separa este proyecto de los demás dentro del mismo sitio de Umami. No duplicar el snippet por
página. La verificación local bloquea el tracker para no contaminar las métricas públicas.
`docs/analytics.js` agrega eventos sin incorporar envío propio. Los clics usan atributos
`data-umami-event`; la copia
se cuenta después de que el clipboard acepte la escritura, y la demo una vez por interfaz
y carga de página. Nunca se envían comandos, código, paths ni datos del repositorio. La
telemetría de la CLI y de los clientes no forma parte de esta instrumentación web.

## Release

La versión de la **CLI** está duplicada a propósito en `VERSION`, `cli/version.go` y `package.json`
(npm publica la de `package.json`); `./bump-version.sh X.Y.Z` estampa los tres desde un solo
argumento. Al pushear `vX.Y.Z`, el workflow compila una vez los siete archivos (macOS, Linux y
Windows), los prueba en cada sistema y después los publica: GitHub Release con `SHA256SUMS` y
attestation, paquete npm con todos los binarios, y la fórmula de Homebrew, que sale de
`Formula/git-review-workflow.rb.in` con la versión, las URLs y los checksums. La fórmula del
repo sigue apuntando al último release publicado. npm va vía Trusted Publishing
(OIDC, sin `NPM_TOKEN`).

El release también adjunta los cuatro scripts `web-install`/`web-uninstall` del commit etiquetado.
**Los README de la raíz los bajan de `releases/latest/download`**, no de `main`: un arreglo en un
instalador llega recién con el próximo release de la CLI. Detalle en `decisiones.md` §35.

Los clientes versionan **aparte** de la CLI y entre sí, con el mismo patrón:

| Comando | Qué estampa |
|---|---|
| `./vscode-extension/bump-version.sh X.Y.Z` | `package.json` + las entradas propias de `package-lock.json` |
| `./jetbrains-plugin/bump-version.sh X.Y.Z` | `pluginVersion` en `gradle.properties` |
| `./visualstudio-extension/bump-version.sh X.Y.Z` | `GitReview.VS.csproj`, `source.extension.vsixmanifest` y `Directory.Build.props` |
| `./tui/bump-version.sh X.Y.Z` | `tui/internal/domain/version.go` |

**Ningún release sale sin el CI de `main` en verde para ese mismo commit.** Los seis workflows de
release llaman primero a `require-main-ci.yml` (`scripts/check-main-ci.sh`), que no espera: si la
corrida falló, se canceló o no terminó, no se publica nada. Primero se pushea el commit y, cuando su
CI termina en verde, el tag. CI no corre en los tags. Un workflow de release nuevo tiene que depender de
esa comprobación. Detalle en `decisiones.md` §38.

`tests/version-consistency.bats` protege contra el drift de la CLI y de los cuatro clientes.

**Los CINCO CHANGELOG son lo que se publica, no documentación.** La CLI, la TUI y los tres clientes
tienen el suyo, y el heading `## [X.Y.Z]` se escribe a mano **antes** de tagear: los tres workflows
extraen esa sección al cuerpo del GitHub Release, y en JetBrains además al `<change-notes>` del
descriptor (la pestaña *What's New* del Marketplace). Sin heading, el release sale con un puntero al
archivo. El extractor matchea por **prefijo** (`index($0, v) == 1`), nunca por igualdad: el heading
lleva fecha, y con `$0 == v` no matcheaba nunca — así salió `jetbrains-v0.3.0`, con el fallback en
lugar de sus notas y todos los gates en verde. `tests/release-notes.bats` lo corre contra los
archivos reales y falla si `VERSION`/`TUIVersion` nombran una versión sin sección.

**El piso de un cliente no puede nombrar una versión que no salió.** `min_cli_version.<cliente>`
apunta a una CLI **publicada**: si el cliente necesita un verbo nuevo, el `vX.Y.Z` de la CLI se corta
primero. Con el piso adelantado, quien instala tiene una CLI que el cliente da por al día y un verbo
que no existe — y el cliente no puede reportar `cli-outdated`, porque la comparación da igual.
**Cuando cambie lo que necesita un cliente de la CLI, recalculá y actualizá en el mismo cambio su
`min_cli_version.<cliente>` en `contracts/client-product-surface.yaml` y su constante local.** No
copies el piso de otro cliente: cada uno declara sólo la primera versión publicada que satisface sus
propias invocaciones.

**El plugin tiene su propio namespace de tags y su propio workflow:** un `jetbrains-v*` lo publica al
Marketplace, mientras que `vX.Y.Z` sigue siendo solo la CLI. Su Release de GitHub va con
**`--latest=false`** — los dos `web-install` resuelven `releases/latest` para elegir el ref de la
CLI. Detalle en `decisiones.md` §13.

**La TUI también tiene namespace y workflow propios:** `tui-v*` dispara
`.github/workflows/release-tui.yml`, que verifica el commit taggeado en tres SO, cross-compila los
siete binarios estáticos en Ubuntu y adjunta esos assets más `SHA256SUMS` al GitHub Release. Se crea
con **`--latest=false`** para que `releases/latest` siga resolviendo sólo releases `vX.Y.Z` de la CLI;
después fija la versión, las cuatro URLs y sus checksums en `Formula/git-review-ui.rb`. No hay
registro de paquetes ni job de publicación adicional.

Las capacidades de captura viajan como `comments-capability <init|add> <local|shared>`
en `comments status --porcelain`, incluso sin contexto. La CLI valida la misma
regla al escribir: review admite ambos destinos; compare sólo Local; fuera de
sesión no hay captura. Los cuatro clientes usan esos registros y omiten el
selector cuando hay un solo destino, enviándolo explícitamente. Los documentos
Shared de compares antiguos siguen disponibles para consulta y mantenimiento.
