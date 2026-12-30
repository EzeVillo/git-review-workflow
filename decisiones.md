# Decisiones de diseño

Por qué cada cosa de este repo es como es: el bug que la motivó, la alternativa que se descartó y
lo que cuesta. Nada de acá hace falta para trabajar en el proyecto — las reglas vinculantes están
en `AGENTS.md`, los comandos en los `CONTRIBUTING.md` y el rationale por función en los comentarios
del propio código, que es donde se lee justo cuando lo vas a romper.

Esto es el otro archivo: la memoria de las decisiones que ningún comentario alcanza a contar
porque cruzan varios archivos, o porque lo que explican es una ausencia. Se lee bajo demanda,
cuando estás por cambiar algo de acá y querés saber qué se rompió la última vez.

---

## 1. Por qué todo corre en el contenedor

**Todo lo que se puede correr en el contenedor se corre en el contenedor.** No es preferencia: en
Windows crear un proceso cuesta ~50 ms (CreateProcess + DLLs

+ Defender) contra ~1 ms en Linux, y las dos suites son básicamente procesos — un
  `git review status --porcelain` son 9 procesos `git` más dos de shell, o sea
  ~960 ms en Windows contra ~41 ms en Linux. Un mismo escenario de spec midió 15,0 s nativo contra
  0,69 s en el contenedor (~22×). CI igual corre las dos suites en runners reales de ubuntu, macos y
  windows, así que el contenedor no saltea nada: lo único que evita es esperar de más para aprender
  lo mismo. Cada script construye su imagen en el primer uso.

La imagen de Docker (bats + git, `tests/Dockerfile`) se construye en el primer uso y el repo se
monta read-only; los tests crean sus repos temporales dentro del contenedor. Los tests del
instalador de PowerShell (`*-ps1.bats`) necesitan
`pwsh`, que no está en el contenedor, así que solo corren de verdad en CI / en Windows local. CI
corre shellcheck + bats en runners reales de **ubuntu, macos y windows** en cada push y PR. **bats
está pinneado a una única versión**
(`npm install -g bats@1.13.0`) en los tres runners, en `release.yml` y en
`tests/Dockerfile`: antes cada OS lo instalaba de una fuente distinta (`apt` /
`brew` / `npm`) con versiones distintas, y un flag que andaba en la más nueva abortaba la suite en
la vieja de apt — un fallo que sólo aparecía en CI. Si subís la versión, subila en los cuatro
lugares a la vez. **shellcheck** sigue viniendo de tres fuentes distintas (`apt` / `brew` /
`choco`), así que ahí sí vale apuntar al mínimo común denominador.

---

## 2. Modo walk: el cursor de lectura

- **Modo walk** (`reviewmode = walk`): un walkthrough (sidecar
  `.review/walkthrough.md`, committeado al PR por el autor con `git review
  walkthrough init/build`) convierte el `start` en un cursor de lectura sobre la review completa. El
  formato tiene tres piezas: el **preámbulo** (`## Heads-up`, todo lo previo a la primera entrada —
  `build` lo preserva verbatim menos los comentarios HTML, y `start`/`compare` lo imprimen una vez
  al entrar), las **entradas** (`## N. <path>` + el why) y el marcador reservado **`> key`** (línea
  suelta al tope del body: presencia = entrada esencial, ausencia = default; se filtra del why y se
  muestra como `(key)`). Los marcadores reservados van todos como líneas `> ...` al inicio del
  body — ver también el `> at: ` de v2. El cursor vive en claves **propias** — `reviewwalkstep`
  (1-based), `reviewwalkcount` (guard) y `reviewwalkbase` (el lower bound al que
  `start`/`compare` clavaron `HEAD`) — nunca en `reviewstart/reviewcount/
  reviewstep`: el guard de metadata de `finish` aborta si esas claves de step existen sin
  `reviewmode=step` (y hay un guard espejo para claves walk sin
  `reviewmode=walk`). `reviewwalkbase` es lo que permite **preguntarle a git** si
  `HEAD` se movió (`walk_at_base`) en vez de inferirlo de que la secuencia se achicó: con el
  borrador del revisor esa inferencia tiene dos causas y elegía la equivocada. Sin la clave (reviews
  viejas) se cae a la inferencia de antes. La secuencia de entradas NO se persiste: se re-deriva en
  cada verbo parseando el walkthrough del tip y filtrando por intersección de paths con el rango
  real, igual que step re-deriva `commits` con `rev-list`. En walk `HEAD` queda clavado en el lower
  bound, así que la derivación es estable aunque el usuario edite. Walk no banca refs (las ediciones
  viven en el working tree, como whole); el cursor muere con la rama. **Toda comparación de paths
  entre el walkthrough y git pasa por dos puntos únicos de normalización, y solo por ahí:**
  `walk_normalize` (bytes del sidecar — CR final y BOM UTF-8) y
  `changed_paths` (lado git — `core.quotePath=false`, más el trim de whitespace en
  `walk_parse`/`walk_body`). Si agregás una superficie nueva donde un path de git se compara contra
  uno escrito a mano, hacela pasar por esas dos: cada byte invisible que se cuela produce el mismo
  síntoma — el mismo archivo listado a los dos lados del error de drift, o la entrada desapareciendo
  del orden de lectura en silencio. Un walkthrough roto/stale nunca falla una review: degrada a
  whole con nota.

---

## 3. El borrador del revisor

La pieza más grande del modelo de estado, y la que más veces se rompió en silencio. Casi todo lo
que sigue existe porque una superficie decidió por su cuenta algo que otra ya había decidido.

- **Borrador del revisor** (`git review walkthrough draft`): el otro lado del walkthrough. Cuando el
  PR no trae uno, el revisor se escribe el suyo en
  `<gitdir>/review-walkthrough/<src>.md` — **fuera del árbol versionado**, así que no se commitea,
  no se stagea y `git status` no cambia en ningún momento. Mismo formato que el sidecar y misma
  validación (`draft --build` reusa el cuerpo de `build`, sin duplicar una sola regla). La
  precedencia se resuelve en un único punto, `walk_read`: si hay borrador **en vigor** para el
  `<src>` del contexto —fijado por `walk_use_draft` desde los dos cargadores de metadata, de modo
  que todo verbo con review activa lo herede—, gana sobre el sidecar del tip; si no, el sidecar como
  siempre. Las trece funciones de walk y los verbos que cuelgan de ellas no se enteran. **«En vigor»
  y «el archivo existe» son dos preguntas distintas y hay una función para cada una:**
  `walk_draft_body` (la regla, un único lugar) responde la primera —un borrador vacío o de puro
  whitespace no es un orden de lectura y se comporta como ausente, si no tapaba el walkthrough del
  autor en silencio— y la usa `walk_is_draft`, que es el `(draft)`
  de `status`; `walk_has_draft_file` responde la segunda, que es custodia, y la usan `list`, las
  ofertas de `config --porcelain` y los mensajes de `start` sobre un borrador propio vacío. Si
  mezclás las dos, o `status` dice `walk (draft)`
  sobre la prosa del autor, o `forget --saved` se lleva un archivo que nadie listó. **Bajo qué
  nombre vive el borrador de una review se decide una sola vez y se persiste**
  (`branch.review/<x>.reviewdraft`, escrita por `start`/`compare`
  al crear la review, en **todos los modos** y exista o no un borrador todavía). No siempre es el
  `reviewsource` —un `compare develop origin/feature/x` es la review de `origin/feature/x` y el
  borrador es de `feature/x`, porque el borrador es de la *rama*, no del ref con el que la
  nombraste—: la única derivación de ese nombre está en `compare` y de ahí sale a la clave. **Nadie
  lo vuelve a derivar**, todos lo leen con `walk_review_draft_src` (los dos cargadores, `list`,
  `save`, `continue`, `forget`, `walkthrough draft`); cuando el escritor y el lector lo derivaban
  por su cuenta, discrepaban en silencio: el borrador escrito desde adentro del compare se guardaba
  bajo `origin/feature/x`
  y el `start` siguiente leía el orden del autor sin decir nada. Que además se escriba siempre —y no
  sólo cuando hay borrador— es lo que hace que el escrito **a mitad de review** caiga donde se lo va
  a buscar, y lo que le da nombre al archivo en modo `whole`/`step`, donde no hay orden de lectura
  pero sí custodia. Aparte va **un flag**, `reviewwalkfromdraft = 1`, que dice que el orden que se
  está caminando salió de ese borrador: es la única cosa que no se puede recalcular una vez que el
  archivo no está, y es lo que le permite a
  `walk_range_error` distinguir «borraste tu borrador» de «commiteaste encima de la review» incluso
  si el PR trae walkthrough propio y la review cae sobre él. Ese sí es una clave walk como las demás
  (la copian `save`/`continue` y la cubre el guard de metadata de `finish`); `reviewdraft` **no**,
  justamente porque existe en todos los modos. Y el borrador en vigor no se lee nunca de la config:
  es el que el cargador dejó en `walk_draft_src`, de donde lo toman también
  `walk_recover_cursor` y `walk_range_error` —volver a `git config` en esas dos las dejaba ciegas
  justo en el caso que existen para cubrir, el borrador escrito a mitad de review, y el revisor
  recibía «corrupt metadata» con `git review
  abort` como única salida—. `walk_range_error` adopta ese fallback sólo si
  `walk_is_draft` confirma que hay borrador en vigor: sin esa condición, toda review sin borrador
  parecería una a la que se le borró el suyo, y un commit encima de la review contestaría «tu
  borrador desapareció» en vez del mensaje de HEAD. Ciclo de vida: `save` lo archiva en
  `review-saved-walkthrough/` (y `continue` lo devuelve) **como último paso, después de la última
  guarda que puede abortar** — un movimiento a mitad de camino dejaba el archivo sin dueño de los
  dos lados—, y
  `continue` **nunca pisa** un borrador vivo: si escribiste uno con la review pausada, se niega con
  las dos salidas (`forget --draft` o `forget --saved`) en vez de elegir por vos cuál de las dos
  prosas escritas a mano sobrevive. `save`
  hace lo mismo del otro lado, con la guarda temprano y el `mv` último: dos reviews pueden querer el
  mismo archivo (un `start feature/x` y un `compare
  develop origin/feature/x` archivan los dos bajo `feature/x`), así que si el destino ya está
  ocupado se niega cuando una review pausada lo reclama y avisa cuando reemplaza uno que nadie puede
  reclamar. La guarda cuelga de que **esta**
  review tenga un borrador que archivar, con el mismo test de archivo que hace el
  `mv`: sin archivo no hay `mv` y no hay nada que proteger, y negarse igual dejaba la rama sin poder
  pausarse por prosa ajena que el `save` no iba a tocar — justo el caso ordinario, porque el
  archivado suele estar ahí *porque* una review anterior de esa misma rama se guardó con su
  borrador. **Quién reclama un archivado se le pregunta a las reviews pausadas (
  `walk_saved_draft_claims`), nunca al nombre del archivo:** `review-saved/<archivo>` no existe
  justamente para las reviews que necesitan la pregunta —el archivado de
  `review-saved/origin/feature/x` se llama `feature/x`—, y las tres superficies que decidían por el
  nombre mentían o borraban prosa viva: `forget --draft --all` barría el borrador de una review
  pausada anunciando que no quedaba review que lo reclamara, `save` lo pisaba callado, y
  `walkthrough draft` anunciaba una review pausada inexistente sobre un archivado huérfano, mandando
  a un `continue` que no se podía correr. **Y una review que no archivó nada no reclama nada**
  (`walk_saved_draft_filed`, sobre
  `branch.<saved>.reviewdraftfiled`, que `save` escribe en los dos sentidos —la ausencia de la clave
  significa «pausada antes de que existiera», y sin el `0`
  toda review sin borrador volvía a ese bucket): dos reviews pausadas de una misma rama comparten el
  nombre del archivado y sólo la segunda lo escribió, así que
  `continue` sobre la primera se llevaba prosa ajena —dejando a la que sí la había escrito negándose
  a retomar sobre «un borrador escrito con la review pausada» que era el suyo, movido—,
  `forget --saved` la borraba y `list` le ponía `(draft)`
  a una fila que no iba a volver con ninguno. El borrador viaja con la review **en cualquier modo**,
  no sólo en walk, así que las filas de `list` llevan `(draft)` también en `step` y `whole`: si sólo
  lo marcara en walk, un `forget --saved` se llevaría prosa que ninguna superficie llegó a mostrar.
  `clean` **no lo toca nunca**: es prosa escrita a mano que sobrevive a la review (arrancá la rama
  de nuevo y tu orden sigue ahí), así que va con los otros dos estados persistentes que `clean` deja
  quietos —los marcadores de `--delta` y las reviews guardadas— y se descarta con
  `git review forget --draft <rama> | --all | --reviewed`
  (`--saved` se lleva el de la review pausada; `--all` barre además los archivados que ya no tiene
  quién reclamar —su `review-saved/<rama>` se borró a mano—, que si no quedan fuera del alcance de
  todos los comandos: `--saved`
  exige el ref, `--draft` sólo deletrea nombres del namespace activo y `clean` es hands-off en los
  dos). Su presencia se reporta —nunca se infiere— con el registro `draft` de `status --porcelain` y
  el sufijo `(draft)`
  en `status` y `list`; la viabilidad de armarlo, continuarlo o ponerlo al día, con las ofertas
  `draft` / `draft-resume` / `draft-update` de `config --porcelain`. Las superficies de custodia se
  deciden con un
  **`draft` actualiza en vez de negarse**, en los mismos términos que `init` y con el mismo
  código: cada entrada cuyo archivo sigue en rango conserva número, why y `> key`, los que
  entraron llegan como `## ?.` y los que salieron se descartan nombrados. El motivo es otro que
  el de `init` —un borrador no se puede desfasar *durante* una review, porque `start` congela el
  tip, pero sobrevive a esa review y la siguiente es sobre un rango que se movió—, y hay dos
  asimetrías deliberadas: **`superseded` es sólo de `init`** (empezar de cero por decisión propia
  destruye prosa, y del lado del autor eso es un `git checkout` porque el archivo está trackeado;
  del lado del revisor no hay vuelta atrás — y no llega a pasar, porque una rama ya mergeada en la
  base no tiene rango y `annotatable_files` muere antes), y **el aviso de las entradas
  descartadas no nombra una salida** en el lado del revisor, por lo mismo: ahí la nota que lista
  los paths es todo lo que hay.

  **Y lo que se descarta lo decide el PR, no el rango en vigor.** Son dos preguntas distintas y
  el update las hace por separado: el rango en vigor (`lower`) dice qué entradas tienen que
  estar —lo que este `draft` está escribiendo— y el rango del PR (`pr_lower`, el merge-base con
  la base) dice cuáles puede haber. Difieren en un solo caso, `--delta`, y ahí conflatearlas era
  destructivo: la entrada de un archivo que el PR cambia en un commit que ya leíste caía fuera
  del rango y se descartaba, o sea que un flag que se lee como una lente —«mostrame sólo lo
  nuevo»— borraba prosa escrita a mano sobre código que sigue en el PR, y como el borrador vive
  fuera de git no hay `git checkout` que la traiga. Con las dos preguntas separadas, `--delta`
  angosta lo que la review **lee** (`walk_sequence` ya filtraba por intersección de paths, así
  que un borrador del PR entero se lee en una review delta sin tocar el archivo) y nunca lo que
  el borrador puede **contener**. La misma asimetría del otro lado: `missing` se mide contra el
  rango en vigor y `extra` contra el PR, si no un borrador completo se volvía imposible de
  buildear apenas le apuntabas `--delta`. Y el aviso de stderr recupera su verdad —«the PR no
  longer changes these files» sólo sale cuando eso es cierto—, que era lo otro que estaba mal:
  la única señal antes de perder el texto afirmaba algo falso. Cuesta **un `merge-base` de más y
  sólo bajo `--delta`**; con los dos bounds iguales no se computa nada.

  **Que su review ya haya terminado no lo borra: lo baja de bloque.** El registro `draft` de
  `config --porcelain` cierra con un `<state>` —`fresh` o `reviewed`— que compara el tip del
  **propio borrador** (el `tip <sha>` de su bloque de instrucciones) contra el marcador de la
  última review completa de esa rama, en el sabor que corresponda (`reviewworkflow` para uno
  remoto, `reviewworkflowlocal` para uno `--local`/`--offline`; cruzarlos reportaba un borrador
  como leído porque se revisó la *otra* copia). El tip del **borrador** y no el de la rama hoy,
  porque lo que se pregunta es si *ese orden de lectura* ya se leyó: uno regenerado después de la
  review cubre un rango que nadie leyó y vuelve a `fresh`, y uno cuya rama avanzó sigue
  describiendo lo que sí se leyó, así que sigue `reviewed` —que además esté derivado es otra
  pregunta, y la contesta `build`—. Cuesta **un `git config --get-regexp` para
  todos** —los marcadores se leen una vez y cada fila se contesta con un `case` builtin—, y a
  propósito **no** consulta las reviews vivas: `start` escribe el marcador antes de correr la
  review, así que un borrador que una review está leyendo reporta `reviewed`, y contestarlo bien
  costaría un `for-each-ref` más un `git config` por review en cada refresco. La pregunta sí se
  hace donde es gratis: `forget --draft --reviewed` —la escoba de los que no podés nombrar, porque
  un borrador se deletrea por su rama— **saltea** el que una review walk está leyendo y lo dice.
  Del lado del panel, un `reviewed` sale de *Reading orders you started* y baja a una sección
  plegada del pie con los dos iconos y sin el par con etiqueta: escribir el orden y arrancar la
  review ya pasaron las dos. Plegada y no escondida, porque un archivo que existe y ninguna
  superficie nombra es justo lo que este panel no deja pasar en ningún otro lado. Y un orden que
  **no está escrito entero nunca es `reviewed`**, vaya donde vaya el marcador: sin esa condición,
  un *Start over* sobre una rama que no se movió cae en el mismo tip que el marcador registra y el
  esqueleto en blanco recién pedido quedaba plegado abajo, sin *Copy for agent* ni *Validate and
  start* — o sea sin forma de avanzar. Es el mismo test de `filled` que ya usan los tres paneles y
  cuesta cero, porque el par lo cuenta el `awk` que leyó el archivo.

  **Cuál de las dos ofertas del borrador sale es otra pregunta, y la contesta el mismo verbo.**
  `draft-resume` y `draft-update` son excluyentes y las decide `emit_reading_offers`, no el
  cliente: lo que las separa es si el orden **sigue cubriendo el rango**, y eso necesita el tip
  contra el que se escribió el borrador —`walk_sidecar_block_tip`, cero procesos sobre el archivo
  que `walk_use_draft` ya ubicó— y el de hoy. El `state` del registro `draft` **no** sirve de
  sustituto: contesta «¿ya se leyó este orden?», a propósito, así que una rama que avanzó después
  de su review sigue diciendo `reviewed`. Tres casos y sólo dos filas: **desfasado** →
  `draft-update`; **al día y a medio escribir** → `draft-resume`; **al día y completo** → ninguna,
  porque `walk` ya lo lee y no queda nada que reconciliar ni que terminar. Ese último es el único
  que cuesta un proceso (el `awk` del progreso) y se paga tarde, después de que la pregunta barata
  dijo «al día»; el `_ero_walk == 0` que lo acompaña no es adorno, es la red: un borrador completo
  cuyos paths ya no tocan el rango deja `walk` sin ofrecer, y callarse ahí sería un orden de
  lectura sin ninguna superficie que lo alcance.

  **Del lado del cliente eso es una cosa menos.** El asistente no pregunta nada: dibuja la oferta
  que llegó y la invoca. Hubo un modal *Update* / *Start over* sobre cualquier borrador cuya review
  ya había cerrado —el molde del picker de `walkthrough init` del autor— y se retiró junto con el
  paso `START_OVER` de `DraftStep`, porque preguntaba justamente lo que el cliente no podía saber:
  con el rango quieto, *Update* era un no-op que devolvía al revisor a una fila `reviewed`, o sea
  plegada abajo, sin *Copy for agent* y sin *Validate and start* — un paso del asistente cuyo único
  desenlace era un callejón. Empezar de cero **no se repone ahí**: del lado del autor el archivo
  está trackeado y `git checkout --` lo devuelve, del lado del revisor vive fuera de git y no hay
  vuelta atrás, así que es de Discard —que confirma y cuyo sujeto es el archivo— o de
  `walkthrough draft --force` en la terminal, nunca de un botón al paso.
  test de archivo y cero procesos nuevos; el gitdir del que cuelgan todos esos paths se resuelve
  **una vez por proceso** en `walk_gitdir_init`, llamado desde `walk_use_draft` (todo verbo con
  review activa) y a mano por los cuatro que arman un path sin fijar contexto — `list`, `save`,
  `continue` y
  `forget` —, porque un `$(...)` no puede cachear nada.

---

## 4. El bloque de instrucciones

- **Bloque de instrucciones** (`<!-- git-review-range: … -->`): la pieza que hace que el borrador se
  pueda completar sin mirar el PR. La escribe el generador de esqueleto —el mismo para `init` y para
  `draft`, `walk_emit_prompt_block`— justo debajo de `# Walkthrough`, y nombra el rango en **objetos
  resueltos** (SHA del tip; OID del lower bound con su tipo, `commit` o `tree`), la situación del
  árbol de trabajo, los flags con los que se generó y cuatro comandos para ver el contenido real. Se
  **regenera** en cada reescritura, con el rango que esa corrida acaba de validar (`walk_prompt_block`
  se come el entrante para que no se duplique ni se cuele al preámbulo): un bloque arrastrado
  sobrevive al cambio del rango y la deriva no lo ve si el conjunto de paths no cambió. Se filtra al
  leer sin código nuevo —`walk_preamble` ya descarta todo comentario— y es **neutro** para las ocho
  reglas de validación, así que borrarlo a mano es legal. **Dos prohibiciones duras en su contenido,
  las dos medidas**: nunca `<lower>..<tip>` como un solo argumento (en Windows con cwd profundo `git
  diff` hace `stat()` del argumento y muere con `Filename too long`, con extremos de cualquier tipo)
  y nunca `git log` / `rev-list` / `shortlog` / `range-diff` (con un `lower` de tipo tree imprimen la
  historia entera del repo con exit 0, en silencio). La línea `Generated with:` es la **única casa**
  de los flags de origen y rango: de ahí los lee el registro `draft` de `config --porcelain` y con
  ellos el panel replica el `--build` y el `start` — con los defaults, cualquier borrador hecho con
  `--delta`, `--local` u `--offline` fallaría **siempre** por deriva.

---

## 5. El circuito con un agente

- **El circuito con un agente** (`--stdout` / `--build --from`): las dos puntas que dejan que algo
  que no es el revisor complete el orden de lectura **sin escribir en el gitdir**. `--stdout` emite
  el esqueleto por la salida estándar y no toca nada —ni `mkdir`, ni temporal, ni traps, ni `mv`—,
  manda todas las notas a stderr, y conmuta la línea de cierre del andamiaje para que nombre
  `--build --from <file>`: sin esa conmutación el esqueleto le indica al agente un comando que, si
  esa rama ya tenía borrador, **valida y reescribe ese otro archivo** con exit 0 y mensaje de éxito.
  `--build --from <file>|-` lee el contenido de afuera (por `walk_normalize`, que un agente en
  PowerShell produce CRLF y BOM), lo valida con las **mismas ocho reglas** y lo instala. El orden de
  las guardas es normativo: la existencia del borrador previo se decide **antes** de leer la fuente,
  porque negarse después de consumir stdin deja al llamador sin forma de reintentar; y la única
  escritura sigue siendo el `mv` final, así que todo rechazo deja el borrador anterior byte por byte.

---

## 6. Que el panel se entere solo

- **Que el panel se entere solo** (el otro lado del circuito): llenar un borrador es lo único que
  cambia lo que el panel muestra sin pasar por git ni por una mutación del cliente — se escribe en
  el gitdir, o sea que no mueve `HEAD`, no toca el índice y no escribe `config`. Ninguna de las
  señales de refresco de los tres clientes lo veía, así que el progreso quedaba clavado hasta que
  alguien apretaba Refresh, justo mientras el revisor mira el panel para saber si el agente terminó.
  Los tres vigilan ahora los directorios de las rutas que la CLI **ya reportó** (`draftWatchDirs` en
  VS Code y JetBrains, `DraftWatch.WatchDirs` en Visual Studio; un único punto por cliente sobre los
  registros `draft` de `config`/`status --porcelain`), nunca un path rearmado del layout del gitdir
  — la misma regla que hace que *Open draft* abra la ruta que dio la CLI en vez de derivarla.
  Consecuencia deliberada: un borrador cuya carpeta no aparece todavía en ningún reporte (el creado
  a mano en una terminal) no tiene quién lo mire hasta el refresco siguiente — por eso **el cliente
  que crea el borrador refresca él mismo**, dentro del lock y pase lo que pase, igual que después
  de un `start`: el primero de una rama estrena su carpeta, así que ninguna señal lo ve y sin ese
  refresco la fila no aparecía hasta que algo ajeno tocara el repo. En Visual Studio sale gratis
  (`MutationRunner` refresca tras cada invocación) y en JetBrains lo hace el cierre del wizard; en
  VS Code va en `invokeDraft`, que es donde el asistente corre el verbo. El watcher es de cada
  host — `createFileSystemWatcher` no recursivo, watch roots planos más `VFS_CHANGES`, un
  `FileSystemWatcher` por directorio —, y **el conjunto sólo se rehace cuando cambia**: rehacerlo en
  cada refresco pierde justo los eventos que llegan mientras se rehace. En IntelliJ además es lazy,
  como el resto de ese cliente: un borrador que crece con el panel oculto se lee cuando la tool
  window vuelve, no antes.

  **Y lo que el verbo dijo se muestra: el resultado está en stdout, no en stderr.** Los verbos de
  este proyecto imprimen su resultado por **stdout** y reservan stderr para errores y notas
  (`start`, `finish`, `forget`… todos), así que un camino que sólo lee stderr en verde se queda sin
  la única frase que contesta qué pasó. En el borrador eso se nota más que en ningún lado porque el
  asistente cierra sin arrancar nada: un update dice «N kept, M added, K dropped» y sin eso apretar
  la oferta no producía señal ninguna —o peor, en una rama sin guía de autoría aparecía la nota de
  la guía, un consejo que no tenía que ver con lo que se acababa de apretar—. `draftOutcomeMessage`
  / `draftOutcomeText` / `DraftOutcomeText` (uno por cliente, en el módulo puro de cada uno) aplanan
  **cada tramo por separado** y recién después los unen, para que el separador quede entre el
  resultado y la nota y no adentro de ninguno. Sólo en verde: un fallo sigue siendo el stderr solo,
  que es donde la CLI lo escribió. El resto de las invocaciones del panel (build, start, forget) no
  cambian —ahí el efecto se ve en el panel y en verde no hay nada que decir—, y por eso el arreglo
  vive en el camino del asistente y no en un `flatten` compartido.

  Del lado de la CLI, el mismo mensaje **no promete entradas que no existen**: `fill in the new
  entries` sale sólo con `added > 0`. Un update que no agrega ninguna es un resultado legítimo —el
  rango se movió sin cambiar qué archivos toca, y el bloque de instrucciones se acaba de reescribir
  contra el tip nuevo—, pero mandar al revisor a llenar un placeholder que no está es mandarlo a
  buscar algo que no va a encontrar.

---

## 7. Las dos guías de autoría

- **Las dos guías de autoría** (`git review walkthrough guide`): prosa sobre el **contenido** del
  walkthrough —qué entradas merecen `> key`, cómo se escribe un porqué, qué va en el heads-up—, no
  sobre su formato. Son dos y contestan preguntas distintas: la **compartida**
  (`.review/walkthrough-guide.md`, committeada) dice cómo *este proyecto* quiere que se anoten sus
  PRs, y la **propia** (`<git-common-dir>/review-walkthrough-guide.md`) cómo *vos* anotás. La
  segunda está en el gitdir por las mismas tres paredes que el borrador del revisor: no aparece en
  `git status`, no se stagea ni se commitea, y `finish` no se la puede llevar a `review-fixes/` —
  cosa que haría, porque la extracción es `git add -A`, e intentar crear la compartida adentro de
  una review se niega justamente por eso. **`--git-common-dir`, nunca `--git-dir`:** un worktree
  enlazado comparte la común, y una guía es del repositorio y no del worktree donde estás parado;
  con el gitdir del worktree tenés una guía distinta por worktree, que no es algo que a nadie se le
  ocurra ir a buscar. Y va **plana**, fuera de `review-walkthrough/`: `walk_draft_list` recursa ese
  directorio y toma todo `*.md` como el `<src>` de una rama, así que una guía ahí adentro aparecería
  como un borrador fantasma en `list`, en `forget --draft --all` y en el conteo de progreso.
  **Aplican las dos si las dos tienen contenido, y la tuya gana ante contradicción** —la misma
  precedencia que `walk_read` ya aplica entre tu borrador y el sidecar del autor—; el orden en vigor
  se declara **en el esqueleto**, y ahí hay **dos formas y no una**: escribiendo un archivo van los
  **paths** (el esqueleto aterriza al lado de las guías, y una copia embebida en algo que sobrevive
  a la corrida se pondría vieja sin que nadie mire), y con `--stdout` va el **contenido inlineado**
  (ese esqueleto viaja por un pipe, y el path absoluto de un gitdir no es algo que el agente del
  otro lado pueda abrir — apuntarle a un archivo que no alcanza falla en silencio, porque nada
  verifica que lo leyó). Inlinear no rompe la promesa de `--stdout`, que es sobre no **escribir**.
  Dos cosas que el inlineado le hace a la prosa, las dos a propósito: reescribe `-->` como `-- >`
  (el bloque **es** un comentario HTML, así que uno literal lo cerraría antes de tiempo y volcaría
  el resto al preámbulo — la misma clase de byte invisible que el CR y el BOM) y corta a las **120
  líneas**, para que una guía enorme no se coma el contexto del agente; la cerca nombra el path, que
  es donde está el resto. La nota de stderr la emite `emit_guide_note`, y la llaman `init`, `draft`
  **y `build`**: build no es decoración ahí, es el verbo que hace cumplir la regla que una guía más
  suele llevar —«marcá pocas key»— porque el aviso que salta cuando están todas marcadas es el
  suyo. **La CLI detecta y apunta; no crea contenido, no
  valida, no interpreta**: `walkthrough guide` crea el archivo **vacío** a propósito, porque no hay
  `build` que rechace un esqueleto a medio llenar y las instrucciones que quedaran adentro las
  leería el próximo agente como si fueran las convenciones. La regla de «en vigor» es la de
  `walk_draft_body` —vacío o puro whitespace se comporta como ausente— pero con **cero procesos**:
  un `read` builtin que corta en la primera línea no vacía, porque esto se pregunta en cada refresco
  del panel. `clean` no las toca, y no hay `forget --guide`: el path es fijo y la CLI ya lo imprime,
  así que sería un comando cuyo trabajo entero es un `rm` de algo que acabás de ver en pantalla —a
  diferencia del borrador, cuyo nombre no podés deletrear. Borrar la compartida tampoco es de este
  comando: es un archivo trackeado, o sea `git rm` más un commit, y `--delete --team` se niega
  diciéndolo.

---

## 8. Los registros porcelain

- **El registro `guide` de `config --porcelain`:** `guide<TAB><kind><TAB><path><TAB><state>`, con
  `kind` = `team|own` y `state` = `in-force|empty|absent`. **Sólo de ese verbo**, y por eso sólo
  fuera de una review: las guías se dibujan en el pie del panel principal, así que
  `status --porcelain` no las nombra — sería un dato que nadie pide en el camino que tiene que salir
  barato. **Siempre las dos filas**, exista o no
  cada archivo, y ahí está la diferencia con los registros `draft`: la ausencia se **reporta**, no
  se implica con el silencio, porque un cliente no puede ofrecer crear una guía de la que nunca le
  hablaron y rearmar el path de su lado es lo que la regla del path reportado existe para impedir.
  `empty` no se pliega en `absent` aunque las dos digan «no hay convenciones»: con el archivo ahí lo
  que se ofrece es abrirlo, no crearlo. Cuesta **un solo `rev-parse`** (`--show-toplevel` y
  `--absolute-git-dir` en la misma llamada, del que se deriva el común sacándole `/worktrees/<name>`
  — `--git-common-dir` contesta relativo al *cwd* y en Windows prefijarlo con `$PWD` mezcla estilos
  de path adentro de un mismo registro, y el cliente no puede abrir el resultado).
- **El registro `walkthrough` de `config --porcelain`:**
  `walkthrough<TAB><state><TAB><path><TAB><annotated><TAB><total>[<TAB><branch>]`, con `state` =
  `in-sync|stale|superseded|unknown|absent`. **Siempre la fila**, exista o no el archivo, por el
  mismo motivo que las guías. El campo `branch` es **cómo se llama la fila** en los tres paneles:
  antes decía «Walkthrough» debajo de una sección titulada *Walkthrough* y encima de dos botones
  que empezaban con la misma palabra, o sea el mismo sustantivo tres veces sin que ninguna de las
  tres agregara un dato. Se **omite, nunca va en blanco**, con `HEAD` detached —el archivo y los
  dos verbos funcionan igual ahí; lo único sin respuesta es el nombre, y esa copy es del cliente—
  y no cuesta un proceso: `current_branch_init` ya lo resolvió **una vez por proceso** para las
  filas `candidate` de la misma corrida (mismo patrón que `walk_gitdir_init`, y por el mismo
  motivo: un `$(...)` no cachea nada). Del lado del panel eso convierte el bloque en **tres filas
  y nada suelto arriba**: `walkthrough init` y `walkthrough build` son la botonera de la fila
  —su sujeto es el archivo que la fila nombra, igual que *Create* es el de cada guía— y sus
  etiquetas pierden el prefijo, que en el menú y la paleta sí se conserva porque ahí no hay
  sección que dé contexto. Siguen siendo dos de las 27 acciones: por eso se declaran en
  `panel_layout` (adentro del bloque de la fila) y no en el mapa de controles de fila, que es
  donde viven abrir y copiar.
- **Los tres registros porcelain del borrador:** `config --porcelain` emite un `draft<TAB><src><TAB>
  <path><TAB><annotated><TAB><total><TAB><source><TAB><range>` por cada borrador del namespace
  **activo**, con y sin argumento de rama (un borrador es un hecho del working tree, no de la rama
  consultada); `status --porcelain` le suma la ruta absoluta a su registro `draft` de presencia; y
  `list --porcelain` gana `branch-draft<TAB><branch>` detrás de cada fila `branch` que carga uno, con
  la misma condición de custodia que el `(draft)` legible y por un único helper para que las dos no
  puedan divergir. El progreso lo cuenta `walk_draft_progress` con **un solo `awk`** sobre todos los
  archivos a la vez; con cero borradores `emit_draft_records` corta **antes** de invocarlo, porque
  `awk` sin argumentos de archivo lee la entrada estándar y se cuelga — y este verbo corre en cada
  refresco del panel. **El par cuenta una unidad por entrada MÁS el heads-up**, porque la pregunta
  que contesta es la de `build`: el esqueleto deja un placeholder por entrada y uno de heads-up, y
  `build` los rechaza a todos igual, así que sin contarlo el caso más común de todos —un archivo en
  el rango— reportaba `1/1` y el `Validate and start` que los tres clientes apagan con ese par
  moría en «the heads-up placeholder is still there». Se cuenta sólo si la sección tiene **algo**
  escrito, que es lo que mantiene el par en paso con `build` del otro lado: borrarla entera es
  legal, así que el total baja de 1/2 a 1/1 en vez de quedar fuera de alcance. El placeholder se
  busca con la regla anclada de `build` y sobre **todo el preámbulo**, no dentro de la sección: un
  comentario que sobrevivió a su encabezado sigue contando, y uno citado dentro de un why no.

---

## 9. Los clientes del monorepo

**Las ramas de ediciones tienen filas, y un "Discard all" que nunca alcanza una sesión viva.** La
sección «Edits you extracted» del pie de `no-review` (`fixes_rows:` en el contrato) es la superficie
de las `review-fixes/*` que deja un `finish` —el último estado del repositorio que ninguna otra
nombraba: `list` no las enumeraba, el inventario del panel sale de `list`, y el único *Clean* del
panel vive en el banner de `finish-pending`—. Sus dos controles (`discardFixes` de fila y
`discardAllFixes` de sección) son ambos de `fixes_rows.controls` en el contrato y **no tocan el
conteo de 27**, igual que los de `draft_controls` y `guide_rows` — declarar `discardAllFixes` inline
en `panel_layout` lo volvería obligatorio en toda fixture `no-review`, incluidas las que no traen
fixes, porque el chequeo de secuencia estricto por situación de JetBrains/Visual Studio sólo entiende
gates de modo (`walk`/`step`/`whole`), no `when: has_fixes`. Tres reglas: **`discardAllFixes` corre
`clean --fixes-only` SIN rama**, nunca un `clean` a secas —por diseño de `clean`
(`cli/clean.go`) eso enumera sólo `review-fixes/*` y jamás toca una `review/*` viva de
otra rama, así que no hereda el problema de alcance que antes bloqueaba un botón así—; el Discard de
fila corre **siempre `--fixes-only <rama>`**, exista o no la sesión: el argv no puede depender de un
dato que se relee en cada refresco, y un `clean <x>` que llegue tarde —la review volvió a existir
entre el refresco y el click— se llevaría puesta una review viva; y las dos rutas siguen detrás de
una confirmación con el detalle completo, porque lo que hay acá es trabajo escrito a mano y no
basura de máquina — las filas con su badge por rama siguen siendo el camino de default para quien
quiere decidir rama por rama. El badge sale del campo `state` del registro `fixes` y los cuatro
valores **no se pliegan entre sí**: `empty` no es «seguro porque ya está integrada» (una rama intacta
está parada en la punta del PR y no contiene nada tuyo) y `unknown` no es `unmerged` (sin base la
pregunta no tiene respuesta). La fila `current` se dibuja igual y sin control de fila: la CLI la
saltea, y esconderla dejaría una rama que existe sin ninguna superficie que la nombre, que es justo
lo que la sección vino a arreglar.

**El pie se queda con el 55% del panel y scrollea adentro; nunca lo recorta.** Es un invariante de
los tres, con tres implementaciones: `max-height` + `overflow-y: auto` en `.pane-footer`, el
`preferredSize` capado del `JScrollPane` que `BorderLayout.SOUTH` consulta, y el `MaxHeight` que
`_root.SizeChanged` le pone al `ScrollViewer` del pie. Sin el tope, el pie **es** el panel: la banda
inferior de los tres layouts pide el alto que quiere, empuja el cuerpo fuera de la vista y después
se recorta ella misma contra el borde, sin barra con la que alcanzar el resto. Los gates son
`footer:capped` / `footer:scrolls` en el `--verify` de Visual Studio y el test del renderer de
JetBrains, los dos sobre el render de verdad; del lado de la extensión, donde ni la suite de
integración puede mirar el webview, es un assert estructural del CSS.

**Y la barra del pie es una sola: ninguna sección se recorta a sí misma.** El pie es una única caja
scrolleable y cada sección abierta pide el alto de su contenido —un `JScrollPane` sobre la columna
entera en JetBrains, un `ScrollViewer` sobre el `StackPanel` entero en Visual Studio—. La extensión
hacía lo contrario: repartía el alto del pie entre las secciones abiertas (`flex: 1 1 auto`, más un
`min-height` de cortesía cuando había dos o más) y le daba a cada una su propio `overflow: auto`,
que a su vez obligaba al track del grid a ir `minmax(0, 1fr)` y a pedirle lo mismo al
`::details-content` que Chrome interpone. Eran tres barras chiquitas, ninguna capaz de mostrar su
sección entera, y el pie sin barra propia. Ahora el track abierto vuelve a ser `1fr` —o sea
`minmax(auto, 1fr)`, que nunca baja del min-content— y el `overflow: hidden` del inner queda sólo
para recortar durante la animación de apertura.

**Abrir o cerrar una sección revalida el panel, no la sección (JetBrains).** `revalidate()` valida
hasta el validate root más cercano y un `JScrollPane` es uno: revalidar la sección se quedaba
adentro del scroll del pie, el `BorderLayout` que le da el alto a `SOUTH` no volvía a correr y el
pie conservaba el alto que tenía antes del click. La sección recién abierta crecía adentro de una
banda que nunca le hizo lugar y empujaba a las de abajo fuera del panel; al cerrarla, la misma banda
quedaba con su contenido barajado adentro. Ninguna de las dos se acomodaba hasta redimensionar la
tool window a mano. Por eso el listener sube hasta el `JComponent` más alto del árbol y revalida
ahí, que es donde el alto se decide. El gate es el test del renderer que cuenta las revalidaciones
sobre un host propio, en las dos direcciones: abrir y cerrar.

**El pie de la review es para comentarios.** Todo lo que cuelga de `walkthrough` —los dos
verbos del autor y las dos guías de autoría— es de quien está parado en **su** PR, y adentro de una
review estás parado en el de otro; una sección titulada «Walkthrough» al pie del orden de lectura
que estás caminando diría además ese sustantivo por dos cosas distintas en la misma pantalla. Todo
eso vive en `no-review`. Y los registros ni siquiera llegan hasta ahí: son de `config --porcelain`,
que adentro de una review no se invoca, así que el modelo de los tres clientes tiene la lista vacía
y ninguna superficie puede ofrecer nada sobre ellas por accidente.

En una review legible, **Add comment** y su ubicación viven en una banda fija bajo el cuerpo.
El listado de Whole, los archivos del commit en Step y la explicación de Walk pueden pasar el
alto del panel. En los IDE, Local y Shared quedan plegados en el pie y se desplazan en una
franja acotada cuando se abren. La banda de captura queda visible al recorrer ambos espacios.
En la TUI, los documentos se desplazan con la review y la captura queda encima de las teclas.
El mismo layout cubre Compare y Finish con conflicto cuando hay una sesión habilitada para comentar.

**Ninguno de los tres vigila el archivo de una guía, pero los tres escuchan el guardado.** El
watcher no las mira a propósito (la propia vive en la raíz del gitdir, que cambia en cada operación
de git), así que el cliente que la crea o la descarta refresca él mismo, dentro del lock; y para el
único momento en que el panel mentiría —apretás *Create*, escribís las convenciones, Ctrl+S, y el
badge sigue diciendo `empty`— cada host escucha el guardado del documento y refresca **sólo** sobre
las rutas que la CLI reportó: `onDidSaveTextDocument` en VS Code, el evento de VFS que produce un
save en IntelliJ (matcheado por path exacto, sin watch root nuevo), y `OnAfterSave` de la running
document table en Visual Studio.

**Un control cuyo sujeto es una FILA no es una acción del producto.** Los cuatro del bloque de
borradores (`draft_controls:`) y los tres del de guías (`guide_rows.controls:`) viven en mapas
propios del contrato y no adentro de `panel_layout:`, porque sin la fila que los dibuja no tienen
sujeto. Consecuencia: **no tocan el conteo fijo de 27**, no van a `contributes.commands` de VS Code,
ni al menú *Tools → git review* de JetBrains, ni al `.vsct` de Visual Studio — y el verificador lo
comprueba en esa dirección también, así que colar uno como acción falla CI.

**El icono de un control lo declara el contrato, no cada cliente.** `icon_vocabulary:` fija los
cinco nombres (`prev`, `next`, `file`, `trash`, `diff`) y cada control que lleva icono los usa con
`icon:`; lo que cambia por cliente es de dónde sale el dibujo —SVG inline en VS Code, `AllIcons` en
JetBrains, un carácter del BMP en Visual Studio— y nunca **cuál**. Los nombres son semánticos y no
del trazo (`prev`, no `left`): lo que el canónico fija es qué significa el icono. Existe porque el
icono era lo único de un control que ningún lado declaraba, y los dos clientes que lo **derivan del
id** se olvidaron del mismo control dos veces seguidas —los tres pares de las guías primero, el
tacho de las ramas de ediciones después—: el olvido no explota ni deja la pantalla en blanco, cae al
nombre accesible (un botón del ancho de una oración en la cabecera de una fila) o a la flecha de
`next`, que es un icono válido y equivocado. Cada cliente contesta ahora desde **un solo mapa**
(`ICON_OF` en `PanelRenderer.kt`, `IconOf` en `PanelView.cs`, el literal de cada llamada en
`panelHtml.ts`) y `check-client-product-surface.mjs` compara par por par contra las tres puntas, más
la dirección de vuelta dentro del YAML: un control con `emphasis: icon` y sin `icon:` falla. La
verificación va **del canónico a los clientes**, así que un cliente puede mapear un id que el
canónico no declara (`copyCliInstall` en JetBrains) pero no dejar sin mapear uno que sí está. Y como
segunda línea, el render de cada cliente se pregunta sobre **todas** sus fixtures si algún control de
icono cayó al fallback (`icons:own-glyph` y compañía en `--verify`, `no icon control anywhere falls
back to its accessible name` en JetBrains): el contrato ata el nombre, esto ata el dibujo.

**Una divergencia deliberada se declara en el contrato, no en el cliente.** `not_in:
[<cliente>]` en una acción dice que ese cliente no la ofrece, y el check lo verifica en las **dos**
direcciones: el cliente listado no puede declararla en ninguna de sus superficies (panel, menú,
`ActionArgv`) y los demás la siguen teniendo. Hoy hay una sola: **`openAllChanges` no existe en
Visual Studio.** Ese host difiere con `IVsDifferenceService`, que abre una ventana de comparación
por *par de archivos* y no tiene equivalente del multi-diff de VS Code (`vscode.changes`) ni de la
`DiffRequestChain` de IntelliJ, así que el mismo botón abría una ventana por archivo cambiado — y
un tope sobre eso sigue siendo una avalancha. El inventario de archivos del panel abre cada diff de
a uno, que es el mismo rango en la única forma que ese host puede darlo bien. Reponer la acción sin
tocar el contrato falla CI, que es exactamente lo que se quiere: la ausencia no se lee como drift,
y volver atrás obliga a discutir el motivo primero.

**De la ficha de cada tienda se comparte la copy corta, no el cuerpo.** El
`listing:` del contrato fija dos cosas y CI las verifica en las tres puntas: el **tagline** (la
línea que va bajo el nombre en los resultados de búsqueda — byte por byte igual en
`package.json` de VS Code, la primera oración del `<description>` de `plugin.xml` y la del
`<Description>` del vsixmanifest más `marketplace/overview.md`) y los **keywords**, que se comparan
como conjunto normalizado porque cada tienda los escribe distinto (`pull-request` en npm,
`pull request` en el vsixmanifest). El **cuerpo** de la ficha no se comparte y no se verifica: cada
tienda toma un artefacto distinto —VS Code renderiza el `README.md` empaquetado, JetBrains el
`<description>` del descriptor, Visual Studio el `overview.md` que se pega a mano en el portal—, así
que decir lo mismo ahí es trabajo de revisión, no de check. Del lado JetBrains hay además un guard
concreto: `build.gradle.kts` **no** debe setear `pluginConfiguration.description`, porque pisa el
`plugin.xml` al empaquetar con una copia que ningún test mira — así fue como la ficha publicada
siguió diciendo «paridad con la extensión de VS Code» después de que existiera el cliente de Visual
Studio. Del lado IntelliJ, `PanelLayoutContractTest` compara
`panelLayout(fixture)` contra el mismo YAML en cada `./gradlew test`; del lado Visual Studio,
`PanelLayoutContractTests` (xUnit) hace lo mismo en cada `dotnet test`.

**La paridad es una regla del monorepo, no una promesa al usuario.** Ninguna superficie que le
llegue a quien instala —el `README.md` de cada cliente, el `<description>` del `plugin.xml`, el
`overview.md` de Visual Studio, la ficha de cada tienda— nombra a los otros dos clientes ni dice
«paridad con X». Quien instala uno ya eligió su editor y lo más probable es que no sepa que los
otros existen: contarle que hay paridad es un dato sobre cómo está hecho el repo, no sobre lo que
recibe. La paridad se sigue verificando igual, pero se cuenta en `CONTRIBUTING.md` —el de la raíz y
el de cada cliente— y acá. En JetBrains la regla además la testea `PluginCompatibilityTest` sobre el
`<description>`.

**Y del desarrollo no hay nada en el README.** Los tres clientes siguen el reparto del proyecto
raíz: el `README.md` es producto (qué hace, cómo se empieza, qué ofrece el panel, requisitos,
settings, troubleshooting) y todo lo de construirlo, correrlo desde el checkout, testearlo y
empaquetarlo vive en el `CONTRIBUTING.md` de al lado —`vscode-extension/`, `jetbrains-plugin/` y
`visualstudio-extension/` tienen uno cada uno—, con la misma forma en los tres: *The CLI is the only
source of truth · Developing · Testing · Packaging*. El de la raíz sigue teniendo una sección por
cliente como puerta de entrada.


---

## 10. Plugin de JetBrains

**Las tres verificaciones corren en cada push, y sus warnings se anotan sin bloquear.**
`verifyPluginProjectConfiguration` y `verifyPluginStructure` terminan en BUILD SUCCESSFUL igual
cuando encuentran algo —un `since-build` por debajo de la plataforma contra la que se compila, un
nombre que el Marketplace va a objetar, un descriptor que la tienda lee distinto que el IDE—, y
`verifyPlugin` sí falla por incompatibilidad binaria pero sus usos de API deprecada / interna /
experimental viajan en el veredicto y en los archivos del reporte. Todo eso era invisible hasta
que la versión ya estaba publicada, porque el verifier sólo corría en el workflow del tag. Ahora
el job tee-a la salida y `jetbrains-plugin/verification-report.sh` la convierte en anotaciones de
GitHub más un resumen del job; **nunca sale distinto de cero** — un warning es un warning, y
volverlo build rojo es lo contrario de lo que se busca. Dos filtros, los dos tontos a propósito:
el del log es una **lista de lo benigno** y no una de warnings conocidos (una forma de mensaje que
nadie previó tiene que aparecer como ruido, no desaparecer), y el del reporte del verifier cuelga
de que por cada IDE salgan siempre tres archivos —`dependencies`, `telemetry`,
`verification-verdict`— y **cualquier otro** sea el verifier teniendo algo que decir, así que no
hay que conocer sus nombres de antemano.

**En CI el verifier corre contra IDEA sola** (`-PverifierIdes=idea`); los ocho productos van sólo
en el release. Cada entrada de `pluginVerification.ides` es un IDE que Gradle baja como
dependencia, y el set completo no entra en los 10 GB de cache del repo: lo llenaría y desalojaría
la plataforma que el release restaura. Lo que CI busca ahí son los usos de API, que salen iguales
contra cualquiera de los ocho; la compatibilidad binaria por producto se sigue verificando entera
antes de publicar nada.

**Prueba manual (como la extensión):** `./tests/sandbox.sh` →
`git -C <sandbox>/work review start feature/checkout` → `./gradlew runIde` → abrir solo
`<sandbox>/work` → setting **Tools → git review → Path to git-review** al `bin/git-review` del
checkout si hace falta → tool window **git review** + menú **Tools → git review**. Detalle en
`CONTRIBUTING.md`
(sección *The JetBrains IDE plugin*) y `specs/009-plugin-intellij/quickstart.md`.

**La VFS se toca en un solo lugar, y nunca desde el EDT.** `host/EditorFiles.kt` es la única
puerta: `openInEditor` resuelve el path en un pooled thread y abre el editor de vuelta en el EDT
—las dos mitades con el `Bg.async` que el camino del diff ya usaba—, y `refreshAndFind` queda para
los llamadores que necesitan el `VirtualFile` como *valor* (los lados del diff), que ya corren
adentro de un `work` de `Bg.async`. El motivo es que `refreshAndFindFileBy*` son dos operaciones
con un solo nombre: buscan el archivo y, si la VFS nunca lo vio, **crean el nodo y disparan el
evento de creación** — o sea mutan el modelo de la plataforma, que pide el write-intent lock que un
`ActionListener` de Swing no tiene (el panel entra por un `JButton`, no por una `AnAction` que la
plataforma envuelva). Lo que lo vuelve traicionero es *qué* archivos toman esa rama: los del
working tree pegan siempre en la caché y la llamada se lee como sana al lado de la que revienta,
mientras que **el borrador del revisor y su guía propia viven en el gitdir**, el único lugar que
ningún editor indexa, así que son siempre el nodo que hay que crear. Falla en runtime, sólo ahí, y
ningún test de la suite lo ve; el gate es `VfsAccessTest`, que prohíbe la llamada directa en todo
`src/main/kotlin`. Por lo mismo `saveDraftDocument` del wizard **no** resuelve el path: le pregunta
a `FileDocumentManager` por sus documentos sucios, que ya traen su `VirtualFile` cargado — sin
archivo en la VFS no hay documento abierto, que es la misma respuesta que quería.

**UX:** paridad de producto (CLI + matriz de acciones/situaciones + disposición del panel), no de
píxeles. El panel es Swing nativo a propósito (no CEF/HTML del webview de VS Code):
`domain/PanelLayout.kt` proyecta el modelo y
`ui/PanelRenderer.kt` lo dibuja. Comparar lado a lado con
`./gradlew runPanelPreview` vs `npm run preview` en la extensión. La extensión y la CLI siguen yendo
al contenedor Docker en Windows; el plugin se prueba con Gradle nativo (y `platformTest` en el
runner Linux de CI).

**El icono sí es compartido** — es la identidad del producto, no píxeles del panel. Los cuatro SVG
del plugin (`META-INF/pluginIcon.svg` + `_dark`,
`icons/gitReviewToolWindow.svg` + `_dark`) **no se editan a mano: los genera
`_build_icon.py`** con la misma geometría que los de la extensión (ver *Assets del logo*). Lo único
propio de IntelliJ son los tamaños que exige —40×40 el del Marketplace, 16×16 el de la stripe— y
**el color** del mono: el `#C5C5C5` de la extensión es el gris de tema oscuro de VS Code, y IntelliJ
parchea de claro a oscuro pero nunca al revés, así que sin cambiarlo se lava en tema claro. La
plataforma deriva sola el hermano `_dark`, y **si falta no falla nada: dibuja un placeholder**; por
eso `ToolWindowIconTest` ata las tres puntas: lo que pide el
`plugin.xml`, lo que hay en `resources/`, y la geometría contra el archivo de la extensión forma por
forma.


---

## 11. Extensión de Visual Studio

**El VSIX es net472 y lo arma MSBuild, no `dotnet build`.** `devenv.exe.config` declara
`supportedRuntime sku=".NETFramework,Version=v4.7.2"`: Visual Studio es un proceso .NET Framework y
una extensión que carga in-proc —y todo assembly que esa extensión arrastre— tiene que serlo
también. Por eso `-p:GitReviewPackVsix=true` **agrega** net472 al lado de net8.0 en Domain, Host y
GitReview.VS; sin el flag los tres quedan single-target y `dotnet build`/`test`/`run` no necesitan
`-f`. Las tareas del VSSDK son tareas de .NET Framework, así que el build del VSIX va por el
MSBuild de la instalación de Visual Studio (`build-vsix.ps1` lo encuentra con `vswhere`); el SDK en
sí sale de NuGet, no hace falta el workload. Lo que el BCL viejo no tiene se rellena en
`src/Compat/` (`IsExternalInit`, `Index`/`Range`) y en un `StringCompat`/`DictionaryCompat` por
assembly, declarados en el namespace que los usa para que ningún llamador necesite un `using`
nuevo; las APIs de proceso que sólo existen en .NET Core pasan por `ProcessCompat`, **el único
archivo con `#if` del árbol** — si aparece otra incompatibilidad, va un shim ahí, no un `#if` en el
dominio. Y como net472 está apagado por defecto, lo que sólo rompe ahí no rompe `dotnet build`:
`./build-vsix.ps1` es el gate, y lo corre el job `visualstudio-extension` de CI — en
`windows-latest` y sólo ahí, porque es el único runner con el MSBuild de Visual Studio; los otros
tres pasos del job son `dotnet build` / `dotnet test` / `--verify`. La **instancia experimental**
(`/rootsuffix Exp`, una hive de registro aparte) es el equivalente del Extension Development Host
de VS Code y del `runIde` de Gradle; sin `-Experimental` se instala en la real, que es el mismo
camino que hace un usuario con un `.vsix` de disco.

**Las cinco acciones de la barra de título no las dibuja el panel: las dibuja el shell.**
En VS Code son `menus/view/title` y en IntelliJ `setTitleActions`; el equivalente de
Visual Studio es una **`ToolWindowToolbar`**, o sea que viven en el `.vsct` y no en
WPF, y eso las reparte en tres archivos que tienen que coincidir: el `.vsct` declara
los botones (con `IconIsMoniker` y un moniker del Image Catalog, para que el icono
siga el tema y el escalado del host), `GitReviewPackage` mapea cada command id al
`ControlId` y contesta el `QueryStatus`, y `GitReviewToolWindow` nombra la toolbar en
`ToolBar` **desde el constructor** (el shell la lee al crear el frame, igual que
`Content`). Cuál de las cinco se ve en cada momento no se decide ahí: los botones son
`DefaultInvisible` + `DynamicVisibility` y el `QueryStatus` lee
`PanelLayout.TitleActions`, la misma proyección del dominio que arma el cuerpo del
panel — reimplementar las condiciones en el host sería la segunda copia de la matriz.
Dos cosas que no avisan si faltan: `PanelView.ShowTitleActions = false` (si no, los
mismos cinco botones aparecen dos veces, arriba como iconos y adentro como texto), y
el `IVsUIShell.UpdateCommandUI` que dispara `TitleActionsChanged` — una command bar
sólo se re-consulta cuando alguien se lo pide, así que sin eso la toolbar se queda con
los botones de la situación anterior. Las tres puntas las ata
`scripts/check-client-product-surface.mjs` contra el `title_actions:` del contrato: un
botón que perdió el `<Icon>` dibuja un hueco y un id que dejó de coincidir con su
`IDSymbol` es un botón que no hace nada, y ninguna de las dos rompe el build.

**Los botones del panel los dibuja `PanelButtons`, no WPF.** El `ControlTemplate` de fábrica pinta
hover, pressed y disabled desde triggers que viven **adentro** del template y apuntan a su propio
`Border`, así que le ganan a cualquier `Background` que el panel le asigne al botón: un *Continue*
deshabilitado salía con el relleno de Windows (`#F4F4F4`) y una etiqueta `#838383` encima —o sea un
bloque blanco ilegible sobre el tema oscuro— y un file row en hover destellaba el celeste del
sistema en lugar del `RowHover` del chrome. Por eso el template es propio (un `Border` pintado desde
el `Background` del botón) y los cuatro estados salen de `PanelChrome`. La regla que hace que eso
funcione: un trigger de `Style` **pierde** contra un valor local, así que los botones `Primary` /
`Secondary` no pueden asignar `Background`/`Foreground` en la instancia — los traen los setters del
`Style`. `Bare` es el caso opuesto a propósito (file rows y toggles se pintan solos). El gate es
`--verify`, que renderiza el panel de verdad y compara el fill y el texto de los botones
deshabilitados contra el chrome; una asignación local vuelve a fallar `buttons:disabled-fill`.

**Los iconos de este cliente son glifos de texto.** Fuera del VSIX no hay Image Catalog, así que
`PanelView` dibuja cada icono del alfabeto del contrato como un carácter — todos del BMP a
propósito: un codepoint astral es un tofu en la fuente que traiga el tema. Los cinco son constantes
(`GlyphPrev`/`Next`/`File`/`Trash`/`Diff`) porque el mismo sujeto se dibuja **dos veces**: pelado en
la cabecera de una fila y al lado de una etiqueta en un botón (*File*, *Diff*, y cada file row). El
glifo va **pegado a la etiqueta en un solo string**, nunca como contenido compuesto con color
propio: un `Foreground` local le gana al setter `disabled` del `Style` y deja un botón apagado con el
texto vivo (la misma regla del párrafo de arriba, un nivel más adentro; el gate es
`buttons:content-inherits-foreground`). En las file rows va en el **mismo** `TextBlock` que el path,
porque partido en dos el path recibe ancho ilimitado y pierde el `…`. Y el fallback de un id sin
mapear sigue siendo la flecha de *Next* **a propósito**: es lo que `icons:own-glyph` busca para
distinguir un id mapeado de uno que nadie mapeó.

**Instalar el `.vsix` son tres pasos, no uno, y los tres los da el script.** `VSIXInstaller` deja la
hive en un estado que parece bien y no lo está, de dos maneras que no avisan: instalar una versión
que ya está es un **no-op silencioso** (sale 0 y no toca nada — y en desarrollo la versión es la
misma en cada build, así que la hive sigue sirviendo el assembly anterior y el panel muestra código
viejo sin una sola señal), y cada reinstalación **desempaqueta en una carpeta nueva** mientras la
configuración mergeada de la hive sigue apuntando a la anterior — que el uninstall acaba de
borrar — con lo que Visual Studio ya no falla en silencio sino que **no carga el paquete**
(diálogo *GitReviewPackage no se cargó correctamente*, `FileNotFoundException` en
`ActivityLog.xml`). Por eso `-Install` desinstala primero, corre
`devenv /updateconfiguration` después, y al final **verifica contra el disco** que todo
`GitReview.VS.dll` de la hive sea el recién compilado. F5 desde la IDE no tiene nada de esto: es el
loop corto.

**Dos suites, y cubren mitades distintas.** `tests/GitReview.Domain.Tests` es la proyección pura
(porcelain → `PanelModel` → `PanelLayout`, más la tabla de argv y la copy) y lleva los dos gates
anti-drift contra el contrato — `PanelLayoutContractTests` y `ConfirmationContractTests` — más
`PanelLayoutInvariantsTests`, que es lo único que pide las reglas que el layout chequea al
construirse: una violación ahí es una excepción en el camino del render, no un test rojo, salvo que
algo arme la forma mala a propósito. `tests/GitReview.Host.Tests` es la capa que habla con la CLI: el
pipeline de refresh contra un invoker guionado (`FakeCliInvoker` — por eso `CliInvoker` no es
`sealed`) y el puñado de casos que necesitan un proceso real, que lanzan `git` en vez de fingirlo.

**Las fixtures del panel viven en `visualstudio-extension/fixtures/` y se compilan en los dos
proyectos** (el de test y `GitReview.VS`) con `Compile Include`, igual que
`jetbrains-plugin/fixtures/` se comparte entre los tests y el preview de ese cliente. Estuvieron
duplicadas: una copia privada en el proyecto de test y otra en `PreviewApp.cs`, y las situaciones que
sólo tenía la galería —finish-conflict, out-of-range, error, whole con 300 archivos— eran justo las
que ningún test afirmaba. Agregar una situación es agregarla a `All()`, y con eso entra a la
galería, al `--verify` y al alcance del test de contrato de una.

**Una acción `not_in: [visualstudio]` se afirma por id, nunca por label.** El enum no tiene
`OpenAllChanges`, así que un chequeo por el texto `"Diff"` de la única acción que este cliente omite
no podía fallar nunca. `PanelLayoutContractTests` lee el `not_in` del YAML y verifica las dos
direcciones, y además **rechaza cualquier control que la situación no declare**: sin esa parte el
matcher sólo probaba que los controles esperados estuvieran, y en orden — un botón de más en
cualquier lugar del panel pasaba entero (una mutación con un *Clean all* primary inyectado en toda
review lo confirmó). El mismo agujero estaba en `PanelLayoutContractTest` de JetBrains y se cerró
igual, en los dos a la vez.

`bin/`/`obj/` de los cuatro proyectos van al `.gitignore` raíz (`visualstudio-extension/**/bin/`,
`**/obj/`) — nunca se commitean. Versión propia, independiente de la CLI y de los otros clientes:
`./visualstudio-extension/bump-version.sh X.Y.Z` estampa
`GitReview.VS.csproj`, `source.extension.vsixmanifest` y
`Directory.Build.props` a la vez (cubierto por `tests/version-consistency.bats`).


---

## 12. Extensión de VS Code

`vscode-extension/` es un proyecto npm aparte (TypeScript + esbuild), con su propio job en CI. Nunca
deriva estado por su cuenta: todo lo que muestra sale de reinvocar `git review status --porcelain` /
`--why` sobre la CLI del `PATH`, así que hay que tener este checkout instalado (`./install.sh`) para
**correrla** en un editor de verdad. Los tests no: `runTests.ts` pone el `bin/` del checkout al
frente del PATH que hereda el host, así que el fixture y la extensión bajo test corren siempre la
CLI de este árbol. El diseño completo está en `specs/002-extension-vscode/`
(`contracts/cli-invocation.md` es la lista cerrada de lo que puede invocar). Su
`README.md` es único y va en **inglés** (es producto, no documento de trabajo):
la regla de los dos README es de los README de la raíz, no de éste.

Ese `README.md` y el `CHANGELOG.md` de al lado **viajan dentro del `.vsix`**: son las pestañas
*Details* y *Changelog* del listado del Marketplace, así que están escritos para quien instala la
extensión, no para quien la desarrolla — eso vive en `vscode-extension/CONTRIBUTING.md` (excluido
del paquete por `.vscodeignore`, junto con `src/`, `test/` y `preview/`). Dos cosas que se rompen
fácil ahí: los **links tienen que ser absolutos**, porque `vsce` reescribe los relativos contra la
raíz del repo ignorando el `repository.directory` del `package.json` (un
`../README.md` termina como `.../blob/HEAD/../README.md`, roto), y la superficie que el README
describe —acciones del panel, settings, versión mínima de la CLI— tiene que seguir a `contributes`
del `package.json`.


- **Editor de pruebas:** abrir `vscode-extension/` en VS Code y F5 (config *Run Extension* de
  `.vscode/launch.json`) levanta un **Extension Development Host**
  con la extensión cargada desde el checkout; los cambios entran con *Developer:
  Reload Window* en esa ventana, no reiniciándola. El panel sólo tiene algo que mostrar dentro de un
  repo con review activo: armá uno con `./tests/sandbox.sh`, arrancá el review
  (`git -C <sandbox>/work review start feature/checkout` entra en walk, porque el sandbox commitea
  un walkthrough) y abrí `<sandbox>/work` en el host. Ojo: el host hereda el `PATH` del VS Code que
  lo lanzó, no el que arma el `env.sh` del sandbox — o instalás el checkout, o apuntás la setting
  `gitReview.path` a `bin/git-review`.
- **La suite de integración va en el contenedor**, misma regla que bats: los 91 tests tardan 38 s
  adentro contra 16 minutos nativos en Windows (26×), y pasan los mismos 70. El script
  (`vscode-extension/test/run-docker.sh` + `test/Dockerfile` + `entrypoint.sh`)
  monta el repo read-only, lo copia a `/work` porque `npm install` escribe, y cachea `node_modules`,
  el VS Code descargado y el cache de npm en volúmenes nombrados (`grv-vscode-*`) — sólo la primera
  corrida los paga. Tres cosas de ahí adentro que no son obvias: corre como el usuario `node` y no
  como root, porque Electron se niega a arrancar como root sin `--no-sandbox` y ese flag saldría de
  `runTests.ts`, o sea del árbol; hace `chmod +x` sobre `bin/`, porque el bind mount desde Windows
  puede aplanar el bit ejecutable y sin él todo fixture muere con un `is not a git command` que no
  dice nada; y la imagen fija **`VSCODE_CLI=1`**, sin lo cual VS Code resuelve el entorno de un
  login shell y pisa con él el `PATH` que `runTests.ts` preparó — la extensión no encuentra la CLI y
  los 91 tests fallan con `cli-missing`.
- **`test:integration` corre contra `dist/`** y lo recompila solo (`pretest:integration`), así que
  lo verde siempre es el código actual.
- **Dos specs de integración abren tabs y son flaky en Windows** por el host de test, no por la
  extensión. Correr en el contenedor las saca del medio; si aun así ves un `no se abrió ningún tab`
  en el runner de Windows, medí el baseline en un checkout sin tocar antes de buscar la causa en tu
  cambio.
- **El `--user-data-dir` del host va a un temp corto, no al default de test-electron**
  (`test/integration/helpers/userDataDir.ts`). VS Code arma el socket IPC de su main como
  `<user-data-dir>/<version>-main.sock`, y en POSIX ese path no puede pasar de `sun_path` (103 chars
  en macOS, 107 en Linux): con el default `<extensionRoot>/.vscode-test/user-data`, el checkout del
  runner de GitHub —que repite el nombre del repo— se iba a 113 y el editor moría con
  `EINVAL` antes de correr un test. Fallaba sólo en macOS, pero no por margen:
  el mismo path mide 112 en Linux y ubuntu zafa porque VS Code prefiere
  `XDG_RUNTIME_DIR` cuando existe (Windows usa named pipes, sin límite). O sea que un contenedor
  Linux sin esa variable y con el checkout en un path largo reproduce el fallo de macOS. Si tocás
  esos args, el flag tiene que ir como
  `--user-data-dir=<dir>`: con un espacio, `hasArg` de test-electron no lo ve y reinyecta el default
  largo. `test/unit/userDataDir.spec.ts` cubre las dos cosas contra `darwin` explícito, así que la
  regresión cae en cualquier SO.
- **`npm run preview`** genera `out/preview/index.html` (y lo imprime como URL
  `file://`): los veintisiete estados del panel lado a lado, a ancho de sidebar, con selector de tema
  dark/light/alto contraste. El pane es el `panelHtml()` real y los estados de `preview/fixtures.ts`
  son salida `--porcelain` de ejemplo pasada por el parser y el modelo reales, así que **sigue al
  código y no se mantiene aparte**. Lo que no puede afirmar: los botones no tienen extensión del
  otro lado; las variables de tema de `preview/build.ts` son una aproximación — si el panel empieza
  a usar una `--vscode-*` que no está en esa lista, agregarla es parte del cambio; y el pane
  `loading` es ese estado congelado — su temporización (el umbral antes del esqueleto, el techo de
  un `--why` lento)
  sólo ocurre navegando. Para comportamiento, F5.


---

## 13. Assets del logo y la landing

### Assets del logo

**`assets/logo.svg` es el maestro** — vector puro, `viewBox="0 0 128 128"` y **sin `width`/
`height`**, para que escale a cualquier tamaño. Todo lo demás sale del mismo generador,
`vscode-extension/media/_build_icon.py`, que en una corrida escribe los PNG y SVG de la extensión,
el maestro, `docs/logo.svg` (el favicon de la landing), los cuatro SVG del plugin de IntelliJ y los
PNG/SVG de
`visualstudio-extension/media/` + `src/GitReview.VS/Resources/` (VSIX, tamaños 90/128/256).
**Ninguno se edita a mano:
se cambia el generador y se regenera** (`python
vscode-extension/media/_build_icon.py`) — los comentarios que le pongas a un SVG los borra la
próxima corrida, y los `_preview-*.png` que deja al lado son hojas de control, están gitignoreadas.

`docs/logo.svg` es byte por byte igual al maestro y existe sólo porque el hosting publica **únicamente
`/docs`**: la landing no puede referenciar `../assets/`.
`npm run check:logo-assets` (`scripts/check-logo-assets.mjs`, en CI junto al check del contrato
multi-cliente) verifica el contrato entero: el maestro sin tamaño fijo y sin raster embebido, su
geometría contra `media/icon.svg`, la copia de `docs/` idéntica al maestro, que la landing la use de
favicon, y los 40×40 / 16×16 que exige JetBrains.

### La landing

`docs/index.html` se publica con Cloudflare Workers Static Assets en
`https://git-review.ezevillo.com/` al pushear un tag **`landing-vX.Y.Z`**. El tag
separa integración y publicación, con una cadencia independiente de la CLI y los
clientes y un commit preciso al que volver. Los pushes comunes a `main` no
publican la landing. La primera publicación en Cloudflare se comprobó el
2026-11-03 con `landing-v0.1.0`.

`.github/workflows/release-landing.yml` hace checkout de ese commit, comprueba
logo y landing y publica `docs/` y el Worker de los videos (`landing/`) con
Wrangler fijado a una versión, sin build. `CLOUDFLARE_API_TOKEN` y `CLOUDFLARE_ACCOUNT_ID` pertenecen a Actions;
la landing no tiene variables de runtime ni instala dependencias propias.
El workflow valida el tag y la configuración y serializa los despliegues.
No crea un GitHub Release ni altera el `latest` de la CLI.

`wrangler.jsonc` declara el Custom Domain y sirve el directorio desde `/`.
`tests/release-landing.bats` comprueba los guards y el argv real de publicación
sin acceder a la red. Para previsualizarlo, consultar `CONTRIBUTING.md`.

El portfolio sólo enlaza este subdominio. Se retiraron del código el hub de
Netlify, su proxy y la edge function de barra final. Las URLs anteriores no se
conservan ni redirigen por decisión de Ezequiel: los proyectos todavía no tenían
usuarios. Cada subdominio anuncia su propio sitemap desde `/robots.txt`.
GitHub Pages sigue desactivado. La guía de operación vigente es `CONTRIBUTING.md`.

- `docs/logo.svg` es el favicon: copia generada del maestro (ver *Assets del logo*), nunca a mano.
- `docs/og.png` es la preview de los links, y **la genera `scripts/og/render.mjs` desde
  `scripts/og/card.html`** (Chrome headless, un solo disparo del viewport): como el logo, no se
  edita a mano. Sale **a 2x, o sea 2400×1260 y no los 1200×630 nominales**, porque ese par es un
  *mínimo* para Open Graph y para Twitter y todos los scrapers bajan de escala solos; disparar a
  escala es además la única forma de que salga nítido en un paso, ya que remuestrear en JavaScript
  pediría un códec PNG y el navegador headless ya está ahí. Fue **copia de `demo-poster.png`** y dejó de serlo a propósito: un
  archivo hacía dos trabajos distintos —la carátula del video de YouTube de los dos README y la
  tarjeta social de la landing— y actualizar uno mentía sobre el otro. Cuando las demos reales de
  los IDE reemplazaron la promoción del recorrido de terminal, `demo-poster.png` quedó sin
  consumidores y se eliminó; la tarjeta sigue representando el producto de hoy. Su contenido
  es **el demo walk de la landing verbatim** (la misma paleta, la misma IBM Plex Mono, las mismas
  cuatro entradas de `rate-limit`) — copiarlo en vez de inventar copy nueva es lo que evita una
  cuarta superficie que mantener sincronizada; si los tokens de la landing se mueven, se mueven
  también en `card.html`. El `<head>` declara `og:image:width`/`height` porque Slack y Discord
  dibujan la card chica hasta que bajan y miden la imagen ellos mismos, y un `…:alt` en las dos
  puntas para quien tiene las imágenes apagadas. Las URLs de `og:image` y `canonical` están
  hardcodeadas a `https://git-review.ezevillo.com/`, junto a `og:url` y `twitter:image`.
  Las rutas de los assets son relativas al directorio de la landing.
- `docs/` **no** está en `files` de `package.json`, así que no viaja en el tarball de npm ni infla
  el paquete.


---

## 14. Release y versionado

Los releases de la CLI se cortan pusheando un tag `vX.Y.Z`: el workflow crea el GitHub Release, fija la
fórmula y publica a npm vía Trusted Publishing (OIDC, sin `NPM_TOKEN`: el repo está registrado como
trusted publisher en npmjs.com).

Los clientes versionan **aparte** de la CLI y entre sí, con el mismo patrón de un comando que
estampa todos los sitios que deben coincidir:

- `./vscode-extension/bump-version.sh X.Y.Z` — `package.json` + las entradas propias del paquete en
  `package-lock.json`
- `./jetbrains-plugin/bump-version.sh X.Y.Z` — `pluginVersion` en
  `gradle.properties` (Gradle parchea `plugin.xml` al build)
- `./visualstudio-extension/bump-version.sh X.Y.Z` — `<Version>` en
  `GitReview.VS.csproj`, `Identity Version=` en `source.extension.vsixmanifest`
  y `GitReviewClientVersion` en `Directory.Build.props`
- `./tui/bump-version.sh X.Y.Z` — `TUIVersion` en `tui/internal/domain/version.go`

Los bumps de la CLI y la TUI conservan las fórmulas completas. Estampar la versión y las URLs antes
de publicar dejaba a Homebrew apuntando a archivos inexistentes. Cada workflow actualiza la versión,
las URLs y sus hashes en el mismo commit después de publicar el GitHub Release.

Los headings del CHANGELOG de cada cliente se escriben a mano. Un
`tests/version-consistency.bats` protege contra el drift de la CLI y de los cuatro clientes.

**Y ahora son cinco CHANGELOG: la CLI también tiene el suyo.** No lo tenía —los releases salían con
`--generate-notes`, que enumera todos los commits desde el tag anterior, y como los cuatro clientes
comparten esta historia, un release de la CLI listaba los de ellos—. El de la CLI arranca en 0.2.1
porque es hasta donde había material verificable; lo anterior queda en los Releases de GitHub.

**El extractor de la sección matchea por prefijo, no por igualdad, y eso no es un detalle.** Los tres
workflows sacan el cuerpo del Release con el mismo `awk`, y la primera versión comparaba
`$0 == "## [X.Y.Z]"` contra un heading que lleva fecha (`## [0.3.0] — 2026-08-30`): no matcheaba
nunca, así que el `if [ ! -s "$notes" ]` de abajo tapaba el fallo con su fallback y el release salía
igual. Se descubrió mirando el body publicado de `jetbrains-v0.3.0`, que dice
«See jetbrains-plugin/CHANGELOG.md» y nada más. Es la misma familia que §15.3 y §16.1 —un extractor
que no hace lo que su comentario dice, con todos los gates en verde— y el gate correspondiente,
`tests/release-notes.bats`, corre el `awk` **real** contra los cinco archivos **reales** en vez de
inspeccionar el YAML: un heading que no extrae nada falla ahí, no en el release.

**El piso de CLI de un cliente no puede adelantarse al release que lo satisface.** `min_cli_version`
es un mapa por cliente y que los cuatro difieran es el estado esperado, pero un piso apunta a una
versión **publicada**: `min_cli_version.tui` fue `0.8.0` mientras el verbo `ui` vivía sólo en `main`,
así que quien instalaba desde npm o brew tenía una CLI que el cliente consideraba al día y un
`git review ui` que no existía —y la TUI no podía decir `cli-outdated`, porque `0.8.0 ≥ 0.8.0`—. El
orden es siempre el mismo y no se puede acortar: se corta el `vX.Y.Z` de la CLI que trae el verbo, y
recién ahí el piso del cliente sube a esa versión.

**En la 0.13.0 el piso subió para obligar a actualizar, no porque faltara un verbo.** Los cuatro
clientes que salen con ella la exigen, aunque degradan bien con la 0.11.0: las imágenes se ofrecen
sólo si la CLI las anuncia y los tags de Compare viajan en un registro aparte. Con el piso viejo,
quien actualizaba sólo el cliente no veía lo nuevo y nada le decía por qué. Fue una decisión de
Ezequiel para este corte. El orden no cambia: primero se publica la CLI.
La 0.14.0 sigue el mismo criterio: los avisos nuevos de Finish los escribe la CLI.

**El CHANGELOG del plugin de JetBrains no es sólo documentación: es lo que se publica.** La sección
de la versión que se está sacando se renderiza a HTML y va al `<change-notes>` del descriptor
(plugin `org.jetbrains.changelog` + `changeNotes` en `build.gradle.kts`), que es la pestaña *What's
New* del Marketplace y el diálogo que el IDE muestra antes de actualizar — la misma sección que
`release-jetbrains.yml` ya usaba para el cuerpo del GitHub Release. Es decir: el heading
`## [X.Y.Z]` se escribe a mano **antes** de tagear, o el release publica notas vacías (cae a un link
al CHANGELOG, que es un piso, no la intención). El check del contrato falla si `changeNotes`
desaparece del `build.gradle.kts`.

**La TUI también tiene namespace y workflow propios**, y ninguna tienda: `tui-v*` dispara
`release-tui.yml`, que verifica el commit taggeado en los tres sistemas, cross-compila los siete
binarios estáticos con `CGO_ENABLED=0` en Ubuntu, comprueba que existan los siete y que `SHA256SUMS`
los cubra exactamente, crea el Release y actualiza la fórmula en la rama por default. Usa
**`--latest=false`** para que los dos `web-install` sigan resolviendo `releases/latest` a la CLI.
Las notas salen de la sección del tag en `tui/CHANGELOG.md`.

**El plugin de JetBrains tiene su propio namespace de tags y su propio workflow**
(`release-jetbrains.yml`): un `jetbrains-v*` lo publica al Marketplace (`publishPlugin`, con el
secret `JETBRAINS_MARKETPLACE_TOKEN`), mientras que `vX.Y.Z` sigue siendo sólo la CLI. El trigger es un
tag y no un push con `paths:` porque el Marketplace rechaza una versión que ya tiene: «cambió el
plugin» sólo es publicable cuando cambió `pluginVersion`, y el tag lo dice explícito (el workflow
aborta si los dos no coinciden). Dos cosas de ahí que no son obvias: el Release de GitHub que crea
va con **`--latest=false`** — los dos
`web-install` resuelven `releases/latest` para elegir el ref de la CLI, así que un release del
plugin marcado latest le haría instalar un `jetbrains-v*` — y las notas salen del CHANGELOG del
plugin y no de `--generate-notes`, que listaría todos los commits de la CLI desde el tag anterior de
la historia compartida. El
`cache: gradle` del job `jetbrains-plugin` de `ci.yml` no está ahí para ese job:
los caches de Actions tienen scope por rama y un tag no es la default branch, así que lo único que
el release puede restaurar es lo que ese job escribió en el último push a `main` — sin eso cada
release rebaja un IDE por producto verificado.

## 15. La copy de los paneles

Los tres clientes le hablaban a alguien que ya conocía la CLI, y no por descuido: los textos eran
**precisos sobre el mecanismo**. Un tooltip decía `git review forget --draft (with confirmation)`,
una confirmación arrancaba con el comando y seguía con globs (`review-fixes/*`, «banked edits»,
«delta markers»), y el banner de cierre mandaba a la terminal —`git review finish --abort`,
`clean --keep-fixes`— teniendo los dos botones que corren justo eso tres centímetros más abajo.
Nada de eso contesta la pregunta que alguien tiene delante de un panel.

Tres reglas, en orden de importancia:

**1. El próximo paso se dice sólo si está fuera del panel.** Si el próximo paso es un botón que ya
está en pantalla, el botón *es* el texto: nombrarlo en prosa lo dice dos veces y encima enseña una
sintaxis que quien mira el panel eligió no usar. Se escribe el próximo paso cuando vive en otro
lado —Source Control, el editor, `git checkout --`— porque ahí el panel es lo único que puede
señalarlo. El banner de `finish-pending` es el caso de manual: «Commit and push them from Source
Control» se queda, los dos comandos se fueron.

**2. Tres capas, y el mecanismo nunca en la primera.** Etiqueta (qué hace, 1-3 palabras); contexto
(una oración, sólo si el resultado no es obvio o no tiene vuelta atrás); detalle técnico —el
comando, el stderr, la ruta— siempre a un clic, nunca en el camino.

**3. Se confirma lo que no se puede deshacer.** Un cartel que aparece siempre deja de leerse, y
entonces tampoco se lee el que importa. Por eso la confirmación de `start` **se borró**: el
asistente ya pregunta cuatro cosas, la quinta pantalla repetía las cuatro respuestas y agregaba el
comando, y `start` no destruye nada (se niega solo con el árbol sucio, y una review empezada se
cancela con un botón). Lo que sobrevive de esa pantalla es la frase, mudada al paso que ahora
ejecuta: el título del picker de forma de lectura nombra la rama (`UserCopy.startLayoutTitle`).

**Un aviso de estado obsoleto, no diez.** Eran diez constantes por cliente —catorce literales en VS
Code— y cada una nombraba el verbo que no corrió: «nothing was finished», «nothing was saved». Ese
verbo no es información, es el botón que el revisor acaba de apretar. Lo único que no puede deducir
es *por qué* no pasó nada, y eso es idéntico en los diez casos. Tampoco lleva «try again»: el panel
ya se refrescó solo, así que el estado que se ve al leer el mensaje es el nuevo.

**Los fallbacks de error dicen qué no pasó, no qué comando falló.** Son lo único que llega cuando la
CLI muere *sin stderr* (matada, rota, un exit ≠ 0 mudo), o sea el peor momento para contestar con
un argv. Cuando la CLI **sí** trae stderr no cambió nada: ese texto se sigue mostrando tal cual
(FR-024), porque los mensajes de esta CLI dicen qué pasó y cómo salir.

**Un nombre por concepto, y ninguno prestado de git**: `orphan` → `broken`, `no metadata` →
`details are gone`, `uncovered` → `not covered`, `banked edits` → `saved edits`, y un solo verbo
para borrar (`Delete`, no `Discard`/`Clean`/`Forget` según el día). La distinción entre el
*walkthrough* (el archivo del autor, versionado en el PR) y el *reading order* (el que escribe el
revisor) sí se mantiene: son dos objetos distintos y el producto los trata distinto.

**Esto es de los paneles, no de la CLI.** `git review status` sigue imprimiendo `(uncovered)` y los
README siguen diciendo «banked edits»: esa superficie es para quien eligió la terminal, y ahí el
vocabulario de git es el vocabulario correcto.

**Dónde vive cada texto.** El patrón que ya tenían JetBrains y Visual Studio —un `UserCopy` con
todas las cadenas— es ahora también el de VS Code (`src/review/userCopy.ts`), y el canónico sigue
siendo `contracts/client-product-surface.yaml`. Los tooltips entraron ahí: se declaraban en cuatro
formas distintas y sólo una tenía parser, así que el de `openAllChanges` vivía en el contrato sin
que nadie lo verificara. Ahora `check-client-product-surface.mjs` barre **toda** clave que empiece
con `tooltip` y la exige en los tres paneles (con `not_in:` en la misma línea como única excepción),
en vez de una regex por forma que se olvida de la quinta.

### 15.1 El acuse de recibo: lo que el panel muestra no se notifica

La primera pasada dejó una notificación que era el diagnóstico entero en un párrafo. Al crear un
borrador desde el asistente caía esto, y el panel se actualizaba al mismo tiempo:

> wrote $GIT_DIR/review-walkthrough/feature/legacy.md with 1 file(s) from origin/feature/legacy;
> fill in the order and why, then run `git review walkthrough draft --build feature/legacy` — note:
> feature/legacy already carries a walkthrough from its author; your draft takes precedence over it
> while it exists. Delete it to go back to theirs. note: no authoring guide. Create one with:
> `git review walkthrough guide` (yours, outside the work tree) `git review walkthrough guide --team`
> (this repository, committed)

Las tres partes tienen su propia fila en el panel que el refresco acaba de dibujar: el archivo y el
comando siguiente son la fila del borrador y su botón *Validate and start*; el walkthrough del autor
al que tapa es la fila de arriba, con su badge; y la guía que falta son las dos filas de guías, cada
una con su *Create*. Era el panel entero, repetido en prosa, con tres comandos encima.

**Toda mutación refresca el panel antes de hablar**, así que en el camino feliz el acuse ya está en
pantalla. No notifican: crear un borrador, `walkthrough build` (que además abre el archivo) y un
`finish` que quedó `pending` (cuyo banner decía la misma frase que el toast, un segundo después).

Sí notifican los que el panel no puede contestar: un `update` de borrador —«N kept, M added, K
dropped», que la fila no muestra porque sólo trae el par nuevo—, copiar al portapapeles, y el
`finish` residual sin registro `pending`, que es el único caso sin banner.

**Cuál de los dos es se decide por lo que se pidió, nunca leyendo la salida de la CLI.** `create` y
`update` corren exactamente el mismo comando, así que la distinción no está en el texto: viaja en
`DraftFlowState.Create.update`, puesto por `initialDraftFlowState` a partir del `DraftStep` que el
revisor eligió. La misma forma tiene el otro lado: `finishSuccess` devuelve `null` cuando el panel
ya lo dijo, de modo que la regla vive en el dominio compartido y no repetida en tres hosts.

Cuidado con revertir esto a «mostrar sólo stderr»: esa fue la versión anterior y tenía un bug propio
—apretar la oferta de *update* no producía señal ninguna, porque el resultado del verbo viaja por
stdout— que es justo lo que `draftOutcomeMessage` vino a arreglar. Las dos funciones conviven a
propósito.

**Las notas que la CLI emite en verde** —`start` ofreciendo `walkthrough draft`, `draft` ofreciendo
`walkthrough guide`— quedaron fuera de esta pasada porque filtrarlas desde el cliente exigiría
parsear la salida humana, que el contrato prohíbe. Se arreglaron en la CLI: ver §15.2.

### 15.2 Advice: lo que quien tiene el porcelain no necesita

§15.1 terminaba con un pendiente: varias notas que la CLI emite **en verde** ofrecen un comando, y en
un panel ese comando es un botón que está a la vista. Filtrarlas del lado del cliente exigiría
parsear la salida humana, que su contrato de invocación prohíbe. La única solución de fondo era que
la CLI no las emitiera cuando quien la invoca ya ofrece el control, y es lo que se hizo.

**El mecanismo es el de git, no uno nuevo.** `git status` sugiere comandos y `advice.statusHints=false`
los apaga dejando el estado. Acá la llave es `reviewworkflow.advice` (o `GIT_REVIEW_ADVICE` en el
entorno, que gana, como los knobs de git); sin definir significa **encendido**, así que una terminal
conserva todas las notas de siempre. Los tres clientes exportan la variable en **un solo lugar**: su
invocador (`invoke.ts`, `CliInvoker.kt`, `CliInvoker.cs`).

**La definición es una pregunta, no una lista.** ¿Quien invoca ya tiene esto? Dos formas de que la
respuesta sea sí, y las dos son advice:

- **ofrece un comando o un flag** — el panel tiene el botón (`use --local`, `then run git review
  walkthrough draft --build`, `Create one with: git review walkthrough guide`);
- **es estado que ya viaja como registro porcelain** — el panel tiene la fila (qué guía está en
  vigor, que el borrador tapa el walkthrough del autor, que hay un borrador archivado).

Lo que **no** es advice es todo lo demás que el verbo tiene para decir: una entrada que el PR ya no
cambia y su path, un cursor que se movió, una rama que difiere de la local, un walkthrough que no
aplica al rango. Ningún registro las lleva, así que ninguna fila puede contestarlas, y se imprimen
igual con el advice apagado. Esa es la línea — **no** cuán larga es la nota.
`tests/suite/advice_test.go` prueba las dos mitades, y el test que cuida la de abajo (una entrada
caída se sigue nombrando) es el que rompe si alguien vuelve a confundir «largo» con «prescindible».

Las notas mixtas conservan su estado y pierden su oferta, con `advice_suffix`: «reviewing X, which
differs from your local Y» se queda; «; use `--local` to review what you have checked out» se va. Un
suffix y no una nota aparte porque las dos mitades son una oración.

**Los tres números del update viajan como registro, no como frase.** Es lo único que el verbo dice y
ninguna fila contesta —la del borrador muestra el par annotated/total **nuevo**, nunca lo que se
movió para llegar ahí—, así que apagar la frase sin reemplazo dejaba *Update* sin señal, el bug que
§15.1 acababa de arreglar. `walkthrough draft --porcelain` (y `init --porcelain`) emiten
`merged<TAB>kept<TAB>added<TAB>dropped` en lugar de la línea humana, y la frase la escribe
`UserCopy.draftUpdated` de cada cliente: sin ruta absoluta, sin comando, y sin decir los ceros —«0
added, 0 dropped» es hacer leer dos cifras para descubrir que no pasó ninguna de las dos cosas. Un
create emite el mismo registro con `0 kept, N added, 0 dropped` para que tenga **una sola forma**: un
cliente no debería tener que saber qué paso corrió para leer la respuesta.

Sin registro (una CLI vieja) el acuse se cae entero y el cliente se calla. Es deliberado: una
mutación sin acuse molesta menos que un acuse inventado, y el panel igual se refrescó. El caso real
lo cubre `min_cli_version`, que subió a 0.8.0 porque `--porcelain` es superficie nueva y una CLI
0.7.0 lo rechazaría con `unknown option` — o sea el borrador no se escribiría.

### 15.3 Que `confirms:` gobierne

Mirando el código para lo de arriba apareció algo peor que una copy repetida: **`confirms:` del
canónico no gobernaba nada en ninguno de los tres**. En JetBrains `requiresConfirmation(id)` se
consultaba en un `if` de cuerpo vacío; en Visual Studio sólo en un `default:` que hacía un refresh
no-op; en VS Code la tabla no existía y había 16 `showWarningMessage` sueltos en 16 archivos. El
diálogo real vivía esparcido en cada acción, y `ConfirmationContractTest` comparaba una constante
contra el YAML que nadie leía para decidir.

La prueba estaba en el árbol: el canónico decía `startFromDraft: {confirms: true}`, la tabla de
JetBrains tenía `START_FROM_DRAFT`, y el comportamiento real ya no confirmaba en ninguno de los tres
—`runStart` había dejado de hacerlo—, con las cinco suites en verde. También explica por qué dos
clientes se movieron juntos y el tercero no: no era un gate haciendo su trabajo, era que dos
comparten `runStart`.

**Una puerta por cliente, y toma el id.** `UiMessages.confirm(project, id, …)`,
`GitReviewDialogs.Confirm(id, …)`, `confirmMutation(id, …)`. El id no cambia lo que se dibuja: cambia
que un llamador no pueda abrir un modal que el contrato no declara. En runtime un id no declarado se
reporta y **confirma igual** — un cartel de más molesta, uno de menos borra trabajo sin preguntar.

**Tres gates, y los tres se probaron rompiéndolos:**

1. la tabla del cliente == el `confirms: true` del canónico;
2. todo id declarado **pasa por la puerta**;
3. **no hay ningún otro modal** fuera de ella.

El (2) se escribió dos veces. La primera versión preguntaba «¿el archivo menciona la puerta y
menciona el id?», y con el call site de `saveReview` cambiado a otro id **daba verde**: el string
`saveReview` está en ese archivo como nombre de función, de comando y de import. La versión que
quedó extrae el **primer argumento** de la llamada y compara conjuntos, en las dos direcciones. Un
gate que no se probó rompiéndolo es exactamente el gate que este §15.3 vino a arreglar.

**Dos formas que no encajan, las dos declaradas y no escondidas:**

- **`walkthroughInit`** no confirma: elige entre dos cursos («Update» / «Start over»), y la puerta no
  puede expresarlo porque su «no» es un cancel. Sigue siendo `confirms: true` porque hay un modal
  entre el clic y la mutación, que es lo que esa clave significa; los tres gates lo excluyen por
  nombre, y el modal lleva el comentario que lo dice.
- **`forgetReview`** no tiene `ControlId`: llega por el menú y la paleta, y el canónico declara
  `confirms:` **por control**, así que no hay dónde declararlo. Comparte la puerta del housekeeping
  con `clean`, que sí lo tiene, y pasa el de `clean`. Es el hueco conocido: cerrarlo es declarar
  `confirms:` también en `actions:` y darles `ControlId` a las acciones que no dibujan control.

Un detalle del barrido: el checker leía `confirms:` de dos bloques y el canónico lo declara en
**tres formas** —entrada inline con `id:`, clave de mapa en una línea, y clave de mapa en bloque—.
Con la lista de bloques, `discardGuide` y `discardInventory` quedaban afuera en silencio. El barrido
que quedó recorre el archivo entero recordando la última clave abierta, que es lo que una regex
sola no puede hacer.

### 15.4 El reveal: que el panel esté a la vista

§15.1 dejó una regla —«lo que el panel muestra no se notifica»— apoyada en un supuesto que nadie
garantizaba: **que el panel esté a la vista**. El borrador nace en el asistente de inicio, que corre
sobre el editor; con la vista cerrada o el sidebar en otra pestaña, la fila nueva se dibuja donde
nadie la ve, y como esa mutación tampoco notifica, no queda ningún acuse en ningún lado.

**Se revela, no se notifica.** El acuse correcto es la cosa, no un párrafo sobre la cosa — que es la
regla 1 otra vez. Y **sin robar el foco**: `view.show(true)` en VS Code, `ToolWindow.show()` (no
`activate`) en JetBrains, `IVsWindowFrame.ShowNoActivate()` en Visual Studio. El revisor sigue
escribiendo donde estaba; lo que cambia es que el panel deja de estar tapado.

**La lista es corta a propósito:** `startReview`, `startFromDraft`, `continueReview`, `finishReview`
— sólo las mutaciones cuya respuesta es un bloque que **antes no estaba**. Una guía que se crea, un
borrador que se descarta, un cursor que avanza mueven una fila ya dibujada, y para verlas el panel
tenía que estar a la vista igual. Si el panel salta en cada mutación, deja de significar que pasó
algo — el mismo error que notificar en cada mutación, un escalón más arriba.

De las cuatro, `startReview` es la que importa y la que menos se nota: es el **único** camino que
puede terminar *sin* cambiar de situación —el del borrador, que deja el panel en `no-review` con el
bloque nuevo arriba de todo— y es justo el que motivó todo esto.

**Nació con sus gates, y esa es la decisión.** `confirms:` había estado años declarado en tres
lugares sin gobernar en ninguno (§15.3); una tabla nueva sin gate nace decorativa. Así que `reveals:`
copia la forma entera: una puerta por cliente que toma el id, y tres chequeos —la tabla == el
canónico, todo id declarado pasa por la puerta leyendo el **argumento**, y ninguna otra superficie
trae la ventana al frente—. Los tres se probaron rompiéndolos.

Una diferencia con la puerta de confirmación, y es deliberada: ante un id no declarado, `confirm`
**confirma igual** y el reveal **no revela**. Un cartel de más molesta y uno de menos borra trabajo
sin preguntar; un reveal de más es exactamente el ruido que esta tabla existe para evitar.

**Lo que no cubre:** el scroll. Un panel visible pero scrolleado en el pie tampoco muestra la fila
nueva, que nace primero en `no-review`. Llevarlo al tope es otra superficie —un mensaje al webview en
VS Code, otra cosa en cada host— y no entró acá.
### 15.5 La espera: no contestar antes de haber mirado

Al abrir el IDE, los tres paneles mostraban seguido «no se encontró la CLI» —con su botón de
instalar— arriba de una CLI perfectamente instalada, y a los pocos segundos se corregían solos. Un
cartel que se desmiente solo enseña a no leer ninguno, que es el mismo daño que hace un diálogo de
confirmación que aparece siempre (§15).

**El arranque no es una situación.** El panel tiene ocho, y ninguna significa «todavía no miré».
Entre «la CLI está y contesta» y «la CLI no está» vive un tercer resultado —**no se pudo saber**— y
el arranque es justo donde aparece: el host recién levanta, el disco está saturado, el proceso tarda
o muere sin decir por qué. Leer ese tercero como ausencia es lo que ponía la pantalla de instalar
sobre una instalación sana.

**La ausencia pide evidencia, no un fallo cualquiera.** El veredicto de `git review --version` se
decide con una sola tabla, igual en los tres clientes (`versionVerdict` / `VersionVerdict`):

| Lo que volvió | Veredicto |
|---|---|
| exit 0 | la CLI contestó |
| el fallo **nombra** la ausencia (`is not a git command`, `not found`, `no such file`, `ENOENT`, `CreateProcess error=2`) | no está |
| timeout | no se pudo saber |
| cualquier otro exit code o error de spawn | no se pudo saber |

Dos consecuencias que no son obvias. Un **timeout es lo contrario** de una CLI ausente: un proceso
que no existe no tarda en no existir, así que ahí lo que corresponde decir es que tardó y dónde
mirar, no ofrecer instalar lo que ya está instalado. Y **`stdout` no entra en el veredicto**: un
build que imprime su versión en otro lado sigue de largo al `status`, en vez de salir por el panel
como una CLI vieja — `isOutdated("")` devuelve `true`, y esa era la otra mitad del mismo bug.

**Lo que no es evidencia se reintenta antes de publicarse.** Dos reintentos de 400 ms, y el panel
sigue en su superficie de espera porque todavía no se publicó nada. Una demora de menos de un
segundo en el arranque cuesta bastante menos que un cartel que hay que desmentir diez segundos
después, que es lo que hacía el sondeo de fondo (`CLI_PROBE_INTERVAL_MS`). Acotado a propósito: una
respuesta que no llega nunca también tiene que terminar en algo.

**Y hay una frase para el momento en que no se sabe nada.** «Reading the review state…», declarada
en `strings.waiting_text` del canónico y verificada en los tres paneles. JetBrains y Visual Studio ya
la tenían (`paintWaiting`, `RenderWaiting`); VS Code se quedaba en blanco, y ese blanco lo llenaba el
modelo que el webview había guardado con `setState` — o sea, el `cli-missing` de la sesión anterior,
repintado de memoria antes de que nadie hubiera vuelto a mirar. Por eso las tres situaciones que son
**respuestas sobre el entorno** (`cli-missing`, `cli-outdated`, `error`) no se repintan al
reconstruirse el webview: el resto sí, que evita el parpadeo sin afirmar nada.

**El gate de que nada se dibuje antes de tiempo es el mismo en los tres**, y ya existía en dos:
`hasResolvedState` en JetBrains, `HasResolved` en Visual Studio, y ahora `hasResolved` del
`ReviewStateManager` de VS Code, que es lo que hace que un aviso de *busy* llegado durante el
arranque no alcance para pintar la semilla.

**Una acción tampoco decide sobre la semilla.** El menú *Tools → git review* funciona con un panel que
nadie abrió, y ahí nadie leyó nada: la guarda comparaba la semilla con el repositorio y Compare decía
que había cambiado, Continue no veía reviews guardadas y Next no hacía nada. En JetBrains las acciones
heredan de `StateAction`, que lee el estado si falta. Visual Studio ya refrescaba antes, pero abrir el
panel dispara su propia lectura y el segundo pedido volvía enseguida, sólo encolado. Ahora espera a
`RefreshGate.Idle`. JetBrains lee sólo si falta y no en cada uso, para no sumar una lectura a cada Next
desde el teclado.

## 16. La TUI de terminal

El cuarto cliente es un módulo Go independiente (`tui/`), y lo que sigue es lo que no se deduce
leyendo su código.

**Es un cliente más, no un puerto de la CLI.** Lee los mismos registros porcelain que los otros
tres, respeta el mismo canónico y aparece en la matriz de `check-client-product-surface.mjs` con
`tui=yes`. Lo que cambia es el host, y ahí cada divergencia se declara en el contrato y no en el
cliente: `openAllChanges` es `not_in: [tui]` —abrir N diffs de golpe no es un gesto que un pane de
multiplexor pueda sostener, y N invocaciones seguidas del difftool son una avalancha— y
`reveals.tui` es `[]` con su gate propio, porque un pane lo abriste vos y robarle el foco a alguien
en un multiplexor es agresión, no un acuse.

**La copy propia se declara igual que la compartida.** `per_client_strings` existe para esto: la
copy que antes se llamaba `multi_root_error` es `no_single_root`, porque una terminal fuera de un
repositorio no tiene el concepto de workspace multi-root y la causa alcanzable es la otra. Lo mismo
`after_install`: no hay ventana que recargar, y el texto viejo prometía un poll que FR-032 prohíbe
hacer y FR-069 prohíbe decir.

### 16.1 El mapa de teclas es un contrato, no una lista del cliente

`keymap:` vive en el canónico por lo mismo que `icon_vocabulary:`: es lo último de un control que
nadie declaraba, y un cliente que lo deriva solo se olvida de la mitad. La barra de teclas se dibuja
de ese mismo mapa, así que una tecla que existe y no se muestra es imposible por construcción.

**Y el gate tuvo la misma enfermedad que `confirms:`, por la misma causa.** Nació verificando en una
sola dirección —que toda tecla declarada en el canónico apareciera en `keymap.go`— y encima
buscándola como *string suelto* en el archivo, que es exactamente el `if` de cuerpo vacío de
JetBrains con otro disfraz. Con ese gate en verde, `f`/`finishReview`, `s`/`saveReview` y
`a`/`abortReview` estuvieron cableadas sin estar declaradas —dos de ellas destructivas—, y `enter`,
`q` y `ctrl+c` vivían hardcodeadas en `ui/keys.go` detrás de un comentario que explicaba por qué el
canónico no las declaraba: **una divergencia declarada del lado del cliente**, que es la forma que
`not_in:` y `reveals:` existen para prohibir. Sacar cualquiera de las seis del canónico no ponía nada
en rojo.

Quedó así, y las tres piezas son inseparables:

1. **Nada de teclas fuera del mapa.** `keymap.global:` declara las tres que no son acciones de
   producto (`enter` activa el control con foco; `q` y `ctrl+c` salen — `ctrl+c` necesita handler
   propio porque bubbletea pone la terminal en raw mode y no lo traduce a una señal). `ResolveKey`
   las consulta como consulta las otras cinco tablas, así que su propia promesa —«never a hardcoded
   parallel list»— dejó de ser falsa justo para las teclas que ningún gate comparaba.
2. **La comparación es por PAR y en las dos direcciones.** Cada sección del canónico se compara
   contra su variable de `keymap.go` como conjunto de `teclas → verbo`: lo que falta y lo que sobra
   fallan igual. Reasignar `f` a `F` dejando el literal `"f"` en cualquier otro lado del archivo
   —que el gate viejo aceptaba— ahora falla.
3. **Una tecla pertenece a una sola sección.** La reserva de `n`/`p` para el cursor de la review era
   el caso particular que motivó la regla; generalizada, es lo que permite que `ResolveKey` consulte
   las seis tablas en cualquier orden sin que el orden decida nada. Con gate en el checker y espejo
   en `keymap_test.go`.

### 16.2 El binario contesta a `-h` y a `--version`

`git review ui` pasa cada argumento sin tocarlo, y el binario no leía `os.Args` en absoluto: un
`git review ui --setp` arrancaba la TUI como si no le hubieran pedido nada. Ahora refuta lo que no
reconoce, con el mismo reparto que el dispatcher (`error:` a stderr, exit ≠ 0) y la misma disciplina
que los verbos POSIX: se rechaza con una pista accionable, no se adivina.

`--version` pesa más acá que en un cliente que viaja adentro de un IDE: la TUI se releasea con su
propio tag y su propia fórmula, así que `git-review-ui --version` es la única forma que tiene un
reporte de bug de decir qué build está corriendo. Los tres caminos (`-h`, `--version`, argumento
desconocido) contestan **antes** de leer un solo byte de estado de terminal, para que funcionen en un
pipe y sin TTY.

### 16.3 El log de invocaciones tiene cota

Una TUI no es un comando que termina: un pane abierto todo el día, con el watcher acelerando una
lectura en cada cambio de ref y de config, agrega varias entradas por refresco para siempre. Los
otros clientes ya tenían su cota —`CliLogSink` de Visual Studio es un ring de 500 líneas, y VS Code
le entrega el texto a un `OutputChannel` que además recorta stderr a 2000 caracteres—; acá son las
mismas dos, en los mismos dos lugares. Se descarta lo **más viejo**, que es el extremo correcto:
`showCliLog` existe para contestar qué corrió lo que acabás de apretar. El recorte de stderr corta en
un límite de rune, porque `decodeUTF8` se tomó el trabajo de garantizar UTF-8 válido y un corte por
bytes le devolvería al renderer una cola rota.

### 16.4 Los `.go` van LF en el checkout, no sólo en el commit

`gofmt` compara contra LF y reporta como no formateado todo archivo con CRLF. Sin la regla de
`.gitattributes`, un checkout de Windows con `core.autocrlf=true` falla `gofmt -l .` —el gate que el
propio `tui/CONTRIBUTING.md` le manda correr a quien desarrolla— sobre archivos que están LF en el
commit taggeado y verdes en CI. Es el mismo razonamiento que ya tenían los golden y las fixtures de
porcelain, y la misma clase de bug: lo que la herramienta compara son los bytes en disco, no los
bytes en git.

## 17. Comentarios portables de revisión

### 17.1 Dos documentos y una identidad completa

Local y Shared son Markdown editable e independiente. Elegir uno no recuerda
un destino para la próxima captura ni copia contenido del otro. El marcador
portable identifica el trabajo; no hay ids, estados ni respuestas obligatorias
por entrada. Las referencias son OID de base/head y ubicación opcional, sin
instantáneas de código ni refs de retención para hacer disponible una historia
que el clon no tiene.

La identidad usa el merge-base completo, separado de delta/`--from` y del cursor.
Un marcador heredado desde la base no convierte comentarios del PR anterior en
los del nuevo. Linaje incompatible o base incompleta exige elección explícita.
Cada inicio tiene una sesión distinta: la misma rama y el mismo rango no hacen
válido un formulario abierto en una pasada que ya se abortó.

### 17.2 Custodia y publicación del par

Preparación y resultados viven en el gitdir propio. Save/continue cambian el
custodio de un directorio exclusivo; nunca mueven dos archivos separadamente.
El owner absoluto evita que config compartida adopte archivos de otro worktree.
Si desaparecen las claves pero un manifest sigue reclamando la rama, los verbos
que la moverían o borrarían se detienen antes de tocar Git o prosa.

Se publica una generación completa y se cambia después `current`. En compare,
ese puntero también es el checkpoint: mantener otro permitiría fallar después
de conservar el par y anunciar un descarte distinto del resultado publicado.
Ausente no se reemplaza por vacío. Source, resultado y baseline se comparan por
bytes/presencia; si ambos cambiaron se conservan, sin merge automático.

La identidad conserva el merge-base completo que Start resolvió para su origen,
en el manifest de la sesión. Volver a preferir una base local atrasada después
de un fetch podía adoptar el contexto heredado del PR ya integrado; recalcularlo
con una base que avanzó también invalidaba el guard de una sesión materializada.
Aceptar deliberadamente el Shared entrante resuelve el conflicto de origen aun
cuando Finish no necesite entregar otra copia. Las regresiones y el alcance de
las pruebas están en `specs/016-comentarios-review/auditoria-flujos-2026-10-19.md`.

### 17.3 El cierre de código y la entrega pueden tener resultados distintos

Shared se entrega después de extraer código y queda staged, sin commit ni push propios.
El usuario cambió explícitamente la decisión el 2026-10-19: el banner promete
trabajo listo para commitear y una entrega fuera del índice podía omitir el feedback.
La publicación del índice toma su lock, compara la entrada original de ese path
y modifica sólo `.review/comments.md`, con los bytes preparados sin clean filters.
Un retry conserva las demás entradas y rechaza comentarios stageados concurrentemente.
Si el destino cambió, se preservan preparado y destino. El cierre registra igual
su salida de código, retorna error y permite inspeccionar/reintentar sólo prosa.
Una falla de publicación del resultado tampoco oculta la preparación ni permite
que clean la elimine antes de conservarla. La igualdad deliberada de preparado
y destino resuelve la entrega; no existe un reemplazo forzado de prosa concurrente.

El retry modifica el snapshot de undo sólo para el path entregado. Recalcularlo
desde todo el working tree absorbería código editado después del cierre y haría
que abort lo descartara sin advertir. Undo vuelve a preparado, respeta borrado y
vacío, y conserva el trabajo de editores antiguos: el manifest registra hashes
de publicación para no sobrescribir una preparación que cambió después.

Undo también revierte la publicación del resultado de ese Finish. Cada generación
de revisión registra el resultado anterior (o su ausencia) en su manifest; los
reintentos de prosa conservan ese mismo límite. Primero vuelve el texto actual a
la preparación y después se restaura el puntero anterior bajo el lock de comentarios.
Dejar publicado el resultado del cierre deshecho hacía que Cancel descartara la
preparación pero conservara una copia de todos los comentarios nuevos. La secuencia
Finish → Undo → Cancel ahora respeta el contenido previo, incluidos documentos
vacíos o ausentes, y descarta la pasada deshecha.

### 17.4 Una observación no se identifica por su número visible

El parser común cuenta límites físicos, respeta fences y comentarios HTML y
renumera sólo dígitos. Conserva BOM, EOL, EOF, cuerpos y metadata futura como
bytes. Entries/diff seleccionan ordinal más revisión: mover o editar un bloque
invalida el picker anterior aunque su número siga igual.

Los diffs históricos usan extremos separados y `:(top,literal)`: desde un cwd
profundo el path sigue siendo relativo a la raíz. Se deshabilitan fetch perezoso,
ext-diff y textconv. Un blob faltante también invalida un diff general; emitir
árboles antes de comprobar el contenido daría una receta inutilizable. La falta
de historia devuelve 5 y conserva el comentario. Un archivo actual ausente no
impide consultar los objetos originales que todavía estén disponibles.


## 18. Comentarios en los clientes

La relación de custodia viaja en comments-owner, junto con la rama que aún reclama el contexto. Un label humano o una ruta no identifica quién debe guardar un buffer. status --all enumera contextos retenidos cuando hace falta descartar otra sesión, sin cambiar el guard de captura activo. Los seis controles de documento viven fuera de las 28 acciones; sólo Add comment revela el panel cuando nace el bloque. El desarrollo local usa la CLI candidata por autorización del usuario, sin acreditar el release pendiente.

### 18.1 Alcance visible y captura estable

Cada compositor prioriza líneas seleccionadas, archivo y comentario general, en ese orden,
y permite ampliar el alcance sin perder el texto ni la selección capturada. El destino Local o
Shared sigue siendo una elección independiente y explícita por captura. Los clientes muestran
el contexto antes de abrir el compositor y lo congelan al abrirlo. En un diff se conserva el lado
original; el visor unificado traduce sus coordenadas al documento de origen y rechaza rangos
que cruzan lados incompatibles. IntelliJ conserva el último editor de código con foco cuando
el revisor entra al panel: el editor de archivos seleccionado no identifica al editor del diff.

El cursor de una revisión por commits y el checkout editable tienen extremos propios.
`comments-capture` publica los del cursor para los diffs históricos. Los editores de
diff y el panel de terminal envían ese par explícitamente al comentar el commit.
Para un archivo editable, la CLI toma los extremos del checkout, comprueba el contenido
en disco y marca cualquier edición como `unversioned`. El guard verifica ambos rangos.
Esto permite comentar un archivo agregado más adelante con el primer commit a la vista y
evita que el comentario abra una versión distinta de la que el revisor estaba editando.

En VS Code esa retención dura sólo mientras el editor siga visible: cerrar una pestaña no
descarga necesariamente su `TextDocument`, así que `isClosed` solo no alcanza. Se observan
también los cambios de editores visibles y se actualiza la copia persistida del contexto;
sin editor se vuelve a General comment y Add comment sigue disponible. El bloque comparte
el margen del contenido y la acción secundaria ocupa el ancho, como en los otros IDE.

Guardar bloquea controles, edición y cancelación hasta recibir el resultado. El éxito cierra
el compositor; el fallo conserva texto, alcance y destino. En IntelliJ se cierra por el código de
salida: doOKAction ignora el cierre mientras su acción está deshabilitada.

Las filas se muestran por presencia del documento, nunca por cantidad de entradas. La excepción
es Shared pendiente: la recuperación de una entrega sigue visible aunque falte el preparado.
Delete es un control de documento, pasa por la puerta de confirmación de cada cliente y usa una
operación de CLI con guardas dentro del lock. Solo borra preparaciones activas; los resultados y
las copias ya entregadas conservan su custodia. No se borra un path desde el cliente.

### 18.2 Compositor sin contexto duplicado

Choose a destination es un placeholder del control cerrado; el menú ofrece únicamente
Local y Shared. La selección nula sigue impidiendo guardar. El alcance ya identifica
archivo, versión y líneas: no se repite en un cuadro. La vista previa existe sólo para
texto seleccionado y se colapsa al elegir archivo o General. Selectores, vista previa
y cuerpo comparten ambos bordes, también al cambiar el ancho del formulario.

El indicador de alcance en tiempo real pertenece al grupo de Add comment dentro del
cuerpo del panel. No ocupa la cabecera de la ventana: moverlo allí lo separaba de la
acción y lo hacía difícil de encontrar. Las actualizaciones conservan el mismo control
para no perder la ubicación ni el foco del revisor.

### 17.1. Leer comentarios desde el panel y descartarlos después del cierre

El primer selector sólo mostraba número y título: dos observaciones sobre el
mismo archivo resultaban indistinguibles y el diff perdía la prosa que explicaba
su apertura. El rango ya viajaba en la receta, pero no se utilizaba al dibujar.

`entries` añade cuerpo por líneas escapadas y alcance/lado, con la misma lectura
de contornos que identifica ordinales físicos. Se revalida la revisión tras
leerlos. `status` sigue sin cuerpos ni resolución histórica. Los clientes unen
esa instantánea con una receta guardada por ordinal y revisión: lista con
fragmento y ubicación, texto completo desplazable y apertura explícita del diff.
El explorador se cierra tras abrir correctamente el diff; si falla, conserva
la selección y muestra el error para reintentar. Los visores señalan las líneas
en los objetos originales; la TUI también muestra un extracto con números y
contexto aunque el rango esté fuera de los hunks. No se traslada una ubicación
histórica al working tree actual.

El campo de entrada tiene etiqueta visible y asociada al control. El destino
Local/Shared y el alcance son preguntas independientes de la prosa.

Delete conserva su confirmación única y amplía el alcance a resultados locales
posteriores a Finish. Borra sólo el documento elegido, mantiene guards y lock,
y conserva tanto el otro documento como `.review/comments.md` ya entregado.
Un Shared eliminado con entrega pendiente se informa como `discarded`; Prepare
rechaza su ausencia en lugar de convertirla en una solicitud de borrar destino.
Una preparación pausada requiere Continue, igual que antes.

### 17.2. Un solo contexto visible y diffs dentro del editor

La lista y el detalle repetían alcance, archivo y lado; los hashes ocupaban la
primera pantalla aunque rara vez ayudaban a leer la observación. La fila ahora
combina título y ubicación sin duplicar el path cuando el título ya lo identifica.
La preview ocupa una línea y avisa con `…` cuando supera 160 caracteres; la prosa
completa sigue disponible en un área desplazable independiente. Los hashes quedan
plegados en Details. El aviso de captura sin guardar vive separado, siempre visible.
En terminal, `d` abre y cierra Details y Tab muestra la prosa completa del
comentario abierto. Enter vuelve a su diff y Esc cierra esa vista directamente,
sin regresar al explorador de comentarios.

IntelliJ abría el diff desde un DialogWrapper sin modalidad. DiffManager detecta
ese origen y puede crear otra ventana aunque el IDE prefiera pestañas. La apertura
común usa un archivo virtual de diff y solicita explícitamente una pestaña del
editor actual, manteniendo Prev/Next para cadenas de archivos. El explorador usa
componentes del IDE sin bordes de scroll y un separador de un píxel.

### Selecciones exactas con línea y columna

La preview del compositor mostraba el fragmento seleccionado, pero la captura
lo reducía a líneas inclusivas. Reabrir el comentario ampliaba una palabra a
toda la línea. Se añaden `start-column` y `end-column` opcionales a v1, en
unidades UTF-16 1-based, con fin exclusivo. Cuando están presentes, `start`
y `end` son las líneas de ambos extremos, incluso si el fin está en columna
1 de la siguiente línea. Sin columnas se conserva el significado inclusivo
anterior; no se migra ni reescribe la prosa existente.

`entries` y la receta de `diff` añaden `comment-columns`, asociado por ordinal
y lado. Los tres IDE conservan las coordenadas reales del editor y las usan
al resaltar el objeto histórico; la TUI acepta `línea:columna` en ambos campos
y señala los caracteres con carets incluso sin color. UTF-16 evita depender
de bytes UTF-8 o del ancho visual de tabuladores; la CLI valida los límites
del blob antes de crear la preparación. Cambiar a archivo/general omite las
columnas. La etiqueta Selected code describe el alcance que se guarda.


### Borrado individual desde el explorador de comentarios

Un comentario general no señala un archivo: ofrecerle Open diff abría el rango
completo y atribuía al comentario una ubicación que no tiene. Los cuatro clientes
ocultan esa acción en General y en entradas sin ubicación. El explorador permite
borrar una entrada, con confirmación, sin reescribir las otras ni renumerarlas.
La CLI extiende `comments delete` con `--entry`: usa el ordinal físico y la revisión
que el explorador leyó, nunca el número visible. El lector de contornos conserva
los bytes originales, incluidos BOM, EOL mixtos y EOF sin LF. Un cambio concurrente
rechaza el borrado; una publicación fallida conserva su candidato recuperable.
Tras borrar, el explorador recarga `entries --porcelain`, conserva el índice de
selección o el anterior al borrar la última, y permanece abierto incluso vacío.
El documento no se elimina y su entrega pendiente sigue vigente. El borrado de
una entrada retenida no cambia la copia entregada en `.review/comments.md`.

### 17.1. Compare: captura Local y conservación automática

Shared representa prosa destinada al PR y se entrega con Finish. Un compare de
revisiones arbitrarias no tiene ese destino ni Finish; crear Shared allí prometía
un resultado que no podía entregar. `init/add` rechazan Shared antes de componer
o materializar. Una función de la CLI gobierna tanto esa validación como los
registros `comments-capability` por operación y destino, incluso sin documentos.

Los cuatro clientes consumen esas capacidades: con varias opciones exigen elegir
en cada captura; con una sola ocultan el selector y envían el valor permitido,
sin recordar preferencias. Los Shared antiguos se conservan y siguen consultables.

Local en compare se conserva automáticamente antes de abortar o limpiar su sesión;
un fallo de publicación mantiene la preparación recuperable. Esto incluye las
ediciones del Markdown guardadas en un editor. Se retira Save comments de los
cuatro clientes y la matriz queda en 28 acciones. `comments save` permanece como
checkpoint opcional de la CLI para compatibilidad, sin ser necesario para retener
las notas. Las reviews normales mantienen su descarte y entrega anteriores.

### 18.4 Shared pertenece a la rama; la preparación dura hasta Finish

La decisión de custodia cambia el 2026-10-19 y se precisa el 2026-10-20: el
revisor no debe seguir leyendo una copia privada vieja después de descargar
respuestas del autor. Fuera de una review, Shared sale del `.review/comments.md`
del working tree actual. Comments se ubica entre Walkthrough y Compare en el
pie del panel principal. Si hay también una preparación guardada, el panel
muestra Shared del repositorio; Continue retoma la preparación de Save.

Start copia sólo el Shared propio del PR. La identidad y la comparación con el
merge-base completo siguen evitando adoptar comentarios de un PR ya integrado.
Un resultado Shared privado anterior no participa en la elección del documento.
Esto sustituye la reconciliación fuente/resultado de las secciones anteriores
para las reviews nuevas; los compare antiguos conservan su lectura compatible.

Finish entrega el documento completo y lo stagea, incluidas sus eliminaciones.
Después de entregar y publicar la recuperación elimina la preparación editable
de Shared. Local queda privado. Una entrega o publicación fallida conserva la
preparación y permite reintentar sin volver a extraer código. El resultado
publicado identifica Shared como perteneciente al repositorio y conserva su
revisión; el blob ya escrito por staging permite recuperarlo al deshacer desde
otra rama sin copiar el documento de esa otra rama.

Undo vuelve a la preparación actual, incluidos borrados y documentos vacíos,
y revierte la entrega. Cancel descarta la pasada completa, respetando el
documento que traía el origen. Save/Continue conserva ambas preparaciones y
el límite original de descarte. Ninguno de estos ciclos convierte Finish en
una nueva baseline para Cancel. Las baselines son snapshots de recuperación,
no otra copia editable de Shared ni una fuente para una review nueva.

### 18.5 Comments permanece visible aunque todavía no haya comentarios

Ocultar la sección vacía del panel principal impedía descubrir la funcionalidad
y confundía la ausencia de comentarios con la ausencia de una consulta. Después
de leer el estado, Comments conserva su lugar entre Walkthrough y Compare. Cada
tipo sin documento visible muestra su propia fila: Local con «No local comments.»
y Shared con «No shared comments.». Si sólo existe uno, la otra fila sigue visible.
Las filas vacías no crean documentos ni ofrecen controles sobre rutas inventadas.

La consulta pendiente no anticipa el vacío, y los diagnósticos de lectura se
muestran sin afirmar ausencia. Los documentos existentes, incluidos los vacíos,
ilegibles y Shared pendientes de entrega, conservan sus controles y su índice
físico. La captura dentro de una review mantiene su disposición actual.


### 18.6 Copiar la ubicación de los comentarios Local

Local vive fuera del árbol del repositorio y su ubicación es difícil de descubrir.
La fila del documento ofrece «Copy path» inmediatamente después de Abrir en todas
las situaciones donde aparece: review, compare y resultados conservados. Shared
no lo ofrece: su destino de entrega es `.review/comments.md`.

El control copia la ruta absoluta que la CLI reporta para el documento actual,
sin reconstruir directorios ni guardar buffers. Exige Local presente, incluso si
su prosa es ilegible; los estados ausentes no ofrecen una ruta para copiar.
Es un control de fila, no una acción de producto ni una invocación nueva de la CLI.
En los IDE confirma la copia con feedback breve; la TUI usa OSC 52 e informa que
se envió al portapapeles de la terminal, sin afirmar una aceptación que no puede
comprobar. El contrato declara el icono y la diferencia de feedback por cliente.

### 18.7 La entrega identifica bytes y la consulta elige cada documento

La auditoría del 2026-10-20 reprodujo dos fallos que la suite anterior no cubría.
Después de renombrar Shared al destino, staging lo volvía a leer: otro editor
podía reemplazarlo y Finish borraba la preparación pese a haber entregado otros
bytes. Ahora se escribe primero el blob de la preparación; su OID determina la
entrada del índice y la revisión publicada. El destino y la preparación se
comprueban bajo el lock del índice y se revalidan antes de liberar la copia
privada. Una edición posterior a staging conserva la preparación pendiente y
consultable, incluso si el resultado anterior ya se había publicado. El reintento
usa ese mismo OID para el guard de Undo, sin absorber prosa ajena del working tree.

El otro fallo era elegir por contexto completo: al mostrar Shared del repositorio,
un token coincidente ocultaba el Local de la sesión guardada o mostraba un resultado
anterior. La resolución mantiene el custodio guardado para Local y sustituye sólo
el origen de Shared por el repositorio. La consulta habitual emite un contexto,
con su estado guardado y sus permisos; `--all` conserva además la preparación
privada de Shared para la custodia de buffers. Entries y Diff usan la misma
resolución. Continue recupera ambos documentos privados sin reinterpretarlos.

Los gates están en `tests/suite`: `comments_race_test.go` (barreras FIFO antes de staging,
publicación y liberación) y `comments_repository_test.go` (Local actual,
vacío o ausente, consultas históricas, permisos y ciclo de cierre).

### 18.8 Flujos entre revisores, conversión de texto y merges pendientes

La matriz `specs/016-comentarios-review/matriz-equipos-2026-10-20.md` distingue
integración real con clones y remoto bare, pruebas de host y pruebas de interfaz.
Los nuevos flujos parten de una discusión Shared existente: cada revisor conserva
su snapshot, entrega sobre el tip revisado y la integración explícita de Git elige
qué prosa queda. Los números visibles repetidos no son identidad de entrada.
Resolver una eliminación frente a una respuesta no agrega reconciliación semántica
a la CLI: la siguiente review respeta exactamente el documento integrado.

Una reproducción con `core.autocrlf=true` reveló que Finish comparaba el blob LF
entrante con el checkout CRLF como si fuera prosa concurrente. La comparación de
baseline acepta únicamente esa conversión cuando `text`, `eol` o `core.autocrlf`
la habilitan, y `-text` la desactiva. Conserva todos los demás bytes, incluida la
presencia del salto final. Se comparan líneas sin pasar por filtros de contenido:
incluso `git diff --no-index --no-textconv` puede ejecutar filtros clean, y su
opción `--ignore-cr-at-eol` también omite cambios del salto final. Por eso ninguna
de esas opciones sirve como guard. Staging y publicación siguen ligados al blob
inmutable de la preparación, y el destino se revalida antes de sobrescribirlo.
Una barrera después de la comparación reprodujo además una ventana que adoptaba
una escritura concurrente como revisión esperada del destino. La revisión raw se
captura ahora antes de comparar y se vuelve a comprobar antes del rename. El caso
fallaba entregando y sobrescribiendo la prosa ajena; ahora conserva ambas versiones
y deja la entrega pendiente. Los documentos con NUL usan comparación estricta:
algunos awk POSIX truncan la línea y no pueden validar el sufijo binario.

El otro fallo era leer los marcadores de un merge sin resolver como Markdown
normal. La puerta de lectura del Shared del repositorio consulta las entradas
unmerged del índice: status informa revisión `unreadable`, conserva presencia
y emite el diagnóstico existente de lectura, sin conteo; Entries/Diff rechazan.
Al resolver y stagear el archivo, vuelven a leerlo. Las preparaciones privadas
no se bloquean por un conflicto de código del working tree.

Los gates están en `tests/suite/comments_team_test.go`. El caso de SIGKILL
interrumpe después de staging y antes de publicar el resultado: la preparación
y el código quedan recuperables. El lock no se roba por un PID aparentemente
muerto; la prueba verifica ese rechazo y simula su retirada explícita por un
operador antes de Undo/Finish. No promete recuperación automática ante SIGKILL.

### 18.9 Copiar una identidad no prueba continuidad de la historia

El usuario eligió exigir una elección cuando un marcador portable ya conocido
aparece en una historia incompatible, incluso con otro nombre de rama. Antes,
el filtro por nombre descartaba el manifest conocido antes de comparar ascendencia:
copiar Shared a otro PR podía recuperar automáticamente Local de la review anterior.
La identidad portable ahora participa de ese mismo guard y del selector ya presente
en los cuatro clientes. Un renombre compatible no agrega interacción; un clon nuevo
sin antecedentes privados tampoco presenta una incompatibilidad inventada.

Elegir New context desde esa ambigüedad conserva Shared del tip revisado, incluidos
prosa, ordinales y OID históricos, y cambia sólo la identidad real del preámbulo.
El lector de contornos conserva BOM, CRLF, EOF sin salto final y ejemplos con tokens
viejos en el cuerpo. Local empieza separado y el resultado anterior sigue accesible.
Elegir continuar recupera Local anterior y toma Shared de la rama, sin traer un
Shared privado viejo. El ciclo Finish/Undo/Cancel conserva esas dos fronteras.

Los gates están en `tests/suite/comments_team_test.go`.
`tests/sandbox.sh` construye además cuatro repositorios independientes bajo
`comments-team/`: dos elecciones, renombre compatible y un revisor desactualizado
frente a una entrega concurrente. El helper usa la CLI real para crear Local y deja
`LEEME.md` con el recorrido de los clientes. `sandbox-min.sh` conserva el setup vacío.

### 18.10 Elegir notas anteriores y elegir destino son preguntas distintas

La conversación posterior mostró una ambigüedad de producto: «Choose the comment
context» y «New context» no explicaban qué se elegía. Se podían interpretar como
una elección entre cargar Local o Shared, o entre Shared de la rama y una copia
privada vieja. La lógica ya mantenía ambos documentos independientes, pero eso no
alcanzaba para que quien usa el selector pudiera anticipar su resultado.

Los cuatro clientes preguntan ahora «Continue a previous review?». La opción
«Start a new review» aclara que las notas Local anteriores quedan separadas;
cada continuación dice que las recupera y conserva fecha, counts y asunto del
candidato para distinguirlo. El selector dice además que Shared viene de la rama
en ambos casos. Después, el formulario ofrece «Local (only for you)» y «Shared
(to share with the PR)»: ese destino sólo afecta al comentario nuevo.

La identidad opaca y los argv no cambian. No se agregan modales ni acciones;
se reutilizan los selectores existentes. La copy vive en `UserCopy` y sus nueve
escalares en `comments_composer` pasan por el gate compartido de los cuatro
clientes. Los seis golden de ambigüedad de la TUI muestran las consecuencias;
los demás frames quedan iguales. La guía del generador y la del sandbox ya
creado explican las dos elecciones por separado, y la referencia y los README
lo explican en ambos idiomas. Si la CLI permite sólo Local, el selector se limita
a las notas Local y no afirma que exista un destino Shared para esa comparación.

### Compare: identidad de las candidatas

Las candidatas de Start son nombres sin namespace: el origen se elige después.
Compare resuelve revisiones literalmente, así que reutilizar ese nombre hacía que
una fila remota abriera la rama local o fallara si sólo existía en el remoto.
`candidate-ref` conserva la referencia exacta sin alterar el registro anterior ni
sumar procesos. Los selectores presentan nombres legibles y envían esa ref; los
nombres de rama de review y la custodia del draft normalizan refs completas.

### Compare: extremos fijados, independientes del cursor

El destino solo no alcanza para reconocer una comparación al retomarla. La sesión
registra el OID inferior y la etiqueta original del destino junto al tip existente;
Save/Continue transfieren ambos. Status publica nombres y OID en registros aditivos,
sin ensanchar `state`, en Whole, Walk y Step. Así los cuatro paneles muestran la
misma base y el mismo destino incluso si sus refs avanzan después de abrirlos.

### Compare: roles visibles antes y después de abrir

El selector pregunta primero «What do you want to review?» y después «Compare against what?».
La segunda pregunta muestra qué se eligió para revisar, y el paso de lectura muestra ambos
extremos. Los IDE consultan las ramas al abrir Compare porque una rama recién creada puede
faltar en el estado del panel, aunque Git ya resuelva su nombre escrito. El panel mantiene los
OID originales y explica la conservación de Local sin anunciar el rechazo de Finish.
Compare queda accesible antes de configurar la base de Start porque no depende de
ella. Walkthrough sigue usando el draft del revisor antes que el del autor; Keys
conserva su requisito de entradas marcadas. Se aclara la diferencia entre snapshots
y la historia de primer padre de Step sin cambiar ninguna de las dos operaciones.

### Compare: ofertas y borradores del rango exacto

Compare consulta las mismas reglas de ofertas que Start después de resolver sus dos revisiones literales. No reutiliza las ofertas de una rama contra la base configurada: ni los archivos ni los esenciales tienen por qué coincidir. Un rango inverso sin commits propios no ofrece Step y un diff sin archivos anotables no ofrece crear un borrador.

Los borradores propios de Compare llevan `source=compare`, una identidad estable `compare/<hash de los selectores>` y los dos commits fijados en su bloque de instrucciones. Viven en el mismo almacén privado y siguen su custodia de Save/Continue/Forget, pero no sobrescriben el borrador de Start. El lector conserva el fallback anterior al borrador de la rama cuando no existe uno específico de Compare. Si ese borrador está a medio escribir, se ofrece preparar una copia independiente y se conservan sus anotaciones, sin modificar el original. Una actualización por los selectores originales detecta tanto cambios de base como de destino y conserva la prosa pertinente. La continuación desde el panel valida y abre Compare con los commits guardados, sin resolver otra vez referencias móviles.

`draft-title` aporta la etiqueta legible del par sin usarla como identidad ni reconstruir contexto en los clientes. Se extrae durante la enumeración de borradores existente, sin procesos extra por archivo. Los cuatro clientes consumen las ofertas, ofrecen el mismo circuito crear/retomar/actualizar y el botón del borrador conserva `compare --draft`.

### Compare: versión por rama y fetch aislado

El selector agrupa por nombre las ramas conocidas y pide una versión por cada extremo. La CLI enumera las opciones y conserva la entrada literal para commits y referencias exactas. La copia de seguimiento se resuelve antes de hacer fetch. Las ramas pedidas al mismo remoto viajan en una invocación con refspecs privados y un refmap vacío. Así se conserva la copia de seguimiento de la propia rama descargada. Si Git admite omitir `FETCH_HEAD`, se omite. En Git anterior, el fetch usa la vista temporal de Start y publica sólo los OID solicitados en las refs privadas de la preparación. El `FETCH_HEAD` del padre conserva su contenido o su ausencia.

Los tags van en la misma lista, después de las ramas y con la versión más nueva primero. Un tag no tiene versión local ni remota que elegir, así que se usa su ref exacta sin la segunda pregunta. Viajan en un registro propio, `compare-tag`, y no como un tipo más de `compare-source`: JetBrains y Visual Studio ya publicados muestran cualquier tipo desconocido como «Local branch» y juntarían un tag con la rama de su mismo nombre. La etiqueta `(tag)` los distingue en ese caso. No se leen los objetos: un tag roto haría fallar la lista entera, y uno que no apunta a un commit se rechaza al preparar.

La preparación fija ambos commits antes de calcular las ofertas. Su ref es privada del worktree y el token sólo se acepta para los dos selectores originales. Cancelar libera la preparación y Clean elimina las preparaciones abandonadas de más de un día. Cada rama de Compare conserva su propio par a través de Save y Continue. Abort y Clean liberan el par de la sesión retirada, incluidos los huérfanos cuando se borró la rama a mano. Los borradores conservan sus extremos hasta borrarlos y los resultados Local conservan los commits que necesitan sus rangos históricos. Los clientes conservan el flujo literal si la CLI instalada es anterior a esta opción.

Los tokens nuevos de Compare conservan además la identidad de la ascendencia
efectiva con el mismo cálculo de Start. Antes de abrirlos o crear su borrador se
comprueban los reemplazos, los grafts y el límite shallow. Reemplazar el commit
inferior después de preparar podía convertir el diff en vacío conservando los
dos OID. Las preparaciones anteriores siguen siendo legibles.

### Start: preparación del rango y destino de Finish

Start y Compare usan el checkout actual por defecto para evitar crear y
verificar otra carpeta antes de leer el primer diff o correr pruebas.
`--isolated` y `reviewworkflow.checkout=isolated` habilitan el checkout enlazado
tanto para arrancar con cambios locales como para conservar la carpeta de
desarrollo en uso. En ambos modos, Next y Previous sólo mueven el cursor de
lectura. La sesión registra su modo de apertura para que Save, Continue y
Finish puedan retomar el mismo flujo aunque cambie la configuración.

Start, Compare y Continue verifican los nombres y el contenido del checkout
enlazado después de materializar el commit fijado. La comparación con el
disco usa las rutas que Git materializa y admite la ausencia de las que marca
como `skip-worktree`. El índice sigue representando el árbol completo.
Antes de crear la rama, se comprueba que el commit seleccionado y el índice
coincidan con esa materialización. El switch ejecuta el hook de Git sobre ese
mismo árbol. Un hook exitoso puede agregar, modificar o borrar archivos y
Start y Compare siguen informando la ruta. Si el hook falla, se conserva el
trabajo que impida revertir el checkout de forma segura. Continue emite el
estado de la carpeta que restauró y su ruta en el mismo sobre porcelain.

Los repositorios independientes copian objetos originales y el límite shallow
del repositorio. Las refs de reemplazo, los grafts y un archivo shallow
personalizado pueden cambiar lo que Git ve para el mismo OID. El fetch local
copia los objetos originales. La CLI valida esas condiciones al abrir, leer
y entregar desde otra carpeta. Start, Save y Continue conservan una marca si
la review usó uno de esos ajustes, así que quitarlo después no convierte el
cambio de baseline en una corrección del revisor. Antes de preparar o
publicar la salida, se contrastan los árboles seleccionados con los importados
y se valida el OID del índice recién materializado. El resultado y las
preparaciones se conservan cuando falla una de esas comprobaciones.

El remoto de una salida independiente usa la configuración efectiva y la ruta
del checkout que inició la apertura enlazada. Para un worktree que se movió,
se consulta su registro de Git. Así el remoto local relativo sigue apuntando
al mismo lugar y se conserva la configuración de los checkouts existentes.

En Finish aislado con actualización de la rama del PR, se guarda su tip
anterior y el checkout de salida antes de mover la ref. Un reintento usa esa
misma carpeta y vuelve a comprobar su índice antes de mover la rama. Undo
restaura la ref sólo si conserva el valor previsto y libera el checkout con
HEAD separado en el tip revisado. Las ediciones staged y unstaged de la
salida se conservan; los commits nuevos sobre la rama impiden el retroceso.
Al entregar sobre la rama del PR, el repositorio recibe los objetos nuevos del
árbol staged y materializa ese OID en la salida. El índice de salida conserva
los mismos OID aunque el checkout tenga sus propias reglas de conversión.
Shared se verifica en el índice y en los archivos de esa salida. Si la entrega
cae fuera del cono sparse, se escribe ese archivo desde el índice y se
actualiza su entrada con los hooks deshabilitados, igual que al materializar
el resto del árbol de salida. Se verifica antes de publicar el checkout de la
rama. Tras publicar Local y la metadata de entrega se retira la preparación privada,
y una ref retiene el blob de Shared para Undo hasta que se acepte el cierre.
Undo restaura las preparaciones con sus guardas antes de mover la rama. El
resultado publicado sigue vigente hasta que se complete el cambio de refs.
Con refs en archivos, la rama y el HEAD de salida se actualizan en una sola
transacción Git. Con reftable, el registro de Finish conserva ambos valores
hasta que se completen las dos escrituras en el checkout de salida.

Las revisiones nuevas por commits abren el mismo árbol del PR completo que
el modo de diff completo. El commit seleccionado sólo gobierna la lectura y
los diffs del panel. Así una entrada histórica se puede leer mientras las
ediciones y las pruebas usan la única carpeta editable de la revisión.
`reviewstep=tip` marca este formato. Preview, Save, Continue y Finish toman
las ediciones de esa carpeta con el mismo mecanismo del diff completo.

En una sesión anterior con número de paso, al abrir un paso cuyo cambio ya
quedó bancado, el checkout copia el commit del banco y materializa su árbol
en el índice. La ref del paso sigue apuntando al
commit original para comparar las ediciones en Finish. Aplicar un parche sólo
al working tree perdía los gitlinks y podía cambiar bytes por la configuración
de `git apply`.

Undo en el checkout actual valida la rama de retorno y captura la prosa antes
de cambiar de rama. El cambio de publicación tiene una copia recuperable bajo
el lock del contexto. Si Git rechaza el checkout, se restaura esa publicación
sin quitar la entrega del árbol de trabajo ni del índice. Si un hook falla
después del cambio de rama, quedan disponibles el punto de Undo y la prosa.

Start ejecuta el fetch configurado en una vista temporal. Conserva el gitdir principal y los identificadores y el estado Git de todos los worktrees registrados. Así Git puede resolver refs privadas, reflogs y referencias al índice desde el mismo lugar que en el repositorio original. La vista recibe la configuración efectiva y copia el límite shallow que Git lee, incluso si lo define `GIT_SHALLOW_FILE`. Comparte los objetos y deshabilita el mantenimiento automático. Las ramas, tags, reflogs y `FETCH_HEAD` que modifica Git pertenecen a la vista. Si el fetch cambia el límite shallow, pide actualizar el clon antes de abrir una revisión sobre esos objetos. Offline sigue resolviendo en las refs del clon, sin contactar el remoto.

Git anterior a `GIT_CONFIG_GLOBAL` conserva su entorno habitual cuando los
archivos de sistema y globales producen la misma secuencia en ambos gitdirs.
Si difieren, la vista le pide a Git la secuencia efectiva completa y la carga
desde una configuración XDG temporal. Así conserva los valores intercalados,
repetidos y vacíos en el orden original. Cuando el archivo `~/.gitconfig`
también estaría activo, Git usa un `HOME` temporal con enlaces a los demás
paths existentes que el sistema permite enlazar. Cada submódulo recibe su
propia secuencia. La configuración del worktree activo mantiene también su
archivo y su ámbito propios.

Start y Compare respetan la recursión de fetch configurada en Git. Desactivarla
siempre dejaba sin descargar el commit de un submódulo que después necesitaba
el checkout recursivo. El fetch puede actualizar los datos Git del submódulo
conservando su checkout. En Start los refspecs auxiliares se agregan al config
de la vista, porque Git transmite las opciones `-c` a los submódulos y les
pedía la rama del PR en su propio remoto. Cada submódulo conserva su
configuración global efectiva mediante includes condicionados a su gitdir.
Los gitfiles de la vista apuntan a los repositorios existentes en
`modules/<nombre>` para que Git también pueda actualizar los desinicializados.
Las pruebas incluyen anidados, worktrees vinculados, nombres y paths
distintos, fallos del remoto y la prohibición de fetch de Offline.

El inventario de submódulos inicializados lee los gitlinks del índice efectivo
desde el directorio del invocador. Un gitlink también puede ser un selector de
revisión y carecer de entrada en `.gitmodules`. Los paths se transportan
codificados en octal para conservar comillas, espacios y saltos de línea en
shell POSIX. Sólo se consultan los que tienen un gitdir propio.

Las opciones internas de aislamiento se cargan en el ámbito de comando con
un include condicionado al gitdir temporal. Git propaga las opciones de
comando a los procesos recursivos. Aplicarlas sin esa condición desactivaba
también el hook del submódulo que debía poder rechazar su fetch. La prueba
contrasta ese rechazo con Git nativo y comprueba que los hooks del fetch
temporal permanezcan aislados.

Las opciones de comando del usuario se capturan después de que Git resuelve
sus includes en el gitdir original. Heredar solamente `GIT_CONFIG_PARAMETERS`
o `GIT_CONFIG_COUNT` no alcanza: un `includeIf.gitdir` que coincidía con el
repositorio deja de hacerlo en la vista y puede perder refspecs o reglas de
ascendencia, eligiendo un corte incorrecto con código 0. Tampoco se agregan
los valores resueltos encima de los heredados: eso duplica opciones
acumulativas y puede alterar su orden. Cada repositorio tiene una captura
propia que se carga una sola vez en ámbito de comando, condicionada a su
gitdir. Las opciones internas se aplican después y sólo al padre temporal.
En Git 2.23, sin `--show-scope` ni `GIT_CONFIG_GLOBAL`, se extraen las opciones
crudas por su origen y Git expande sus includes desde el repositorio original.
Las pruebas comparan los OID y el índice con un fetch nativo, además de los
valores y sus ámbitos; cubren includes anidados, entorno, valores vacíos y
sin valor, bytes especiales y la configuración efectiva dentro de un hook
del submódulo.

La CI y el release de la CLI ejecutan las pruebas de configuración y de fetch
aislado con Git 2.23.0. Forzar un camino de compatibilidad con un Git reciente
sirve para contrastar ámbitos y bytes, y el binario mínimo comprueba además
que Git resuelva la configuración y el fetch recursivo con su propio código.

Git evalúa los selectores completos después del fetch. Así un destino que acaba de aparecer puede tener precedencia sobre una rama homónima, @{upstream} puede resolver con la configuración del worktree y @{n} usa el historial de Git. La búsqueda de una base da prioridad a su nombre de rama. El mapeo de la rama remota de Start, el fetch explícito de Compare y la presencia remota de Forget comparten el mapeo de refspecs. Start puede incluir la rama elegida y una base nombrada fuera del refspec de un clon de rama única. Compare en caché conserva su revisión literal.

Las ofertas, el borrador y la apertura usan los commits fijados por la preparación. Un cutoff explícito de Start se conserva al preparar un borrador, al retomarlo y al validar su contenido. Los tokens de Start validan el selector original y la ascendencia efectiva al consumirlos, porque Git puede dar otro contenido al mismo OID cuando cambian los reemplazos, los grafts o el límite shallow. El contexto del borrador valida la rama, la base y el modo y usa el cutoff guardado por OID. Las refs de sesión conservan el rango durante Save, Continue y Undo. Las refs del último punto revisado mantienen el commit alcanzable hasta reemplazarlo o ejecutar Forget. El resultado de Finish conserva los commits que necesitan los comentarios privados, aun después de Clean.

La resolución de Start debe coincidir con la de Git desde el worktree del
usuario tras el fetch. La vista conserva el entorno de lectura de los objetos
y su ascendencia, incluidos los reemplazos y el archivo de grafts. Para
`GIT_NO_REPLACE_OBJECTS`, Git distingue una variable ausente de una variable
vacía. Si el fetch modifica los reemplazos que usa Git, Start pide hacer fetch
manualmente. La review se materializa en el repositorio real, donde esos OID
todavía apuntan a su contenido original. Las pruebas comparan con Git nativo el
OID elegido y el diff staged, y comprueban que las refs de seguimiento y
FETCH_HEAD reales se conserven.

El rango de la review activa tiene prioridad al crear o validar su borrador.
Una validación exitosa guarda ese rango con el Markdown. Desde otra rama,
`draft --build` y `start --from-draft` usan el rango guardado aunque el PR haya
vuelto a cambiar.

Start y Compare comparten la creación de la rama y la ref que fija su rango.
Una revisión guardada de `topic` puede coexistir con una activa de
`topic/next`. Ambas necesitan fijar su rango en el mismo worktree, así que
la ref usa una clave plana derivada del nombre. Se conservan la lectura y la
limpieza de las refs de sesión anteriores. Git crea la rama y fija su rango en
una transacción antes de cambiar el checkout. Así una colisión de refs falla
con HEAD, el índice y los archivos intactos. La comprobación de Save y Continue
incluye las ramas raíz `review-saved` y `review`. Reservan el destino con Git
antes de copiar las ediciones y conservan el banco y el borrador de origen
hasta entregar el destino. Save captura el árbol con un índice temporal para
que un fallo al reservar la rama no stagee las correcciones en curso.

Git puede cambiar el checkout y devolver un error cuando falla
`post-checkout`. Start, Compare y Continue vuelven al checkout original si
la rama y los archivos todavía corresponden a la apertura. El regreso omite
el hook fallido y usa un switch que protege cambios locales. Si la rama cambió
o quedó trabajo nuevo, se conserva la rama y se informa que la apertura quedó
incompleta. Continue aplica las correcciones desde el banco guardado antes de
publicar las refs activas, por lo que `Clean` conserva el original de una
reanudación abortada por un fallo de checkout.

Los snapshots de correcciones omiten archivos ignorados sin rastrear. Finish
al actualizar la rama del PR, Undo, Save y Cancel verifican los árboles que
van a materializar antes de modificar la sesión.
La comprobación incluye los choques entre archivos y directorios. Los switches
y el fast-forward piden a Git preservar los archivos ignorados también al
ejecutar el cambio. Git 2.23 puede pisarlos en un switch forzado incluso con
`--no-overwrite-ignore`, por lo que ese flag complementa el guard. El
fast-forward protege además los archivos que escribe un hook al tomar la rama
local atrasada.

Git delega el checkout recursivo a `read-tree` dentro de cada submódulo.
La comprobación busca los checkouts anidados en disco usando el inventario
de rutas del padre, incluidos los gitlinks del índice. Git puede dejar un
checkout presente después de eliminar su gitlink. El guard contrasta los
archivos ignorados con el árbol entrante y protege cambios trackeados en el
hijo si el checkout recursivo lo actualiza o lo elimina. Cuando el destino
convierte el submódulo en un directorio, compara sólo las rutas que escribe
el padre para conservar los archivos que quedan al lado. En un working tree
con `core.ignoreCase`, las protecciones y el traspaso comparten una clave que
compara mayúsculas y minúsculas con una locale UTF-8 explícita. En Windows
se consulta el nombre largo de cada prefijo que usa un alias corto de DOS,
aunque todavía falte el archivo que escribiría el destino. Las operaciones
sobre archivos y sobre el índice conservan los bytes de la ruta original.

Si el gitlink ya salió del índice, los archivos que rastrea el padre como
entradas ordinarias le pertenecen en el working tree. Esas rutas se excluyen
de las modificaciones unstaged y de los archivos ignorados o sin rastrear
del hijo, incluso al cruzar varios checkouts retenidos. Cada checkout conserva
su propio índice. Una edición staged en el hijo sigue protegida aunque el
padre también rastree esa ruta. Las entradas de directorio que Git devuelve
para un checkout embebido se comprueban con su propio inventario de archivos.

El traspaso sigue las altas y bajas de archivos ordinarios del padre. Una
ruta puede cambiar de dueño varios commits después de que el gitlink
desapareció. Para cada ruta se toma el checkout válido más cercano. Al
adquirir una ruta, el padre sólo aparta archivos del hijo cuyos bytes puede
reproducir Git a partir de su índice. La comprobación también protege
ediciones ocultas a `git diff` por `assume-unchanged`.

El archivo se renombra a un directorio privado junto al original. Moverlo
a otro sistema de archivos copiaría los bytes y desvincularía el archivo
abierto: un editor podría escribir después del movimiento y perder esos
cambios. Si cambian los bytes o el modo de ejecución durante el checkout,
la CLI conserva la copia y muestra su ruta. El directorio se ignora para que
un snapshot de la review no la agregue al índice.

Cuando el padre deja de rastrear una ruta, el hijo recupera su archivo si la
ruta quedó libre y sigue correspondiendo a la misma entrada de su índice.
`checkout-index` recrea directorios que Git poda al quitar el último archivo.
Las rutas `skip-worktree` quedan ausentes, y no se escribe a través de un
symlink ni sobre archivos dejados por un hook. Se comprueba lo que cambió
en el índice del padre incluso si un hook hace fallar el comando después
del checkout.

La captura de correcciones usa el mismo límite de propiedad en Preview,
Save, navegación, Finish y Undo. Captura los archivos que ya rastrea el
padre y excluye los nuevos de checkouts anidados, incluidos los checkouts
que `git add -A` convertiría implícitamente en gitlinks. Un gitlink que se
stagea explícitamente sigue siendo parte de la review.
Los parches internos del checkout habitual salen de un único generador con `git diff-tree` y
`--submodule=short`. Con `diff.submodule=log`, el diff de presentación puede
describir el submódulo sin emitir su cambio aplicable. Git puede aplicar
el resto del parche y devolver éxito en ese caso. Los diffs de lectura
conservan el formato configurado.
Continue aplica las correcciones contra un índice candidato y comprueba el
árbol resultante contra el snapshot antes de consumir la review guardada. Los
archivos ordinarios vuelven al working tree como ediciones unstaged. Los
gitlinks y las rutas incompatibles con su forma anterior quedan en el índice,
porque el checkout hijo puede estar ausente o en otro commit. Al capturar
ediciones, si el índice ya cambia un gitlink respecto del commit materializado,
no se vuelve a stagear el HEAD del hijo sobre esa elección.

Finish aislado resuelve los destinos relativos antes de entrar a la raíz del
working tree. Desde ahí lee la baseline de Shared del tip fijado y prepara el
índice de entrega. Así la consulta y el staging se refieren a la misma ruta
aunque se invoque Finish desde una subcarpeta.

El Finish aislado guarda cada corrección como un árbol con su commit base.
La cola conserva los objetos nuevos en packs que pueden leerse al reanudar.
Con ambos árboles completos, el merge de Git puede seguir un renombre o
dejar entradas sin resolver si el PR borró el archivo corregido. El índice
resultante de cada paso alimenta el siguiente y HEAD sigue en el tip del PR.
La cola avanza sobre una entrada con conflicto después de que Git materializa
las etapas en el índice. Reanudar recoge la resolución staged y las
correcciones posteriores capturadas antes del conflicto. Las salidas previas
con parches conservan su lector. Si un parche anterior falla sin producir
etapas, volver a abrir Finish desde la revisión reconstruye la cola.

Los repositorios independientes registran como `origin` las listas
efectivas de URLs de fetch y push del remoto elegido. Al resolver rutas
relativas se usa el checkout que abrió la revisión. El checkout nuevo
verifica con Git ambos destinos porque su configuración efectiva puede
aplicar otras reescrituras. Resume conserva los destinos de la salida
pendiente.

Cuando la revisión se abrió en el checkout actual, la salida guarda el HEAD,
el árbol del índice y el árbol de trabajo que Finish usó para exportar.
Reanudar un cierre conserva ese registro, aunque la resolución cambie el
contenido de salida. Finish fija el árbol que realmente entregó en una ref
privada del repositorio independiente antes de marcarlo completo. Esa ref
conserva el resultado aunque cambie el índice de salida. Al aceptar, Clean
toma el lock de comentarios y verifica la salida antes de soltar Undo.
Para una salida independiente comprueba la identidad de la sesión y el árbol
retenido. Si Finish publicó sobre la rama del PR, comprueba en el registro
del cierre qué worktree recibió la entrega y que siga en esa rama. Los
commits nuevos en la rama del PR se conservan. En el checkout actual, Clean
también comprueba los cambios bajo el lock del índice. El índice candidato
incluye los archivos nuevos ya exportados.
Start y Compare toman la rama o el commit inicial del mismo estado que usan
para revertir un checkout fallido. Save y Continue conservan ese destino.
Clean vuelve a la rama o al commit separado con una transición de dos árboles que comprueba
el working tree sin forzar el checkout. Si Git rechaza el cambio, Clean
revierte la transición cuando los archivos siguen coincidiendo.
La carpeta de una revisión enlazada conserva su índice y contenido al aceptar.
Ambos caminos de reanudación comparten el control de marcadores de conflicto
contra el candidato que van a entregar.

Las copias de índices conservan su marca de tiempo. Git puede omitir una
edición del mismo tamaño si la copia vuelve aparentemente más viejo el
registro de stat de un archivo modificado en el mismo tick.

El mantenimiento de ediciones y Undo identifica al dueño exacto de cada ref,
incluso si los nombres de dos ramas comparten prefijo.

Un nombre como `topic.md/next` también puede chocar con el archivo de
`topic`. En los casos que necesitan una ruta alternativa, el nombre
completo es un directorio bajo `.names` y el Markdown vive en `.draft.md`.
Git excluye los componentes que empiezan por un punto, así que esa hoja
no ocupa el nombre de otra rama. El inventario y la custodia de borradores
usan el mismo resolvedor de rutas y conservan las rutas existentes.

Finish consulta los destinos antes de tocar el índice. La rama local puede recibir las ediciones si falta o ya apunta al tip revisado. Si está atrasada, actualizarla es una elección explícita que usa un fast-forward con verificación del commit anterior. Una rama adelantada, divergente o en uso en otro worktree deja disponible el destino separado. Undo conserva el tip anterior y verifica el resultado antes de restaurarlo. El push se hace desde Git cuando el revisor decide publicar.

## 19. Portabilidad de comentarios y duración del CI

Las corridas del 3 de noviembre de 2026 mostraron fallos que una ejecución Linux
no detectaba. El `case` dentro de una sustitución de comandos necesita patrones
con paréntesis de apertura para que Bash 3.2, el `/bin/sh` de macOS, pueda leer
la biblioteca completa. El lint ahora ejecuta también `sh -n` con el shell real
de cada runner; actualizar el shell de macOS habría ocultado el problema del
usuario que conserva el shell del sistema.

En Windows, GNU awk leía el original con `getline` en modo texto y eliminaba CR.
El lector de contornos usa `BINMODE=3` para conservar entrada y salida binarias;
en los demás awk es una variable ordinaria sin efecto. Los tests de BOM, EOL
mixto y EOF siguen comprobando bytes exactos al renumerar, borrar o cambiar
solamente la identidad de una discusión.

Las fixtures configuran `core.autocrlf=false` durante el clone, antes de su
checkout. Configurarlo después dejaba archivos CRLF que la nueva política veía
como cambios locales. Los paths históricos que Win32 no puede materializar se
construyen mediante blobs, árboles y commits reales: conservan cobertura sin
depender del filesystem del host. Las consultas de test con selectores
`rama/con/barra:path` desactivan la conversión MSYS sólo para esa invocación.

Las barreras FIFO siguen siendo rendezvous acotados, sin sleeps ni pruebas
omitidas. Su presupuesto normal es de cinco segundos y el de Windows de sesenta,
porque el proceso que debe llegar puede pasar varios segundos iniciando la CLI.
Los tests de timeout explícito conservan su límite de un segundo. La limpieza de
los repositorios .NET quita el atributo read-only de los objetos Git antes de
borrarlos, para no tapar una aserción con un error de permisos.

Las escrituras de comentarios tienen el presupuesto de mutación local de
120 segundos; `status`, `entries`, `diff` y `prepare --check` conservan los
15 segundos de lectura. JetBrains y Visual Studio trataban todas como lecturas,
y VS Code omitía `delete`: con un Windows lento podían interrumpir una escritura
correcta. Los cuatro clasificadores prueban explícitamente los seis subcomandos
de escritura y los caminos de consulta, sin ampliar globalmente los límites.

La suite Windows terminó, sin quedar bloqueada, tras 5 h 48 min. CI distribuye
archivos completos en cuatro grupos por posición del glob; Linux y macOS siguen
ejecutando el conjunto entero. No cambia el pin de Bats ni se elimina cobertura.
Cada grupo imprime tiempos y la salida de los tests fallidos para que una falla
temprana no necesite otra corrida de seis horas sólo para obtener su diagnóstico.

La corrida nativa posterior expuso una dependencia del arnés que Linux ya tenía:
macOS no trae `timeout`. CI instala `coreutils` y agrega al PATH un directorio
privado con un único symlink a `gtimeout`. Agregar todo `libexec/gnubin` habría
reemplazado también `cp`, `mv` y otras utilidades BSD, escondiendo precisamente
las diferencias que este runner debe probar. Una comprobación previa ejecuta
`timeout` antes de los tests y evita gastar la suite completa en una dependencia
ausente. No cambia la CLI ni se omiten las pruebas de concurrencia.


## 20. Rendimiento de la CLI y lectura progresiva de los cuatro clientes

En Windows, una fixture de dos archivos modificados ya hacía perceptible cada
consulta. El plugin de IntelliJ encadenaba estado y comentarios antes y después
de mover el cursor; las explicaciones se volvían a pedir en ambos refrescos.
Visual Studio sumaba otro refresco al que ya hacía su MutationRunner. Los cuatro
clientes esperaban comentarios para mostrar el estado principal.

La primera reducción vive en la CLI, compartida por todos. `review_config_init`
lee las claves de rama en un proceso Git y conserva su precedencia efectiva,
las claves ausentes y los valores vacíos. El flujo NUL de Git pasa por od y awk
antes de entrar en una variable del shell: los valores se representan como
octales y se recuperan con printf, nunca con eval. Así se conservan tabs, CR,
LF, barras, Unicode y prosa que se parezca a código. No se depende del manejo
de NUL como separador de registros de cada awk.

La instantánea existe sólo dentro del comando que la pidió: status, list con
reviews, comments status de una sesión activa y la fase de lectura de next/prev.
No se carga al sourcear la biblioteca, ni se mantiene entre procesos. Las otras
mutaciones siguen consultando Git en vivo; los movimientos y la recuperación
del cursor invalidan la instantánea antes de escribir metadata.

El cargador de walk lee una vez el walkthrough normalizado y una vez el rango.
`walk_read` sigue resolviendo la precedencia entre borrador y sidecar, y
`changed_paths` sigue siendo la puerta del diff. Las instantáneas se inicializan
en el shell padre, porque lo guardado dentro de una sustitución de comandos se
pierde al salir de ese subshell. Un nuevo contexto de borrador las invalida.

En los clientes se publica primero el estado principal, con Comments en carga,
y después el reporte de comentarios. Cargando no significa «sin comentarios»:
no muestra conteos ni acciones de documentos. Los watchers conservan sus rutas
anteriores hasta recibir ese reporte completo. En VS Code, un botón de fila
manda un índice del último reporte completo que dibujó el panel. Si una lectura
disparada por Git publica su primera fase antes de que el click llegue al host,
el índice no se resuelve contra la lista vacía: el host espera el reporte de
esa lectura. Antes, el click se perdía sin aviso, y en el runner de Windows eso
hacía fallar de forma intermitente `comments-panel.spec.ts`. La TUI separa la lectura del
estado y los detalles, consulta comentarios y explicación en paralelo y rechaza
el resultado al cambiar de generación, también cuando empieza una mutación.

IntelliJ y Visual Studio hacen una lectura privada para el guard de la mutación,
sin consultar comentarios ni publicar un estado incompleto. Se conserva el
contraste de situación, rama y tip, el lock, las revisiones y el guardado selectivo
de los documentos cuando la acción los necesita. Las acciones siguen realizando
su refresco completo al terminar. En Visual Studio, StateChanged sincroniza
watchers y explicación para todos los caminos, de modo que no hace falta volver
a invocar el refresco desde ActionDispatcher después de MutationRunner.

Una explicación se inicia una sola vez por lectura; su resultado pertenece a
una generación. VS Code puede conservar la del autor con igual rama, tip y path,
pero un borrador editable requiere otra lectura en cada refresco. El reporte
principal y su complemento comparten un id local para no duplicarla cuando
terminan los comentarios. No se cachean diagnósticos de entorno ni se elimina
el chequeo de versión que permite actualizar la CLI con el IDE abierto.

No hay flags ni registros porcelain nuevos: las capacidades y los mínimos de
CLI de cada cliente permanecen iguales. La indicación Reading comments… vive
en el canónico y en los UserCopy de los cuatro clientes. Los tests de presupuesto
cuentan procesos y verifican efectos reales; no imponen tiempos de pared que
dependan de la máquina o del antivirus.

## 21. Reparto Windows por tiempos y presupuesto de CI

La corrida 41948706723 terminó con sus 23 jobs correctos. El mayor job macOS
tardó 42 min 3 s y el mayor Linux 18 min 4 s. Los cuatro grupos Windows de Bats
tardaron entre 83 min 42 s y 134 min 23 s; la integración de VS Code, 59 min 39 s.
Repartir por posición del glob conservaba cobertura pero concentraba varios
archivos de comentarios costosos en el mismo grupo.

El nuevo selector usa los tiempos de los 1.507 casos Bats y los intervalos
completos de las 18 suites de integración, con sus hooks. Asigna primero el
archivo más costoso al grupo menos cargado. No divide casos dentro de un
archivo: así conserva setup_file y los before/after de Mocha, además de los
tests que necesitan la misma fixture. Doce grupos Bats y tres de VS Code dejan
estimaciones máximas de 33,81 y 24,27 minutos, incluida la preparación estimada.
El objetivo del perfil es el 85 % de los 42,05 minutos de referencia para dejar
margen a la variación entre runners. Los archivos nuevos reciben cinco minutos
provisionales y nunca quedan fuera del reparto.

El selector se comparte entre el argv de Bats y el runner de integración. Sin
variables de partición, Mocha conserva la suite completa y sus filtros locales.
Los tests del selector verifican que cada archivo aparezca una vez, que ningún
grupo esté vacío y que la matriz publique todos los grupos previstos. El smoke
adicional de comments status se conserva en Windows una sola vez, además de su
presencia normal en la suite, y sigue igual en los otros dos sistemas.

El presupuesto final compara todos los jobs Windows completados con el mayor
job Linux/macOS de la misma corrida, no con un límite histórico fijo. Espera por
todos los jobs, excluye su propio reporte y la cola del runner, y exige resultados
exitosos antes de evaluar duración. Los reruns parciales toman el último intento
de cada nombre sin perder los jobs que ya habían pasado. Un gate exige que sus
dependencias incluyan cada job del workflow. Superar el presupuesto falla el
control después de ejecutar toda la cobertura; un timeout que cortara tests
habría confundido una cancelación con una mejora de rendimiento.

IntelliJ, Visual Studio, TUI y lint Windows ya estaban por debajo del presupuesto
y conservan su estructura. El detalle reproducible de mediciones vive en
`specs/ci/2026-11-05-reparto-windows.md`.

## 22. Presupuesto de diez minutos por job en los tres sistemas

El 6 de noviembre de 2026 Ezequiel pidió bajar cada job a aproximadamente diez
minutos. El presupuesto relativo de §21 dejaba pasar Windows con 32:45 porque
macOS todavía tardaba 59:11. Además, un archivo Bats consumía 27 minutos por sí
solo y un archivo de integración de VS Code, unos veinte: aumentar solamente
el número de grupos no podía bajar esos pisos.

El perfil pasa a `.github/ci/test-timings.json`, con mediciones propias de
Linux, macOS y Windows de la corrida 42140635158. El objetivo de planificación
es ocho minutos, incluidos sesenta segundos estimados de preparación para
Bats y noventa para VS Code; el control final exige diez minutos para todos
los jobs. La cola no cuenta y ningún test se cancela para cumplir la cifra.
Los grupos son 3/10/64 para Bats y 1/3/10 para integración, en ese orden de
sistemas. Lint, IntelliJ, Visual Studio y TUI conservan su estructura.

Sólo los once archivos Bats y los dos archivos Mocha Windows con fixtures
independientes auditadas se dividen por casos. Los demás mantienen su ciclo
completo. Bats usa filtros de nombres literales anclados, por archivo, sin
eval ni argv enormes. Mocha descubre los tests reales antes de seleccionar,
conserva su orden y usa grep sin saltear sus hooks. Los casos nuevos entran
con un costo provisional; un título duplicado o una declaración Bats que el
lector no entiende aborta, en vez de omitir cobertura silenciosamente.

El reporte final espera a todos los jobs y compara cada duración con el
presupuesto absoluto, conservando los resultados previos en reruns parciales.
La matriz tiene gates para los tres sistemas y ambos tipos de suite. El smoke
independiente de comments status corre una vez por sistema. Más grupos pueden
crear varias tandas: diez minutos por job no promete diez por corrida completa.
La metodología y la validación quedan en
`specs/ci/2026-11-06-presupuesto-diez-minutos.md`.

La primera medición nativa llevó a ajustar el runner: una preconsulta de
`bats --count` volvía a procesar cada archivo completo y agregaba decenas de
segundos por selección parcial en Windows. El guard usa ahora el plan TAP de
la misma ejecución, con salida en vivo y preservación del exit code sin
pipefail. El reparto cuenta además quince segundos por archivo parcial en
Windows, una sola vez por grupo, y favorece reutilizar su preparación. Los
64 grupos Bats y diez de VS Code dejan margen frente a los 10:33 y 10:02 que
mostró la calibración inicial; no se amplió el límite para hacerla pasar.

La auditoría física posterior encontró cuatro archivos omitidos en Linux a
pesar de un job verde: un hijo podía consumir el stdin del bucle que leía el
manifest. Cada proceso Bats recibe ahora EOF y el runner compara la cantidad
de archivos procesados con el manifest. La regresión reproduce explícitamente
un hijo que lee stdin; no alcanza con comprobar sólo planes o exit codes.

## 23. Diez minutos como objetivo, sin fallo por duración

El 6 de noviembre de 2026 Ezequiel pidió retirar el control de duración de
§22. Se elimina el job final `CI duration budget`, su implementación y sus
tests, junto con el rechazo de planes estimados por encima de ocho minutos.
Los tiempos sirven para equilibrar y observar el reparto; exceder el objetivo
no es un fallo de corrección y reintentar no mejora la capacidad disponible.

Se conservan todos los grupos, los pesos medidos y las selecciones de casos.
Los controles de cobertura, filtros, conteos TAP y aislamiento de stdin siguen
siendo obligatorios. El objetivo aproximado de diez minutos continúa guiando
la distribución, pero no genera un resultado rojo por variaciones del runner.

## 24. Cancelar corridas de CI reemplazadas

El 6 de noviembre de 2026 Ezequiel autorizó empezar a reducir la cola cancelando
corridas obsoletas automáticamente. `ci.yml` declara concurrencia al nivel del
workflow, con un grupo formado por `github.workflow` y `github.ref`, y
`cancel-in-progress: true`. Una corrida nueva reemplaza la ejecución y los
jobs pendientes de la anterior para la misma referencia. Las referencias de
PR, ramas y tags son distintas; el nombre del workflow evita interferencias
con los workflows de publicación.

No se serializan los jobs de la matriz: los 105 jobs del commit vigente
mantienen su reparto paralelo. Evitar la duplicación entre push y PR queda
para otro cambio, porque son referencias distintas y esta política conserva
sus verificaciones independientes.

## 25. Validar el contexto sin reconstruir el panel

El 6 de noviembre de 2026, al medir Next en el sandbox de IntelliJ, el verbo
costaba unos 1,45 s y cada lectura completa de estado otros 1,4 s. La validación
previa sólo comparaba situación, rama y tip. Se reemplaza esa consulta por un
testigo opaco emitido en `status --porcelain` y enviado como prefijo
`--expect-state <token>` en la misma invocación que ejecuta la operación.

La CLI calcula y compara el contexto antes de entrar al verbo. Una diferencia
devuelve código 4 sin ejecutarlo; los clientes recargan el reporte y muestran
el aviso de estado obsoleto, sin repetir una acción sobre un contexto distinto.
El testigo incluye gitdir, HEAD, rama y metadata de la review activa, incluido
el cursor y la sesión de Comments. Excluye contenido editable e índice.

Los cuatro clientes conservan el contexto del gesto durante confirmaciones y
esperas. IntelliJ y las mutaciones de Visual Studio que hacían una prelectura
completa pueden omitirla. VS Code, TUI y la navegación de Visual Studio ya
contrastaban modelos en memoria: allí el cambio agrega validación real en la
CLI, sin prometer el mismo ahorro. Sin testigo válido se conserva la ruta previa.

Fuera de una review activa se mantienen las lecturas de inventario y config.
Esta precondición optimista no es una transacción ni un lock global frente a
Git externo concurrente, y no reemplaza las guardas propias de cada verbo.
El contrato está en `contracts/review-state-guard.md`; el diagnóstico y las
mediciones, en `specs/rendimiento/2026-11-06-validacion-contexto-clientes.md`.
Devolver estado desde mutaciones y separar Comments del bloqueo quedan fuera
de este cambio.

## 26. Una navegación devuelve el estado que acaba de producir

El 7 de noviembre de 2026, la prueba manual de IntelliJ 0.5.2 siguió mostrando
una mejora leve: un Next ocupó 5,08 s, de los cuales 1,50 s eran el status
posterior y 1,38 s la consulta de Comments. La validación del contexto se
conserva por su corrección y por evitar la prelectura, pero se integra con la
lectura propia del verbo en Next/Prev para eliminar su snapshot duplicado.

`capability navigation-state` anuncia `next/prev --porcelain`. Su respuesta es
el estado principal completo, emitido por la misma función que status. El verbo
reutiliza su secuencia y actualiza el snapshot con la escritura exitosa del
cursor. Step incorpora su HEAD y bancos nuevos. La validación ocurre antes de
recuperar un cursor o escribir. Una falla de lectura o escritura no emite una
respuesta exitosa. En los extremos se devuelve un aviso tipado, sin reenviar
el comando siguiente como texto del panel.

Los cuatro clientes consumen ese reporte, sin inventar el cursor resultante ni
repetir status. La capacidad es independiente de `guard`: una CLI anterior que
sólo valida sigue funcionando con su refresco habitual. Una respuesta inválida
también conserva ese fallback; un rechazo de contexto no reintenta la acción.
Los otros verbos mantienen su validación genérica y las lecturas que requieren.

Las acciones liberan su lock después del estado principal. Comments y el porqué
se completan aparte, con rechazo de respuestas antiguas y conservación de la
vigilancia mientras están pendientes. IntelliJ liga la finalización del porqué
a un ticket con comparación atómica y filtra publicaciones obsoletas en el EDT;
comparar un contador y escribir después dejaba una ventana entre ambas cosas.
Visual Studio retira además su refresco duplicado de navegación.

Se corrige también la regresión de la fase anterior en el parser POSIX de Bash
3.2: un patrón `case` dentro de una sustitución de comandos no se interpretaba
en macOS. La comparación de prefijo evita ese patrón y se prueba con Bash 3.2.

La aceptación combina equivalencia del reporte, efectos reales sobre Git,
compatibilidad y respuestas secundarias obsoletas. El benchmark Windows mide
llamadas de CLI; el clic real de IntelliJ requiere la prueba del ZIP nuevo y su
log de duración del lock. El segundo corte queda local para esa prueba, sin
commit ni push por pedido del usuario.

## 27. Reutilizar la prosa y consultar custodia sólo cuando hay buffers que guardar

El 7 de noviembre de 2026 Ezequiel confirmó una mejora clara con IntelliJ 0.5.3.
El log de tres Prev muestra locks de 1,74–1,79 s; Comments y el porqué terminan
después. La siguiente mejora elimina trabajo repetido sin cambiar el modelo
de autoridad ni introducir un caché global.

La respuesta de navegación walk incluye opcionalmente el porqué de la entrada
actual. El mismo scanner que reúne las banderas de las entradas extrae esa
prosa del documento ya cargado; `status --why` comparte ese scanner. Se conserva
el texto con un encuadre por líneas y escapes explícitos. Los cuatro clientes
usan el bloque válido inmediatamente; si falta o es inválido, consultan sólo
el porqué por la ruta anterior. No vuelven a pedir el estado principal por una
extensión opcional defectuosa ni publican ausencia a partir de un fallo.

Antes de guardar o cerrar, los IDE preguntan primero a su propio gestor de
documentos si existe algún buffer sin guardar. Sólo un `false` confirmado
omite la consulta de inventario de Comments, porque no hay nada que volcar.
Un buffer sucio de cualquier tipo, una respuesta desconocida o una excepción
mantienen la consulta de custodia y el guardado dirigido a los documentos de
la sesión. No se usa la lista de documentos del panel como prueba de limpieza:
podría estar pendiente o corresponder a una generación anterior. La CLI sigue
validando la revisión, la custodia y los documentos en cada operación.

La optimización afecta a los tres IDE; la respuesta de prosa también a la TUI.
Las consultas duplicadas de arranque y el perfil de procesos restantes quedan
para otra medición. El tercer corte se entrega local para probar, sin commit,
push, instalación automática ni cambios sobre el IDE abierto.

La integración detectó además una carrera de refresco en VS Code: el borrado
del borrador terminaba en disco, pero un watcher podía invalidar la lectura
principal de la mutación antes de su publicación. La acción regresaba con la
fila anterior todavía visible. Los refrescos de fondo, incluidos sus reruns
coalescidos, esperan ahora esa publicación. La barrera termina con el estado
principal y no espera Comments. Dos pruebas controlan el orden de respuestas
sin depender de tiempos de proceso; la primera falla con el código anterior.

## 28. Coordinar los watchers y agrupar metadata al guardar o cancelar

La prueba real de IntelliJ 0.5.4 encontró un refresco del watcher durante Save:
version, status, why y Comments competían con el verbo y luego se repetía la
lectura principal del cierre. Los tres IDE conservan ahora las señales mientras
el lock de mutación está ocupado. La lectura principal posterior consume las
anteriores a su inicio; una señal posterior solicita otra lectura al liberar
el lock. Si la operación falla antes de esa lectura, las señales siguen
pendientes. El trabajo observado se serializa, sin esperar Comments para
liberar la mutación. La TUI ya tiene coordinación de señales con su lock y
conserva esa política.

Save y Cancel leen las claves de rama por lotes, incluidos los metadatos que
Save copia a la rama pausada. El dispatcher entrega el contexto esperado al
verbo, que lo comprueba con su propia lectura antes de escribir, como Next y
Prev. No se agrega un proceso de validación ni se omite la validación. Las
escrituras siguen siendo comandos de Git.

La custodia necesita información fresca: cada preflight vuelve a resolver el
gitdir y cargar config, antes y después del lock y antes de transferir o
descartar los documentos. Cachear el gitdir entre esas fases podría ocultar un
cambio de enrutamiento de `.git`; no se hace. Una snapshot fallida aborta y un
propietario o destino concurrente sigue impidiendo el cierre. La optimización
reduce consultas por clave dentro de una fase; no pretende convertir todo el
verbo en una transacción de config.

Después de revisar las mediciones, Ezequiel autorizó commitear estos cortes
en main. La autorización no incluye push ni publicación. El próximo perfil
se concentra en el costo interno de Save y en su refresco posterior; las
muestras únicas del IDE todavía no demuestran una mejora de latencia total.

## 29. Transferir custodia con su propia guarda de publicación

El perfil de Save 0.10.5 mostró 3,62–3,66 s dentro de la transferencia de
custodia, sobre 8,71–8,80 s totales. El candidato de manifest pasaba por la
puerta de documentos, que reconstruía dos veces el estado completo de Comments
y creaba otra copia temporal. Esa lectura no era la comprobación específica
de origen y destino que requiere una transferencia de custodia.

Save y Continue preparan ahora un único candidato hermano del manifest y
fijan la identidad de su sesión. Antes del rename releen custodia de ambos
extremos, rechazan una sesión diferente y comparan la revisión de los bytes.
Se conserva el lock y se agrega un preflight en el límite de publicación. El
manifest y la prosa originales no se pierden si cambia la custodia, se edita
el manifest o falla el rename; el candidato queda recuperable.

Desde la auditoría del 10 de noviembre, la transferencia ocurre antes de crear
la rama destino, tocar el índice o mover las ediciones bancadas. Si falla,
se retiran las claves de destino escritas por el intento. Si la transferencia
terminó pero la operación de Git se interrumpe antes de completar el destino,
se restaura la custodia original mientras el manifest siga siendo el publicado
por ese intento.

La prueba dirigida mostró que, con el código anterior, cambiar el propietario,
el destino o la sesión mientras se escribía el candidato podía completar Save.
La relectura específica evita ese resultado sin reconstruir captura o historia.
`comments_replace` conserva la lectura completa para los documentos que sí la
necesitan. La optimización vive en la CLI común y no requiere versiones nuevas
de los clientes.

## 30. Save ofrece estado final sólo por opción explícita

Ezequiel descartó justificar una migración general de lenguaje con una mejora
no demostrada. Se conserva POSIX y se empieza por el diseño de la lectura:
`save --porcelain`, negociado con una capacidad independiente en status.
Next/Prev ya usan esa forma. El uso humano no paga un reporte que no pidió.

La implementación comparte los emisores de list/config con los verbos públicos,
los aísla en subshells para no contaminar la mutación y carga metadata nueva
al terminar Save. Se libera el lock de Comments antes de informar. El cliente
consume los registros de CLI y conserva generación/Comments asíncronos; no
infiere el estado final a partir del botón ni mantiene otra fuente de verdad.

El sobre lleva inicio, status y final. Un informe incompleto vuelve al refresco
normal sin repetir Save. Un fallo posterior de lectura no transforma un Save
completado en error de mutación. Se conserva compatibilidad con CLI anteriores
sin elevar el mínimo: la opción sólo se envía cuando se anunció la capacidad.
La verificación y las mediciones viven en
`specs/rendimiento/2026-11-08-respuesta-save.md`.

Save comprueba la rama de regreso con `git worktree list --porcelain` antes de
transferir la custodia, cambiar el índice o archivar el borrador. Git no permite
volver a una rama que está activa en otro worktree; si lo descubre en el
`switch` final, quedan dos refs y Save y Continue se bloquean entre sí. El
diagnóstico ahora permite liberar la rama y reintentar con la review intacta.

## 31. Consultar custodia y rutas antes de guardar buffers

El inventario de Comments resolvía captura, historia, revisiones y conteos para
obtener sólo dos rutas de edición antes de Save. Se agrega la consulta acotada
`comments paths --porcelain`, negociada con comments-paths en status. Sus rutas
salen del mismo preflight de custodia; el guard de la review mostrada impide
que un informe de otra sesión autorice el guardado de buffers. No cambia el
contrato de status ni convierte el inventario pendiente/fallido en ausencia.

Se conserva el inventario completo para recuperación, limpieza y legacy. Sólo
un sobre legacy explícito vuelve al flujo anterior; errores o sobres inválidos
bloquean el cierre sin guardar buffers. La TUI no tiene documentos del editor,
pero también recibe el ahorro de la lectura conjunta del manifest dentro de los
preflights compartidos. Se conservan relecturas frescas en cada fase, locks y
guardas existentes. Método, pruebas y mediciones en
`specs/rendimiento/2026-11-08-rutas-custodia.md`.

## 32. Leer campos de metadata sin crear otra shell por valor

El perfil de escalabilidad mostró un piso alto incluso con un PR pequeño.
Aunque config ya se consultaba en bloque por fase, cada extracción volvía a
crear una sustitución de comandos para decodificar un campo. En Windows esa
coordinación tiene un costo apreciable sin hacer trabajo sobre los archivos.

El mismo cargador produce ahora una vista de valores comunes para consumirlos
en la shell del llamador. La vista canónica octal permanece byte por byte igual:
los guards existentes conservan su significado y compatibilidad. Controles y
backslashes siguen pasando por el decodificador anterior, con su semántica de
saltos finales. No se evalúa metadata como shell; ausente y vacío se distinguen.
Una escritura de cursor exitosa invalida la vista rápida para evitar leer el
valor anterior. Una recarga fallida invalida ambas vistas.

Save, los preflights compartidos de custodia y el listado porcelain usan el
lector. Cada límite de custodia vuelve a consultar Git y resolver el gitdir,
igual que antes; el ahorro es dentro de cada fase, sin caché entre operaciones.
No se agrupan todavía las escrituras de config ni se modifica el checkout.
El corte beneficia a todos los clientes mediante la CLI, sin cambiar su contrato
ni requerir otra versión del plugin. Método, límites y resultados en
`specs/rendimiento/2026-11-08-lectura-metadata.md`.

La captura de comentarios reutiliza el lector para `comments add` e `init`.
Cada control vuelve a leer las claves de rama en bloque. Los controles después
del lock y antes de publicar el candidato vuelven a resolver el estado y a
comprobar la revisión del documento, de modo que una edición o un movimiento de
cursor concurrentes siguen deteniendo la escritura.
Si `add` conserva la sesión y el mismo lock, reutiliza la lectura hecha bajo
ese lock al preparar el candidato. Cuando materializa una sesión o cambia de
lock, vuelve a leer el estado antes de preparar el candidato. La validación
final se hace en ambos casos. La publicación usa el mismo archivo temporal
que `add` armó y validó junto al destino.

Cada lectura de una sesión obtiene dueño, contexto, custodio, sesión y, cuando
corresponde, la base fijada en una sola pasada del manifest. La TUI y los
editores que pueden comprobar que están limpios envían el guard del formulario.
Para ese envío, el contexto configurado de una sesión confirmada permite
localizar el lock antes de leer el estado completo. Bajo el lock, la CLI
comprueba el custodio y el guard del formulario y captura la revisión actual.
Si puede haber un búfer sin guardar, el editor consulta las rutas vigentes y
guarda sólo el documento elegido.
Si escribió el Markdown, consulta la nueva revisión antes de enviarla a la CLI.

`comments add --porcelain` puede devolver el informe desde la validación que
precedió la escritura. El sobre incluye el guard anterior y el posterior, porque
el primer comentario puede materializar la custodia y cambiarlo. La CLI omite
el sobre si cambió otra clave de la review. Cada cliente aplica el informe sólo
sobre la misma lectura que originó el envío. Una respuesta ausente, incompleta
u obsoleta vuelve al refresco completo sin repetir la escritura.
El informe obtiene recuento y diagnósticos en una pasada por documento, sin
armar los registros de prosa y ubicación de `comments entries`.

Para abrir el formulario, la TUI ya usa el informe publicado en el panel.
Los IDE lo reutilizan si la generación y el repositorio siguen vigentes y
el informe está completo. Si todavía carga, falló o hay una elección ambigua
de contexto, consultan la CLI. El guard del informe sigue siendo obligatorio
al enviar.

## 33. La CLI es un binario en Go

Desde la 0.12 la CLI es el módulo `cli/`. Los verbos en shell se borraron, sin
respaldo. Las secciones anteriores que nombran funciones de
`git-review-lib.sh` o `awk` cuentan decisiones que siguen vigentes; el nombre es
el de la implementación de ese momento.

**Por qué se dejó el shell.** La sección 30 pedía una mejora demostrada antes de
cambiar de lenguaje. El límite era crear procesos: en Windows cada uno cuesta
decenas de milisegundos, y después de agrupar las lecturas lo que quedaba era
el propio shell con sus `awk` y `sed`. En Go sólo se lanza Git.

**Por qué no convive con el shell.** Durante el port, un caso no cubierto volvía
al script. Eso obligaba a que los dos coincidieran byte por byte y a que cada
verbo pudiera rendirse antes de escribir. Mantenerlo era mantener dos CLI.

**Qué se sacó en lugar de portarlo.**

- El verbo `workspace` y `--workspace` en Start y Compare. `--isolated` cubre el
  mismo caso con comentarios, walkthrough y clientes; el repositorio
  independiente sólo sigue como salida de Finish.
- Las sesiones por commits de la 0.10, que materializaban un commit por vez. Se
  listan y se descartan. Repetir sus ediciones sobre el tip era lo único que
  podía dejar un Finish en conflicto.
- La cola de correcciones de `finish --workspace`. La salida arranca en el tip
  revisado, así que el árbol final se conoce antes de crearla: código y Shared
  viajan juntos y no hay nada que fusionar. Si no se completa, se borra.

**Señales.** El shell se apoyaba en `trap`. En Go, un Ctrl+C espera a que termine
el Git en curso y se atiende en el siguiente punto seguro: deshace lo registrado
con `armUndo` o, dentro de `shield`, completa lo poco que falta. En Windows no se
puede atender `TerminateProcess`; para eso están los registros de Undo.

**La vista del fetch** copia la configuración efectiva. Con Git 2.32 o posterior
se arma un archivo por ámbito. Antes de esa versión Git lee siempre los archivos
globales del usuario, donde una condición `gitdir:` no se cumple para la vista;
los valores que se pierden se agregan después de los globales. Si no hay forma
de conservar el orden de una clave, Start lo dice en lugar de traer con otra
configuración.

**Inyección de fallas.** Las pruebas reemplazaban `mv`, `cp` o `mktemp` en el
PATH, y un binario no los llama. Ahora hay puntos explícitos que sólo existen
con `-tags testhooks`. El binario publicado no los contiene.

**Comparación con el shell.** Durante el port se compararon los dos caso por
caso, pero `finish`, `clean`, los borradores y la apertura se reescribieron
después, y los tests heredados siguieron en verde con tres regresiones: `next` y
`prev` respondían 2 en lugar de 4 ante un token viejo, y `start --isolated` había
dejado de dar dos avisos. Aparecieron al correr secuencias al azar con las dos
CLI, que es lo que hace `tests/differential/`. No está en CI porque una
diferencia también puede ser un cambio deliberado, y eso lo decide una persona.

**Distribución.** Un archivo por plataforma, compilado una sola vez y probado en
los tres sistemas antes de publicarse. npm lleva todos los binarios y un lanzador
en `sh`: sin dependencias opcionales ni descargas al instalar. No hay firma paga;
se publican SHA-256 y attestation, así que Windows puede mostrar el aviso de
SmartScreen. `bin/` es salida de compilación.

## 34. Repartir CI para terminar antes, no para tener jobs cortos

El 20 de diciembre de 2026 Ezequiel pidió que CI termine lo antes posible y retiró
el objetivo de diez minutos por job de §22 y §23. CI sigue corriendo también en los
tags, por decisión suya.

La corrida tenía 111 jobs y la cuenta ejecuta veinte a la vez, cinco de ellos
macOS. El resto esperaba, y los tags de un mismo release competían entre sí. La
CLI en Go había bajado los tests Bats de Windows de 551 a 258 minutos de máquina,
pero el reparto seguía siendo el del shell: casi una hora se iba en preparar 64
runners, y cortar archivos caso por caso obligaba a Bats a releerlos enteros.
`walk.bats`, en 19 partes, tardaba 691 s para 202 s de tests.

Tres cambios:

- **Varios archivos a la vez en cada job.** Los runners tienen tres o cuatro
  núcleos y se usaba uno. `bats --jobs` necesita GNU parallel, que Windows no
  trae; `xargs -P` está en los tres sistemas. El orden es del más largo al más
  corto, para que ninguno largo quede solo al final.
- **Bloques en lugar de casos sueltos.** Un archivo largo se corta en pocas
  partes de unos cuatro minutos (`blockMilliseconds`), cada una en su proceso.
- **Menos jobs.** Las cantidades salen de simular la cola completa con los
  tiempos medidos, no de un máximo por job.

El `verify` de `release.yml` usa el mismo runner con la suite entera en un solo
grupo: todo lo que publica espera a ese job.

La espera de las barreras de concurrencia sube de 5 a 20 segundos fuera de
Windows: sólo la alcanza un bloqueo real, y con todos los núcleos ocupados cinco
quedaban justos.

Se descartó por ahora pasar la suite a Go. En Windows un caso traducido tal cual
tarda parecido, porque lo caro son los procesos `git` que arman el repositorio de
cada test. Además, la suite es la que comprueba que la CLI en Go conserva el
comportamiento de la anterior.

## 35. Los instaladores web salen con el release

El binario que baja `web-install` siempre salió de un release, pero el script se
servía desde `main`. Como los cambios se pushean directo a `main`, un error en el
instalador llegaba a todos sin esperar a CI, y un script adelantado al último
release podía pedir archivos que ese release no tiene.

`release.yml` adjunta `web-install.sh`, `web-install.ps1`, `web-uninstall.sh` y
`web-uninstall.ps1` del commit etiquetado. La URL es
`https://github.com/EzeVillo/git-review-workflow/releases/latest/download/web-install.sh`,
y depende de lo mismo que el instalador: que sólo la CLI ocupe `latest` (§13).

- **No entran en `SHA256SUMS`.** Esa lista cubre exactamente los siete archivos
  con binarios, y de ella salen los checksums de Homebrew. La attestation sí
  cubre los scripts.
- **Arreglar un instalador pide un release de la CLI.** Es el costo aceptado: un
  arreglo en `main` ya no le llega a quien usa la URL del release.
- **Las URLs de `main` siguen andando** para quien ya las tenga anotadas. La
  documentación y los mensajes de la CLI y de los scripts usan la URL nueva
  desde que salió la 0.13.0, el primer release que los incluye; antes darían 404.

## 36. Las imágenes de un comentario viven junto a su documento

Ezequiel lo pidió (2026-12-20) pensando en que un agente pueda dejar pruebas
—una captura del test pasando, de la pantalla rota— y en que una persona pueda
pegar la suya desde cualquier cliente. Shared puede llevar binarios a la rama
del PR: es una decisión suya, tomada a sabiendas.

- **Junto al documento, no en un almacén aparte.** Cada imagen va en
  `assets/<sha256>.<ext>` al lado del `.md` que la muestra, y el Markdown la
  nombra con esa ruta relativa. Así la vista previa de cualquier editor la
  encuentra, en la sesión y en el `.review/comments.md` entregado, con el mismo
  formato en los dos lados: `finish` no reescribe referencias.
- **El nombre es el hash.** Un archivo nunca cambia de contenido, escribirlo
  dos veces escribe lo mismo y dos documentos pueden compartir una imagen sin
  ponerse de acuerdo. Por eso las imágenes no suman casos de carrera a la
  custodia: quien copia un documento copia las imágenes que nombra (crear la
  sesión, publicar un resultado, deshacer un finish), y una que falta sólo se
  ve como faltante; la prosa es lo que no se puede perder.
- **Se descartó guardarlas como objetos de git** referenciados por hash: la
  vista previa de un editor no sabe abrirlos, y habría hecho falta un ref para
  que el gc no se los llevara.
- **La CLI es la única que escribe.** Los clientes validan lo mismo que ella
  (formato por firma, 5 MiB) para avisar antes, pero le pasan rutas con
  `--attach`; una imagen pegada se escribe antes en una carpeta temporal del
  formulario. SVG queda afuera porque puede llevar scripts y se mostraría en un
  webview.
- **La terminal adjunta por ruta.** No recibe imágenes pegadas, y leer el
  portapapeles del sistema cambia en cada uno; soltar un archivo en la terminal
  escribe su ruta, que alcanza.
- **Los clientes la ofrecen sólo si la CLI la anuncia** (`comments-add-attach 1`
  en `comments status --porcelain`), igual que `comments-add-reply`.
- **Pegar se prueba en el IDE, no en el formulario.** JetBrains 0.7.0 salió sin
  ofrecer imágenes porque su parser descartaba el registro nuevo y el test armaba
  el reporte a mano: la capacidad se prueba desde el texto porcelain. Además, con
  un portapapeles sin texto IntelliJ se queda con Ctrl+V y WPF da Paste por
  deshabilitado, así que la imagen no llegaba al cuadro en ninguno de los dos.
  Cada uno habilita el pegado sólo para lo que el formulario acepta; el texto
  sigue por el camino del editor.

## 37. Un walkthrough guía sólo lo que explica

Un PR que tocaba 300 archivos ofrecía Walk como recomendado porque el árbol traía
un `.review/walkthrough.md` con un par de entradas, y como había walk no ofrecía
escribir un orden propio. `--keys` era peor: mostraba esas keys y escondía los
otros 298 archivos. Había dos causas distintas, y cada una tiene su chequeo.

- **Procedencia: el walkthrough tiene que ser de este rango.** El archivo viaja
  con el merge del PR que lo escribió, así que la rama siguiente lo hereda de la
  base. Si es el mismo blob en el merge-base con la base (en `compare`, en `<a>`),
  este PR no lo escribió: `start`, `compare` y las ofertas lo tratan como
  ausente y lo dicen en una nota. Se compara contra donde empieza el PR y no
  contra el límite inferior, porque con `--delta` o `--from` un walkthrough
  escrito en la primera ronda sigue siendo del PR. Es el mismo criterio que
  `walkthrough init` usa para reemplazar uno que vino de un PR mergeado.
- **Se descartó atar el walkthrough al nombre de la rama.** Un nombre grabado en
  el archivo se rompe con renombres, forks y copias local/remota, y obligaba a
  cambiar el formato. El rango no tiene esos problemas.
- **Cobertura: el walkthrough tiene que explicar casi todo el rango.** Se
  recomienda cuando tiene entrada para al menos cuatro de cada cinco archivos
  fuera de `.review/` (los mismos que lista un borrador). Por debajo sigue
  disponible, porque la cola `(uncovered)` evita perder archivos, pero se ofrece
  `draft` a su lado y `start` lo dice al entrar. La oferta `walk` lleva la cuenta
  como dos campos al final, y el valor `recommended`/`available` no cambió: un
  cliente que no los lee igual deja de ver un walk recomendado que no lo merece.
- **`--keys` no esconde lo que nadie juzgó.** Una entrada sin `> key` es una
  decisión del autor; un archivo sin entrada no lo es. Por eso keys lee las keys
  y después todos los archivos sin entrada fuera de `.review/`. Con un
  walkthrough completo la cola queda vacía y keys es lo que era. Se descartó
  rechazar `--keys` con cobertura baja: el revisor pidió un primer pase enfocado,
  y la cola es justamente lo que necesita saber.

## 38. Un release exige el CI de main en verde

Ezequiel lo aprobó el 22 de diciembre de 2026. Un tag disparaba dos workflows
separados, CI y el release, y ninguno miraba al otro: el release corría sólo sus
propias pruebas, en un sistema, y publicaba aunque CI estuviera en rojo o sin
terminar. Una versión subida a una tienda no se reemplaza.

- **Los seis workflows de release llaman primero a `require-main-ci.yml`**, que
  busca la corrida de `ci.yml` en `main` para el commit etiquetado. Si no
  existe, no terminó o no dio `success`, no se publica nada. Se exige la corrida
  completa, no sólo los jobs del cliente que sale.
- **No espera.** La cola de macOS puede tardar horas, y un job esperando ocupa
  otra máquina. Se relanza el release cuando CI termina.
- **CI deja de correr en los tags.** Repetía las mismas pruebas sobre el mismo
  commit, y dejaba tags en rojo cuando GitHub no asignaba una máquina.
- **El commit y su tag ya no se pushean juntos.** Es el costo aceptado, igual
  que relanzar los jobs de macOS que se quedaron sin máquina antes de publicar.

## 39. La rama del PR que crea Finish sigue a la remota

Si alguien pusheaba durante la review y la rama del PR no existía en local, Finish
la creaba en el commit revisado y sin upstream. Quedaba atrasada sin que nada lo
dijera: `git status` no lo mostraba y `git pull` fallaba.

- **Se configura el upstream sólo al crearla** y sólo si ya existe la ref de
  seguimiento. Una rama que ya existía conserva el suyo. Un upstream sin ref
  haría que Git lo anuncie como borrado.
- **El aviso de commits sin revisar usa el último fetch.** Finish no toca la red.
- **La rama no avanza sola al commit nuevo:** las correcciones se hicieron sobre
  el commit revisado, y traer el resto es decisión del usuario.

### 39.1 Los destinos de Finish dicen para qué sirven

- **La rama del PR es un solo destino.** Antes tenía tres nombres (*Onto*, *Create*
  y *Update*) según el estado de la rama local, y parecía que faltaba una opción.
  Ahora cambia sólo la explicación.
- **Se ofrece aunque la rama no exista en local**, porque quien puede pushear al PR
  de otro la necesita. La explicación dice que sólo sirve para eso.
- **Después de *A new checkout* se avisa que la carpeta sigue en la review.** El PR
  entero está staged ahí, y un cambio de rama hecho con Git o con el IDE se lo
  lleva como si fuera trabajo propio. La herramienta no puede impedirlo.

## 40. Un archivo del review se busca por su ruta

Ezequiel lo aprobó el 28 de diciembre de 2026. En un PR grande, encontrar un
archivo en la lista del panel era recorrerla entera.

- **El filtro está donde está la lista:** en whole y en step, y por lo tanto
  también en un compare. Busca en cualquier parte de la ruta, no en el contenido.
  No aparece con un solo archivo.
- **Lo escrito es del panel, no de la review.** Abrir un archivo redibuja el panel
  entero, así que el texto y el foco sobreviven al redibujado. Se borran al
  cambiar de review o de commit, porque la lista ya es otra.
- **Un walk no lista sus archivos y sigue sin hacerlo.** Tiene una lupa junto a
  prev y next que abre el selector de la secuencia. Una lista entera al lado de la
  entrada competiría con el orden que propuso el autor.
- **Elegir abre el diff y no mueve el cursor.** Antes *Go to Entry* abría el
  archivo, distinto de lo que hace una fila de la lista. La CLI no tiene un verbo
  para saltar a una posición, y buscar un archivo no es haber leído los anteriores.
- **En la terminal es la tecla `/`** y un selector, porque ahí las filas son texto.

## 41. En Windows, un archivo de comentarios en uso se reintenta

El 29 de diciembre de 2026, la CI falló en Windows al guardar el primer comentario
de una review, con `could not prepare the comments session`. Windows no deja borrar
ni reemplazar un archivo que otro proceso tiene abierto, ni renombrar una carpeta
con un archivo abierto adentro. Alcanza con que el panel esté leyendo los
comentarios, o con que un antivirus revise el archivo recién creado.

- **Se reintenta durante dos segundos**, como hace Git en Windows, porque el bloqueo
  dura un instante. Pasado ese tiempo, el error es el de siempre. Un permiso que
  falta da el mismo código que una carpeta en uso, así que también espera.
- **Vale para los renames y borrados del almacén de comentarios** (`cli/busy.go`),
  incluido el lock: si quedaba sin borrar, la review no se podía ni abortar.
- **La sesión provisional que no se pudo borrar no hace fallar el comentario.** La
  sesión nueva ya está en vigor y la anterior no tiene comentarios.
- **La prueba retiene el archivo de verdad** (`tests/suite/comments_held_windows_test.go`) y
  corre sólo en Windows.

## 42. macOS corre en una sola máquina

El 29 de diciembre de 2026 Ezequiel pidió juntar todo lo de macOS en un job. La
cuenta tiene cinco máquinas macOS a la vez y GitHub muchas veces no entrega
ninguna: ese día Windows terminaba en unos doce minutos y la corrida completa
tardaba entre 38 y 93, contando los jobs que hubo que relanzar.

- **Un job, `macos`, hace lo mismo que antes hacían nueve**, uno después del otro:
  unos 30 minutos de trabajo, con una sola espera y una sola preparación.
- **Cada paso corre aunque falle uno anterior.** Relanzar repite todo, así que una
  corrida tiene que mostrar todas las fallas.
- **Bats va último**: necesita el binario con las fallas inyectables.
- **Se puede deshacer.** Si vuelve a haber máquinas de sobra, alcanza con revertir
  el commit que agregó el job. El release de la TUI ya usaba una sola y no cambió.

## 43. La suite de la CLI pasa de Bats a Go

El 29 de diciembre de 2026 Ezequiel pidió migrar los tests de Bats a Go por partes.
En Windows un caso de comentarios tardaba unos 9,6 segundos en Bats y 1,5 en Go.
Casi todo ese tiempo son los procesos que crea el propio test, no la CLI. Cambia lo
que decía §34, que había descartado reescribirlos.

- **Se prueba lo mismo: el binario real contra repositorios reales** (`tests/suite`).
  No se llama a las funciones de `cli/`.
- **Cada repositorio de partida se arma una vez y se copia** para cada test. Los tests
  corren en paralelo, cada uno con su `HOME`.
- **Las comparaciones del estado leen los archivos directamente.** En Bats lanzaban un
  `git hash-object` por archivo.
- **Los tests migrados conservan su nombre.** Antes de borrar los `.bats` se rompió la
  CLI a propósito en miles de lugares, uno por vez, y se comparó qué tests fallaban en
  cada suite: lo que sólo notaba Bats se agregó en Go. La herramienta (`tests/mutants`)
  se borró con ellos y queda en el historial.
- **El arnés también se prueba.** `harness_test.go` le da a cada comprobación algo mal
  y exige que falle: una que nunca falla hace pasar a todos los tests que la usan.
- **Ningún falso positivo ni assert flojo.** Ezequiel lo puso como regla total. Un
  assert que alcanza con que aparezca una palabra pasa aunque el resto esté mal, y
  hubo varios así en Bats. Un fallo se comprueba con su código de salida, su mensaje
  y que nada haya cambiado; un estado, entero.
- **Además, cada test compara todo lo que hizo la CLI con lo guardado en
  `tests/suite/testdata`:** lo que imprimió cada comando y cómo quedaron las refs, la
  configuración, el índice y los archivos. Así se nota también lo que nadie pensó en
  afirmar. Se reescribe con `tests/run-docker.sh --update`, y el diff se lee antes de
  commitearlo: aceptarlo sin mirar es dar por buena una falla.
- **La suite en Go corre entera también contra Git 2.23.** Con Bats eran sólo los
  tests marcados.
- **Quedan en Bats, por ahora, los instaladores, el empaquetado y los releases.**
  Prueban scripts de shell y corren pocos procesos, así que se gana poco.

## 44. El autocompletado lo decide el binario

El 30 de diciembre de 2026 Ezequiel pidió pasar el autocompletado a Go. Eran 755
líneas en tres shells que repetían a mano los verbos y las opciones, sin tests, y les
faltaban opciones que la ayuda sí tenía.

- **Los scripts de `completions/` sólo pasan la línea** a `git review __complete
  <shell> <palabra>...`. La última palabra es la que se está escribiendo. Contesta un
  candidato por línea, o `:files` / `:dirs` para que el shell ofrezca archivos.
- **Ese formato es un contrato.** Los scripts se instalan aparte del binario y pueden
  ser de otra versión. El verbo no figura en la ayuda porque no lo escribe nadie.
- **La tabla se compara con la ayuda en los dos sentidos.** Lo que se deja afuera a
  propósito, como las opciones que sólo usan los paneles, está nombrado en
  `complete_test.go`. Otro test recorre lo que Tab ofrece y exige que el comando lo
  acepte: no se sugiere una combinación que después se rechaza.
- **Los scripts se prueban en bash, zsh y fish reales.** Con `REQUIRE_SHELLS`, que
  ponen `tests/Dockerfile` y CI en Linux, que falte un shell es una falla y no un salto.
- **zsh y fish buscan el archivo por el nombre del comando.** Homebrew los instalaba
  como `_git-review-workflow` y `git-review-workflow.fish`, y `CLI.md` indicaba este
  último para fish: no se cargaban nunca. Van como `_git-review` y `git-review.fish`.
- **Costo:** en Windows, con 1.000 ramas, un Tab sobre opciones pasó de 10 a 65 ms, y
  uno sobre ramas quedó entre 87 y 242 ms, contra 69 a 672 ms de antes.

## 45. Un comando que falla por la mitad no deja el review trabado

El 30 de diciembre de 2026 Ezequiel pidió buscar errores que la suite no notara. Se
hizo fallar cada llamada a Git de los comandos que escriben, una por vez, como pasa
con un `config.lock` ajeno o el disco lleno. Varios dejaban un review que ya no se
podía abortar, limpiar ni terminar, y `save` podía perder un comentario.

- **O el comando no hizo nada, o el mensaje dice cómo seguir y eso funciona.** No se
  promete deshacer todo: se promete que hay salida y que no se pierde lo escrito.
- **`start` y `compare` deshacen el review si no pueden guardar su configuración.** A
  medio configurar, `abort` no lo reconoce como suyo.
- **`continue` también vuelve atrás, sin descartar a ciegas.** Sólo si los archivos son
  exactamente los guardados: apoya la rama en ese commit, donde no son un cambio, y Git
  vuelve como desde cualquier otra. Si un hook dejó algo más, la rama queda y el mensaje
  dice cómo salir. El barrido no lo había notado porque el test limpiaba con Git a mano.
- **La sesión de comentarios se aparta, se borra la rama y recién ahí se borra la
  sesión.** Si la rama queda, la sesión vuelve a su lugar. Al revés, la rama nombraba
  una sesión inexistente y tanto `abort` como `clean` la rechazaban.
- **En `save`, los comentarios pasan a la copia guardada junto con las ediciones.** Si
  después no se puede borrar la rama vieja, no vuelven a ella: quedarían las ediciones
  en un lado y las notas en el otro.
- **`finish` escribe al final la clave que dice que hay algo para deshacer.** Interrumpido
  antes, no terminó nada; interrumpido después, avisa cómo volver.
- **`TestFailures` repite ese barrido y `TestLocks` usa locks reales.** El primero no
  corre en Windows, donde son demasiados procesos; el segundo corre en todos lados.
