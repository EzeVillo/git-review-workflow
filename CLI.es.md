# Referencia de la CLI de git-review-workflow

Referencia completa de la línea de comandos de git-review-workflow.

[Volver al README](README.es.md) · [English](CLI.md)

## Validar una review mostrada antes de actuar

Durante una review activa, `status --porcelain` incluye un registro `guard` opaco.
Los clientes y automatizaciones pueden devolverlo mediante
`git review --expect-state <token> <comando> [<args>]`. Si difiere, devuelve el
código 4 sin ejecutar el comando; hay que leer el estado completo antes de decidir
qué hacer. Editar código no invalida el token. Las invocaciones existentes no
cambian. Ver [el contrato de validación](contracts/review-state-guard.md).

En reviews walk y step, `next --porcelain` y `prev --porcelain` devuelven el
reporte completo de `status --porcelain` actualizado, más `navigation moved|unchanged`
y un registro `notice` opcional en un extremo. Status anuncia el soporte con
`capability navigation-state`; los clientes deben comprobar esa capacidad antes
de usar el flag con una CLI anterior. La salida humana sin el flag no cambia.

La respuesta de navegación walk también puede incluir el porqué de la entrada
actual: `why<TAB>present<TAB>N` seguido de `why-line<TAB>ordinal<TAB>texto`, o
`why<TAB>absent<TAB>0`. Los ordinales empiezan en 1; el texto escapa barra
invertida, tab y CR como `\\`, `\t` y `\r`. Decodificá cada línea y agregá LF
para reconstruir `status --why <path>`. Son registros opcionales y no aparecen
en status común. Si faltan o son inválidos, consultá `status --why` como antes.
Ver el [contrato de respuesta de navegación](contracts/review-state-guard.md#respuesta-de-navegación).


Con `save --porcelain`, la automatización puede pedir el estado final del panel
en lugar de salida humana. Status activo anuncia `capability save-state`;
los clientes comprueban esa capacidad antes de enviar la opción a una CLI
anterior. La respuesta empieza con `save-state<TAB>1` y `status<TAB>2`, contiene
registros ordinarios de list y config precedidos por `list<TAB>` y
`config<TAB>`, y termina con `save-state<TAB>complete`. Sin la opción, la salida
y el costo de lectura permanecen iguales. Si se guarda pero falla el informe,
el código sigue siendo 0 y se omite el final: se consulta el estado de nuevo
sin repetir Save. Ver [el contrato de respuesta](contracts/review-state-guard.md#respuesta-opcional-de-save).

## Comandos

> **Cómo leer la sintaxis:** `<x>` es **obligatorio**, `[x]` es **opcional**, y
> `a | b` significa **elegí uno, no los dos**.

Cada comando es un verbo bajo `git review`. Corré `git review -h` para ver la
lista, o `git review <verbo> -h` para el detalle de un verbo.

`git review-ui` es el sinónimo cómodo para la shell de `git review ui`.

| Comando                                                                                                                                    | Qué hace                                                                                                                                                                                                                                                                                                                                                                               |
|--------------------------------------------------------------------------------------------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `git review [-h \| --version]`                                                                                                             | Lista todos los verbos o imprime la versión instalada.                                                                                                                                                                                                                                                                                                                                 |
| `git review ui`                                                                                                                            | Abre la interfaz de terminal para el repositorio actual.                                                                                                                                                                                                                                                                                                                               |
| `git review doctor` | Lista cada `git-review` que encuentra git, en el orden en que los busca, con la versión y el método de instalación de cada uno, y dice cuál se ejecuta. Sale con 1 si otra copia se ejecuta antes o queda sin usar en el `PATH`, y muestra el comando que la quita. |
| `git review start [<rama>] [<base> \| --base <base> \| --delta \| --from <commit>] [--step \| --no-walk \| --keys] [--local \| --offline]` | Hace fetch de `origin` y deja el diff del PR staged en una nueva rama `review/<rama>` (omití `<rama>` para revisar la rama actual; entra en modo walk si el PR trae un walkthrough; `--keys` restringe el walk a las entradas marcadas `> key`; `--local` revisa tu rama local pero sigue comparando contra la base de origin; `--offline` además salta el fetch y usa tu base local). |
| `git review compare <a> <b> [--step \| --no-walk \| --keys]`                                                                               | Deja staged el diff entre dos commit-ish (tags, commits, ramas) en modo lectura, para leerlo o recorrerlo. `git review finish` se niega — no hay a dónde escribir.                                                                                                                                                                                                                     |
| `git review walkthrough (init [--base <base>] [--force] [--stdout] [--porcelain] \| build [--check] [--from <archivo> \| --from -])`                        | Escribe un walkthrough de lectura para el PR de la rama actual — un orden guiado de los archivos cambiados con una nota en cada uno, committeado como `.review/walkthrough.md`. Corré `init` de nuevo cuando el PR siga cambiando y **actualiza** lo que hay: las entradas cuyo archivo sigue en rango conservan su número, su porqué y su `> key`, los archivos que entraron al rango llegan como placeholders, y las entradas cuyo archivo salió se descartan y se nombran (`--force` descarta todo y escribe un esqueleto en blanco). `build` estampa un ancla `> at:` bajo cada entrada, con lo que un `build` posterior puede nombrar los porqués escritos contra una versión del archivo que ya no existe — una nota, nunca un fallo. `--stdout` imprime el esqueleto en vez de escribirlo y `--from` instala uno completado desde un archivo o la entrada estándar, para que un agente escriba el orden de lectura sin tocar tu working tree. |
| `git review walkthrough draft [--local \| --offline] [--delta] [--force] [--stdout] [--porcelain] [--] [<rama>]`<br>`git review walkthrough draft --build [--from <archivo> \| --from -] [--local \| --offline] [--delta] [--force] [--] [<rama>]`                                               | Escribí tu propio orden de lectura para el PR de otra persona, fuera del working tree — no se stagea, commitea ni deshace nada, y correrlo de nuevo actualiza lo que ya está en vez de negarse. `git review start` lo lee en lugar del walkthrough del PR. `--build` lo valida y renumera. `--stdout` imprime el esqueleto en vez de escribirlo (no crea nada en ninguna parte), `--porcelain` reemplaza la línea de resumen por un registro `merged` con lo que se conservó, entró y salió, para que quien lo invoca escriba su propia frase, y `--build --from` instala uno ya completado desde un archivo o la entrada estándar, para que un agente pueda escribir el orden de lectura sin tocar tu gitdir.                                                                                                                                                             |
| `git review walkthrough guide [--team] [--delete]`                                                            | Creá o borrá una guía de autoría: prosa sobre el **contenido** — qué entradas merecen `> key`, cómo escribir un porqué, qué va en el heads-up. Sin flags crea **la tuya** (`<git-common-dir>/review-walkthrough-guide.md`), fuera del working tree, así que nunca se stagea, commitea ni la extrae `finish`. `--team` crea la compartida del repositorio (`.review/walkthrough-guide.md`, committeada con el código) y se niega adentro de una review. `--delete` borra la tuya; la compartida es un archivo trackeado, así que eso es `git rm` más un commit. Las dos se crean **vacías** — el comando imprime qué escribir, para que nada que quede en el archivo se confunda con las convenciones. |
| `git review next` / `git review prev`                                                                                                      | Mueve una review `--step` o walkthrough a la entrada siguiente / anterior.                                                                                                                                                                                                                                                                                                             |
| `git review status [--porcelain \| --why <path>]`                                                                                          | Muestra el estado de la review en la rama actual (`--porcelain` para salida legible por programas, incluido un registro `finish` cuando un cierre quedó trabado por conflicto; `--why <path>` para el porqué de una entrada del walkthrough).                                                                                                                                          |
| `git review list [--porcelain]`                                                                                                            | Lista todas las reviews en curso y las guardadas (la rama actual marcada con `*`; `--porcelain` también reporta cierres sin resolver como `pending` o `conflict`).                                                                                                                                                                                                                     |
| `git review save [--porcelain]`                                                                                                                          | Pausa la review actual como `review-saved/<rama>` y vuelve a donde empezaste.                                                                                                                                                                                                                                                                                                          |
| `git review continue [--porcelain] [rama]`                                                                                                               | Retoma una review guardada con `git review save`.                                                                                                                                                                                                                                                                                                                                      |
| `git review finish [--onto-source \| --update-source] [--resume \| --abort [--force]]`                                                                        | Desde una rama `review/*`, extrae tus ediciones a `review-fixes/<rama>` (o la rama del PR); `--abort` deshace el último finish.                                                                                                                                                                                                                                                        |
| `git review finish --workspace [<directorio>] [--resume]` | Cierra una review activa y deja las correcciones staged en un checkout independiente. |
| `git review preview [--stat]`                                                                                                              | Muestra las ediciones que hiciste hasta ahora — el diff que `finish` extraería — sin commitear ni cambiar de rama.                                                                                                                                                                                                                                                                     |
| `git review abort`                                                                                                                         | Cancela la review actual y vuelve a donde empezaste.                                                                                                                                                                                                                                                                                                                                   |
| `git review clean [--keep-fixes \| --fixes-only] [rama]`                                                                                   | Borra las ramas `review/*` (y por defecto también `review-fixes/*`) de `<rama>`, o todas; `--keep-fixes` deja `review-fixes/*` intactas, `--fixes-only` se lleva sólo esas.                                                                                                                                                                                                            |
| `git review forget --delta ([--] <rama> \| --all \| --stale [--dry-run])`                                                                  | Descarta el marcador de `--delta` de una rama, de todas, o solo de las obsoletas.                                                                                                                                                                                                                                                                                                      |
| `git review forget --saved ([--] <rama> \| --all) [--dry-run]`                                                                             | Descarta una review guardada con `git review save`.                                                                                                                                                                                                                                                                                                                                    |
| `git review forget --draft ([--] <rama> \| --all \| --reviewed) [--dry-run]`                                                                             | Borra un walkthrough que escribiste para el PR de otra persona.                                                                                                                                                                                                                                                                                                                        |
| `git review config [<clave> [<valor>]] [--unset <clave>] [--porcelain [<rama>]]`                                                           | Lee o escribe la config del producto (`base`, `remote`); `--porcelain` también lista las ramas candidatas a revisar.                                                                                                                                                                                                                                                                   |

## Carpetas aisladas de revisión

`git review start` y `git review compare` dejan el diff seleccionado staged
en el checkout actual por defecto. Usá `--isolated` para abrir un checkout
enlazado para una revisión, o configurá `git config reviewworkflow.checkout isolated`
para el repositorio, incluidas las revisiones abiertas desde un cliente.
`--in-place` pisa esa configuración en una sola invocación.

Con el aislamiento habilitado, podés arrancar desde un checkout con cambios
locales. Continuá la revisión desde la ruta que imprime el comando. El
registro `review-checkout` de Start, Compare o Continue lleva la ruta
absoluta. En una revisión aislada, `save` y `abort` conservan los archivos y
el índice en disco. `continue` restaura la revisión guardada en otro
checkout enlazado. Los checkouts enlazados respetan los patrones sparse que
heredan de Git y mantienen el árbol revisado completo en el índice. Start y
Compare conservan los cambios de los hooks de checkout que terminan con éxito.
Start aislado resuelve la base y el remoto en el checkout desde el que se abre
la revisión, incluida la configuración condicional por rama o directorio Git.

`git review finish` sin flags deja el resultado staged en una
carpeta nueva cuando se ejecuta desde una revisión enlazada. Desde una revisión
enlazada, `finish --onto-source` abre la rama del PR en otro checkout enlazado.
`--update-source` también avanza la rama local después de preparar las
correcciones. Ambas opciones se niegan si la rama del PR ya está abierta en
otro checkout.
Finish traslada el árbol staged exacto al checkout del PR. Escribe la entrega
de Shared aunque los patrones sparse omitan esa ruta. Undo verifica la
rama, su checkout y las preparaciones de comentarios antes de liberar la
rama. Para ambos destinos, deja el checkout de salida en HEAD separado, en
el tip revisado, con sus archivos e índice intactos. Undo restaura el tip
anterior tras un fast-forward y conserva una rama creada por Finish en el
tip revisado.

Desde un subdirectorio, Preview, Save y Finish incluyen los cambios de todo
el checkout. Un destino relativo de `finish --workspace` se resuelve desde
el directorio donde ejecutás el comando.

`next` y `prev` mueven el cursor de lectura sin hacer checkout de un commit
en ambos modos.
Una revisión por commits abierta con git-review 0.10 o anterior (`reviewstep`
numérico) no se puede finalizar, guardar ni recorrer con esta CLI. Terminala
con git-review 0.11, o descartá una activa con `git review abort` y una
guardada con `git review forget --saved`. `list` sigue mostrándola. Para
recorrer los commits, abrí una revisión nueva.

Para cerrar la sesión, ejecutá `git review finish --workspace` desde la review
activa. El comando elige una carpeta nueva o usa el directorio que le pases.
Deja las correcciones y Shared staged en el nuevo
checkout, conserva Local en privado y marca la sesión original como cerrada.
El checkout e índice originales quedan intactos. La salida arranca en el tip
revisado, así que tus correcciones se aplican sin conflictos, y se borra si no se
puede completar. Si Finish se detiene después de completarla, ejecutá
`git review finish --resume` desde la review original. Aceptá la salida con `git review clean --keep-fixes <rama>`.
Clean verifica la salida antes de quitar Undo. Si la salida no se puede
verificar, conserva la revisión y su estado de recuperación. Si abriste la
revisión en el checkout actual, la aceptación también comprueba si hay
trabajo nuevo y vuelve a la rama o al commit separado de inicio con el índice
limpio. En sesiones antiguas, la CLI puede recuperar el commit separado de los
reflogs de Git. Si faltan esos registros, Undo conserva las ediciones para que
puedas finalizar en el checkout actual. La salida independiente conserva el
árbol exacto entregado en
`refs/review-workspace/finish-tree`, incluso después de aceptarla. En una
revisión enlazada, la aceptación conserva su carpeta y contenido.
Ejecutá `git review finish --abort` desde la review original para reabrirla
y conservar la carpeta de salida con sus ediciones. Undo restaura la
preparación de Shared desde el blob que Finish dejó staged originalmente.

Las transferencias que pasan por un repositorio independiente requieren los
objetos originales de Git y el límite shallow propio del repositorio. Con
refs de reemplazo efectivas, grafts o un archivo shallow personalizado, la
CLI rechaza la transferencia y conserva la review activa y cualquier salida
existente. Una review abierta o guardada con esos ajustes conserva esa
restricción aunque se quiten. Usá el flujo del checkout actual para terminar
una review que necesita ajustes locales de historia.

Las URL efectivas de lectura y escritura del remoto de origen, si está
configurado, se conservan bajo `origin` en los repositorios independientes,
incluso al reanudar Finish. Para una revisión enlazada gestionada por la CLI,
las URL relativas se resuelven desde el checkout que la abrió. Los objetos
del rango se copian localmente. Estas sesiones no marcan la rama original
como revisada para un `--delta` posterior.

## Comentarios de revisión

Las comparaciones admiten sólo comentarios **Local**. Su Markdown guardado se conserva automáticamente al cerrar con `abort` o eliminar con `clean`; las ediciones de código se descartan. No hace falta una acción Save comments. En reviews se elige Local o Shared en cada captura. Los clientes obtienen los destinos permitidos de `comments status --porcelain`; si hay uno solo, lo envían automáticamente sin selector.

Durante una review, mantené documentos Markdown independientes para
observaciones **Local** y comentarios **Shared** destinados al PR. Las dos
preparaciones viven en el gitdir de la review: escribir un comentario no stagea
ni guarda código. Elegí el documento en cada captura; no se recuerda un destino.

Local y Shared conviven: elegir un destino sólo decide dónde va el comentario
nuevo. Local es privado; Shared está destinado a compartirse con el PR. La
preparación privada de Shared durante la review sigue siendo Shared, no Local.
La pregunta independiente **Continue a previous review?** decide si recuperar
las notas Local anteriores o mantenerlas separadas. Shared viene de la rama actual
en ambos casos; esa elección no sustituye un documento por el otro.

```sh
git review comments add --document local --text '¿Por qué reintentar esta operación?'
git review comments add --document shared --path src/api.ts --side head \
  --start-line 12 --end-line 16 --stdin < preguntas.md
git review comments status
git review comments status --all --porcelain
git review comments renumber --document shared
```

Sin `--text` ni `--stdin`, `add` abre el editor configurado en Git
(`git var GIT_EDITOR`). Un texto vacío o sólo whitespace, sin imágenes, cancela. Comillas,
backticks y `$()` dentro del texto son datos. Para crear un documento antes de
escribir, usá `init --document local` o `init --document shared`; repetirlo no
trunca un archivo existente. Abrí la ruta absoluta informada por `status` en
tu editor Markdown habitual para editar, mover o borrar entradas.

### Imágenes en los comentarios

`add` acepta una imagen por cada `--attach <archivo>`, todas las que hagan
falta, con o sin texto: PNG, JPEG, GIF o WebP de hasta 5 MiB cada una,
reconocidas por sus bytes y no por la extensión (SVG se rechaza porque puede
llevar scripts). Cada imagen se guarda junto al documento como
`assets/<sha256>.<ext>` y se muestra después del texto como
`![nombre](assets/<sha256>.<ext>)`, así la vista previa de Markdown de cualquier
editor la encuentra. Una imagen inválida rechaza el comentario entero antes de
escribir nada.

```sh
git review comments add --document shared --text 'El botón tapa el título.' \
  --attach antes.png --attach despues.png
```

Las imágenes viajan con su documento: una comparación cerrada las conserva en
su resultado, `finish` stagea las que muestra Shared en `.review/assets/` junto
a `.review/comments.md` (y `finish --abort` las retira), y una review de una
rama que las trae las recupera en su Shared. Los clientes descubren la opción
mediante `comments-add-attach 1` en `comments status --porcelain`; los clientes
de IDE aceptan imágenes pegadas, arrastradas o elegidas, y el de terminal recibe
una ruta.

`comments add --porcelain` devuelve opcionalmente un sobre `comments-add-result`
versión 1 con los guards de la review antes y después de la escritura y el
informe actual de Comments. Los clientes lo descubren mediante
`comments-add-reply 1` en `comments status --porcelain`. Si una escritura
exitosa no devuelve un sobre completo, refrescá el estado mostrado sin repetir
la escritura. Sin el flag, `add` imprime la ruta absoluta del documento.

Para añadir al documento actual, pasá el `--expect-context` del formulario
y omití `--expect-document`. La CLI captura la revisión del documento bajo
su lock y la vuelve a comprobar justo antes de publicar. Pasá ambos guards
cuando la operación dependa de una revisión específica del documento.

| Comando después de `git review comments` | Propósito |
|------------------------------------------|-----------|
| `paths --porcelain` | Informa las rutas de edición de la sesión activa sin leer prosa ni historia. Requiere contrastar el guard de la review mostrada; ver [el contrato de rutas](contracts/comments-paths.md). |
| `status [--porcelain] [--context <id>]` | Consultar identidad, ambos documentos, recuentos, diagnósticos y entrega. Fuera de sesión, enumera resultados conservados y preparaciones guardadas. |
| `init --document <local\|shared> [context-options] [guards]` | Crear sólo el documento elegido, si está ausente. |
| `add --document <local\|shared> [context-options] [location-options] [--text <text>\|--stdin] [guards]` | Añadir una entrada; las ubicaciones repetidas siguen siendo entradas distintas. |
| `delete --document <local\|shared> [--entry <ordinal>] [--context <id>] [guards]` | Eliminar una entrada o el documento preparado/conservado elegido; mantener las copias entregadas. |
| `renumber --document <local\|shared> [--context <id>] [guards]` | Numerar las entradas reales `## N. Título` en orden físico, conservando cuerpos, metadata y finales de línea. |
| `entries --document <local\|shared> [--context <id>] --porcelain` | Listar entradas por ordinal físico y revisión del documento, con alcance y cuerpos completos por líneas escapadas. |
| `diff --document <local\|shared> --entry <ordinal> [--context <id>] [--porcelain] [guards]` | Mostrar el código capturado por los OID originales de la entrada; porcelain devuelve árboles, blobs y coordenadas. |
| `save [--expect-context <token>] [--expect-local <revision>] [--expect-shared <revision>]` | Guardar un checkpoint local opcional y seguir comparando. Conserva cualquier preparación Shared de versiones anteriores. |
| `prepare --context <id> [--check [--porcelain]] [guards]` | Inspeccionar o reintentar una entrega Shared pendiente después de extraer código. |

`context-options` son `--context <id>`, `--new-context` o `--use-context <id>`;
elegí sólo una. Se puede declarar otro contexto antes de hacer ediciones nuevas
sin conservar. Si la identidad es ambigua, creá o elegí un contexto explícitamente.
Si hay varios contextos conservados, requieren selección; la CLI nunca elige
el más reciente.
Copiar un contexto portable conocido a otra rama con historia incompatible también
exige esa elección; renombrar una rama con historia compatible no la exige.
Elegir un contexto nuevo en ese selector conserva la prosa Shared entrante y las
referencias de sus entradas, cambia la identidad del documento y separa Local.
Continuar explícitamente recupera el Local anterior y sigue tomando Shared de la
rama. Un clon nuevo sin antecedentes privados puede leer Shared normalmente.

La identidad de comentarios usa el merge-base completo elegido por Start y lo
conserva durante la sesión. Una review remota usa la base traída por fetch aunque
tu rama base local esté atrasada. Una rama nueva después del merge empieza de
cero, sin adoptar el contexto heredado de `.review/comments.md`. Shared se
prepara desde la rama revisada, nunca desde un resultado Shared privado anterior.
Las respuestas del autor y los comentarios eliminados se respetan en la próxima review.

Fuera de una review, `comments status`, `entries` y `diff` leen Shared directamente
de `.review/comments.md` del working tree actual, incluso después de clonar o
abrir una rama sin historia privada de reviews. El panel ubica Comments entre
Walkthrough y Compare. Agregar comentarios requiere una review o compare activa;
los controles de Shared del repositorio son de lectura fuera de una review.
Si hay Shared del repositorio y una preparación guardada, el panel muestra el
del repositorio. Local sigue saliendo de la sesión guardada, incluso si ambos
documentos tienen el mismo contexto o existe un resultado Local anterior. El contexto
conserva su custodia y los permisos de la sesión pausada; `--all` también expone la preparación
privada de Shared. Continue retoma la preparación guardada, incluidos sus borrados.

Un merge de Git sin resolver en `.review/comments.md` informa una revisión ilegible
y un diagnóstico en lugar de un conteo. Resolvé y stageá el merge antes de consultar
sus entradas o diffs históricos desde la CLI.

`comments status --porcelain` informa descripciones distintas con fecha de
creación cuando esté disponible, counts de documentos y asunto del último commit
revisado. Los clientes muestran esos datos sin exponer los tokens internos.

`add` usa el mayor número de entrada existente en el documento elegido más uno,
o 1 si no tiene entradas. Los saltos, duplicados y el orden físico no cambian esta
regla; las entradas existentes conservan sus números. No cuentan los encabezados
dentro de código cercado, citas o comentarios HTML.

`location-options` son `--path <path>`, `--side base|head`,
`--start-line <n> --end-line <n>`, `--start-column <n> --end-column <n>`,
`--base <OID> --head <OID>`,
`--base-path <path> --head-path <path>` y `--unversioned`. Las rutas son relativas
a la raíz del repositorio. Las líneas exigen ruta y lado; los extremos de línea
y los OID explícitos se proporcionan por pares. Los OID deben ser completos, de
commit o tree. Un archivo o una selección del lado editable sin OID explícitos
usa el rango con el que se abrió el checkout. En una revisión nueva por
commits, ese rango contiene el PR completo. Pasá `--base` y `--head` para
comentar un diff histórico específico. Los comentarios generales y el lado
`base` sin OID explícitos usan el rango de lectura actual. La CLI marca como
`unversioned` el contenido de trabajo modificado y conserva sólo el comentario,
su ubicación y las referencias de revisión.

Las columnas son opcionales y cuentan unidades UTF-16 desde 1 (un tabulador
cuenta como una unidad). Con columnas, ambas posiciones son extremos y el fin
es exclusivo: seleccionar los caracteres 3 a 5 de la línea 12 usa
`--start-line 12 --end-line 12 --start-column 3 --end-column 6`. Sin columnas,
las líneas siguen siendo inclusivas. Se exigen ambas columnas; se rechazan
selecciones vacías o invertidas.

`guards` son `--expect-context <token>` y `--expect-document <revision>`, obtenidos
de `status --porcelain` o `entries --porcelain`. Protegen sesión, cursor y
bytes/presencia originales del documento, incluido `absent`. Un documento ilegible
informa `unreadable` y un diagnóstico; resolvé el error de lectura antes de escribir.
Con `comments diff --expect-document`, el ordinal se lee de esos bytes exactos.
Si el documento se reemplaza durante la lectura, el comando sale con código 4 sin emitir un diff.
Todos aceptan `-h`/`--help` y `--`; los valores son argumentos separados y pueden
empezar con guion. Desde terminal podés omitir guards para usar el estado actual.

`save`/`continue` conservan las dos preparaciones al pausar una review. `abort`
de sesión descarta la preparación nueva y respeta los resultados anteriores;
las notas de compare se conservan automáticamente al cerrar o limpiar la comparación. `comments save` sigue disponible como checkpoint opcional desde la CLI. Un `finish` exitoso
conserva Local de forma privada y deja la prosa Shared modificada en
`.review/comments.md` sobre la rama de salida, staged junto con las correcciones,
sin commitearla ni pushearla. Sólo se stagea el archivo entregado; los reintentos
conservan las demás entradas del índice y rechazan sobrescribir comentarios stageados
concurrentemente. La entrega stagea el blob exacto de la preparación y registra
esa misma revisión para recuperación. Los cambios concurrentes de la preparación,
el destino o el índice conservan la preparación y dejan la entrega recuperable,
sin descartar prosa que todavía no se compartió.
Cuando Git habilita conversión de texto para esa ruta, una diferencia de checkout
entre LF y CRLF no bloquea la entrega. Los cambios de prosa, espacios o salto final
siguen siendo conflictos; la comparación no ejecuta filtros de contenido y la entrega
stagea los bytes de la preparación.
Después de entregar y publicar la metadata de recuperación,
se elimina la preparación privada editable de Shared. Una entrega fallida la
conserva para reintentar. La limpieza conserva Local y el Shared del repositorio
accesibles. Los resultados Local privados se pueden editar; Shared ofrece lectura
y diffs históricos. Save/Continue conserva ambas preparaciones, incluidos los
borrados. Finish/Undo conserva la preparación actual; Cancel descarta esta pasada,
incluidas sus eliminaciones, sin cambiar los comentarios ya commiteados en la rama de origen.

Si hay conflicto de entrega Shared después de extraer el código, `finish`
retorna `1` y registra la salida de código. Inspeccioná
`prepare --context <id> --check` y editá preparado y destino hasta que tengan
el mismo contenido deseado. Reintentá con `prepare --context <id>` o
`finish --resume`; no se repite la extracción de código. No hay reemplazo forzado
de prosa concurrente. `finish --abort` restaura el código de la review y mantiene
ambos documentos actuales como preparación de la review, quitando del índice su
entrega Shared. También restaura el resultado conservado anterior (o su ausencia),
para que cancelar después descarte los comentarios de esta pasada y respete sólo
lo que ya existía antes.

Estos comandos retornan `0` por éxito/cancelación, `1` por uso, I/O o conflicto de
prosa, `2` sin sesión compatible, `4` por guards obsoletos y `5` si falta código
histórico requerido. Las consultas históricas nunca sustituyen código actual
ni descargan objetos faltantes. Un archivo ausente del working tree no impide
abrir historia disponible. Los diagnósticos no bloquean la navegación del código.


### Eliminar un documento de comentarios

Usá `git review comments delete --document local` (o `shared`) durante una review
o compare activa, o agregá `--context <id>` para elegir un resultado conservado
después de Finish. Una vez entregado, sólo se puede borrar Local conservado o
la preparación Shared pendiente con estos comandos. Borra la copia privada elegida; conserva un
`.review/comments.md` ya entregado. Borrar Shared conservado también descarta su
entrega pendiente. Acepta las guardas `--expect-context` y `--expect-document`.
Local y Shared siguen siendo independientes.

Agregá `--entry <ordinal>` para borrar sólo un comentario, identificado por su
posición física en `entries --porcelain`. Los demás conservan sus números,
texto, metadatos y orden; no se renumeran. El documento sigue presente aunque
se borre su última entrada y se conserva cualquier entrega pendiente.
Los clientes ofrecen este borrado en el explorador de comentarios y lo mantienen
abierto después. Los comentarios generales no ofrecen Open diff.

`entries --porcelain` incluye el comentario completo en registros `comment-body`
(una línea escapada por registro), y `comment-scope` distingue General, archivo
y líneas seleccionadas con el lado original. Estas consultas no requieren tener
el Markdown abierto en un editor. Los visores de IDE y terminal muestran un
fragmento en la lista y el comentario completo antes de abrir sus cambios
originales; las líneas seleccionadas se identifican sobre la versión registrada.

## Interfaz de terminal

Abrí la interfaz visual de terminal desde adentro de un repositorio:

```sh
git review ui
```

En montajes de red cuyas notificaciones de archivos no sean confiables,
configurá un intervalo mínimo de refresco. Cada refresco normal reinicia ese
piso, así que no agrega polling mientras llegan notificaciones:

```sh
git config reviewui.pollseconds 45
```

## Autocompletado

Homebrew configura el autocompletado automáticamente. En una instalación
manual, decile a tu shell que cargue el archivo correspondiente al arrancar.
Reemplazá `/ruta/a/git-review-workflow` por la carpeta donde descargaste el
proyecto.

```sh
# bash — en ~/.bashrc
source /ruta/a/git-review-workflow/completions/git-review-workflow.bash

# zsh — en ~/.zshrc
source /ruta/a/git-review-workflow/completions/git-review-workflow.zsh

# fish — copialo como git-review.fish, el nombre que fish busca (sin línea de config)
cp /ruta/a/git-review-workflow/completions/git-review-workflow.fish \
    ~/.config/fish/completions/git-review.fish
```

Después abrí una terminal nueva. Al escribir `git review ` y apretar **Tab**
aparecen los verbos; `git review start ` ofrece los nombres de tus ramas. Las
sugerencias las da el `git review` instalado, así que siguen a su versión sin tocar
estos archivos.

<details>
<summary id="git-review-start"><code>git review start</code></summary>

Tiene dos ejes independientes — **rango** (desde dónde empieza) y **layout**
(`--step` o no), que se combinan libremente.

- `<rama>` — la rama a revisar. **Omitila para revisar la rama que tenés
  checkouteada** — el default propio de git (como `push`, `status`, `log`). Solo
  resuelve el nombre; el modo lo siguen eligiendo los flags, así que combiná la
  rama omitida con `--local` para revisar tu trabajo local. Sin `--local`/`--offline`
  revisa `origin/<rama>` — si difiere de tu rama checkouteada te avisa, porque estarías
  revisando un snapshot distinto al que tenés. Con la rama omitida, falla con HEAD
  detached o estando sobre una rama `review/*`.
- Start ejecuta el fetch configurado del remoto en una vista temporal de
  Git. Git usa esa vista para resolver selectores como `origin/main~1`,
  `@{upstream}`, `origin/checkpoint@{0}` y `main-worktree/HEAD`, incluidas refs
  fuera de `refs/remotes/` y refs privadas de worktrees vinculados. La vista
  conserva el orden efectivo de los includes globales condicionales, la
  configuración del worktree y las opciones de `git -c` o `GIT_CONFIG_COUNT`
  de cada repositorio, incluidos los fetches recursivos de submódulos. Las
  opciones del worktree y de comando conservan sus ámbitos de Git. También
  puede traer la rama elegida y la base nombrada
  fuera del refspec de un clon de rama única. El repositorio real conserva
  sus ramas, tags, reflogs y `FETCH_HEAD`. Si el fetch cambiaría el límite
  shallow o las refs de reemplazo que usa Git, Start pide hacer fetch
  manualmente antes de preparar la review. El nombre de una rama base tiene
  prioridad frente a la misma abreviatura de Git, como `tags/release`. La
  preparación fija el tip, la base y cualquier commit de `--from` antes de
  ofrecer modos de lectura. Si después de preparar cambian el límite shallow,
  los grafts o las refs de reemplazo efectivas del repositorio, volvé a preparar
  la review para ver el rango nuevo.
- Start respeta la configuración de fetch de submódulos de Git. Puede descargar
  commits faltantes durante la preparación y conservar sus checkouts actuales.
  Incluye los submódulos anidados inicializados y los repositorios conservados
  después de desinicializarlos. Al abrir la review se respeta
  `submodule.recurse`. `--offline` mantiene deshabilitados todos los fetches.
- Si falla el cambio de rama o el staging del diff, Start intenta restaurar el
  checkout original y quitar la rama temporal y la ref del rango. Si volver
  pudiera sobrescribir trabajo nuevo, como cambios que dejó un hook de checkout,
  conserva la rama e informa que la apertura quedó incompleta. Los objetos de
  Git descargados pueden quedar disponibles para reintentar.
- `base` — commit-ish contra el que comparar: una rama, un **tag** o un commit.
  Tomada de `reviewworkflow.base` (ver abajo); el argumento posicional la
  sobreescribe. **Obligatoria para una review completa** — no hay default, así que
  una review completa sin base configurada falla y te pide que la configures.
  `--delta` y `--from` fijan su propio punto de inicio. Si la base configurada
  está disponible, ayuda a excluir cambios ya integrados a la rama. Una base
  explícita no se puede combinar con `--delta` ni `--from`.
- `--base <base>` — la base contra la que comparar, como flag. Usala para pasar
  una base dejando que `<rama>` defaultee a la rama actual — ej.
  `git review start --base develop` revisa la rama en la que estás contra
  `develop` (el posicional solitario siempre se toma como `<rama>`, así que el
  flag es la forma de llegar a la base sin nombrar la rama). No se puede combinar
  con una base posicional.
- `--delta` — revisar solo los commits agregados **desde tu última review** de
  esta rama, en vez de todo el PR. Ideal para re-revisar un PR actualizado. Una
  review **completada** conserva el tip a través de `git review clean`; un start
  **abandonado** (clean o abort sin finish) revierte el marcador para que
  `--delta` no se saltee commits que nunca revisaste. Descartalo a mano con
  `git review forget --delta`.
- `--from <commit>` — revisar solo los commits **después de `<commit>`**. Útil
  cuando no hay review registrada para usar `--delta`, o para elegir un punto de
  inicio exacto. Mutuamente excluyente con `--delta`.
- `--step` — revisar el rango **de a un commit por vez** (combinalo con `--delta`
  o `--from` para recorrer solo esos commits). El diff seleccionado completo
  queda staged. `git review next` y `prev` mueven el cursor de lectura. Editá
  y probá el PR completo en esa carpeta. Finish recoge las correcciones de ahí.
- **Modo walk (automático).** Si el PR trae un walkthrough
  (`.review/walkthrough.md`, escrito por el autor con
  [`git review walkthrough`](#git-review-walkthrough)), `git review start` entra
  en **modo walk**: la misma review completa staged y editable, más un cursor de
  lectura guiado por encima. Imprime el heads-up del autor — qué es delicado en
  este PR, se lee una vez antes del primer archivo — y después la primera entrada:
  un archivo y la nota del autor sobre por qué importa, etiquetada `(key)` cuando
  es una de las pocas que el autor marcó como esenciales. Te movés por el orden de
  lectura con `git review next` / `git review prev`. El cursor es *solo* una
  posición de lectura: nunca stagea, resetea ni esconde nada, así que editás y
  hacés `git review finish` exactamente como en una review completa. Las entradas
  se filtran al rango real de la review, así un walkthrough que ya no coincide
  (ej. uno viejo con `--delta`) simplemente degrada — un walkthrough roto o
  desactualizado **nunca** falla una review; a lo sumo cae a una review completa
  normal con una nota. Un archivo que cambia en el rango pero no tiene entrada
  propia — el caso típico es un walkthrough desactualizado — tampoco queda
  afuera: se agrega al final del orden de lectura, marcado `(uncovered)` en vez
  de `(key)`, así una review nunca llega a `git review finish` con archivos del
  PR que nunca viste — incluido el propio walkthrough committeado, que entra en
  esa misma cola sin anotar: un walkthrough nunca puede anotarse a sí mismo,
  pero es contenido que el PR agrega como cualquier otro archivo, así que nunca
  es el único archivo que ninguna review muestra.

  Un walkthrough guía sólo el rango para el que se escribió. Uno que es igual
  donde empieza el PR (su merge-base con la base) llegó con esa historia —lo
  típico, el merge del PR que lo escribió, que ahora está en la base— y sus
  porqués describen cambios que ya salieron: `start` revisa sin él, lo dice en
  una nota y ofrece en su lugar un borrador propio. Un walkthrough que anota
  menos de cuatro de cada cinco archivos que podría (todo lo que está fuera de
  `.review/`) igual abre el modo walk, con una nota que cuenta cuán pocos cubre
  y el comando `walkthrough draft` para escribir el tuyo.
- `--no-walk` — ignorar cualquier walkthrough y revisar el diff completo a secas.
  `--step` también tiene prioridad sobre walk (son dos formas del mismo eje de
  layout), así que `--step` gana sin error — solo imprime una nota avisando que
  ignora el walkthrough del PR (se silencia pasando además `--no-walk`).
- `--keys` — modo walk restringido a las entradas marcadas `> key`. El cursor
  de lectura, `next`/`prev` y el status listan esos archivos esenciales (en el
  orden del walkthrough) y después todo archivo fuera de `.review/` que el
  walkthrough no tiene como entrada, marcado `(uncovered)`: una entrada sin
  `> key` se juzgó no esencial, un archivo sin entrada nunca se juzgó, y una
  lectura de keys que lo escondiera afirmaría más de lo que dice el
  walkthrough. Con un walkthrough que cubre el PR, esa cola queda vacía. Requiere un walkthrough con al menos una key
  en rango; no se combina con `--step` ni `--no-walk`. El PR completo sigue
  staged — solo se acorta el recorrido guiado. Es un primer pase enfocado, no
  un reclamo de que el resto del PR no importe.
- `--local` — revisar tu `<rama>` **local**, incluidos los commits sin pushear,
  en vez de la copia de `origin`. La base es otra cosa —es el punto de merge
  compartido—, así que se sigue haciendo fetch y se sigue comparando contra la
  copia de `origin` incluso con `--local`; solo cambia tu rama. Te deja revisar
  tu propio trabajo antes de pushear. Mantiene su propio marcador de `--delta`,
  separado del remoto, así una review local y una remota de la misma rama nunca
  se pisan el progreso.
- `--offline` — como `--local`, pero además salta el fetch por completo y
  resuelve la base desde tus ramas locales también, para el caso raro en que no
  tenés acceso a la red. Implica `--local`.
- Siempre actualiza desde `origin` primero y **falla** si no puede (salvo con
  `--offline`). Sin `--local`/`--offline` la revisión se arma desde
  `origin/<rama>`, nunca desde una copia local vieja. Si una rama local con el
  mismo nombre apunta a otro lado, te avisa: la review refleja el remoto, no tu
  checkout, y un `git review finish --onto-source` posterior se va a negar hasta
  que tu rama local coincida.
- No corre si tenés cambios locales (tracked **o** untracked no ignorados
  en el working tree del padre) —
  arrancá desde una rama limpia.
- **Los merges de la rama base se excluyen.** Si el autor mergeó la base (ej.
  `develop`) dentro del PR, ese contenido mergeado queda afuera de la review en
  todos los modos, así ves solo los cambios del autor.
- `--` termina el parseo de opciones, la convención habitual de git: todo lo que
  va después se trata como argumento posicional, así una rama cuyo nombre empieza
  con `-` igual se puede revisar (ej. `git review start -- --weird develop`).

</details>

<details>
<summary><code>git review compare</code></summary>

Deja staged el diff entre dos commit-ish — dos tags, dos commits, dos ramas —
como una review de solo lectura, para leerlo inline o recorrerlo commit por
commit con la misma UX que una review real, sin `git diff | less`.

```sh
git review compare v1.0 v2.0          # dejar staged el diff entre dos releases
git review compare v1.0 v2.0 --step   # ...y recorrerlo commit por commit
```

- Compara `<a>..<b>`: `<a>` es el límite inferior (donde empieza la review),
  `<b>` el tip cuyo contenido llena el working tree. Ambos se resuelven a commits,
  así que andan tags y SHAs crudos, no solo nombres de rama.
- Es **de solo lectura por diseño**. Toda la mitad editar→finish del workflow
  necesita una rama escribible a la cual devolver, y un tag o un commit no lo es —
  así que `git review finish` sobre un compare se niega explícitamente ("esta
  review es de solo lectura, no hay a dónde escribir"). Usá `git review abort`
  para terminarlo.
- `--step` lee los commits alcanzables desde `<b>` pero no desde `<a>`, siguiendo el primer padre y omitiendo los merges y sus ramas laterales. Cada paso compara un commit con su padre. Si las revisiones divergieron, esto puede diferir del diff completo entre sus contenidos. Navegá con `git review next` / `git review prev`.
- Whole diff y walkthrough comparan los contenidos exactos de `<a>` y `<b>`, sin sustituirlos por su merge-base. `git review compare <a> <b>` toma las referencias disponibles localmente, sin fetch ni `reviewworkflow.base`.
- Si el árbol de `<b>` trae un walkthrough, `compare` también entra en modo walk,
  igual que `git review start`, y sigue siendo de solo lectura. `--no-walk` opta
  por salir.

Compare conserva los nombres de ambas revisiones y sus commits resueltos en `status`, en todos los modos y después de guardar/retomar. Mover una rama después no cambia la comparación ya abierta.

En el flujo interactivo, **What do you want to review?** pide primero `<b>`. **Compare against what?** pide `<a>`. Cada nombre de rama aparece una vez. Para cada rama podés elegir la versión local, la copia de un remoto del último fetch o traer la versión actual de ese remoto. Para actualizar una ref de seguimiento con otro nombre, el fetch usa el refspec para identificar su rama en el remoto. Los tags aparecen después de las ramas, de la versión más nueva a la más vieja, y se usan como están en el repositorio local, sin preguntar qué versión. También podés escribir un commit o una referencia exacta. Compare descarga sólo las ramas elegidas para actualizar y usa los dos commits fijados para mostrar las opciones de lectura y abrir el diff. El fetch de Compare conserva las ramas locales y las referencias como `origin/feature` en sus commits actuales.

La preparación remota conserva el `FETCH_HEAD` del repositorio principal y
respeta la configuración de fetch de submódulos de Git. Si después de preparar
cambian el límite shallow, los grafts o las refs de reemplazo efectivas,
volvé a preparar la comparación antes de abrirla o
crear su borrador de lectura.

Sólo aparecen walkthroughs y esenciales utilizables, junto con crear, retomar o actualizar tu propio orden de lectura cuando corresponde. Estos borradores son independientes de los de Start y funcionan con ramas, tags y commits, sin base configurada.

```sh
git review walkthrough draft --compare -- v1.0 v2.0
# Completá el borrador indicado; <draft-id> es su identidad de comparación.
git review walkthrough draft --build --compare -- <draft-id>
git review compare --draft -- <draft-id>
```

El borrador guarda ambos commits resueltos como identificadores completos en el formato del repositorio (SHA-1 o SHA-256). **Validate and start** usa esos extremos fijados, aunque las referencias hayan avanzado. Volvé a abrir Compare con los selectores originales para actualizar el borrador a sus extremos actuales; se conservan las anotaciones de archivos que siguen en rango. Invertir los extremos crea otro orden de lectura. `config --porcelain --compare -- <draft-id>` informa las ofertas del rango guardado.

</details>

<details>
<summary id="git-review-walkthrough"><code>git review walkthrough</code></summary>

Lo único que ni git ni GitHub ofrecen: un **orden de lectura escrito por el
autor** sobre un PR. Como autor (a menudo un agente de IA), curás el orden en que
conviene leer los archivos cambiados y anotás cada uno con *por qué* importa; un
reviewer que corre `git review start` sobre el PR entra entonces en
[modo walk](#git-review-start) y lo lee en ese orden.

El walkthrough es un sidecar committeado, `.review/walkthrough.md` — Markdown
plano, legible en GitHub, que se mergea con el PR. Hay dos subcomandos:

```sh
git review walkthrough init     # escribe un esqueleto con cada archivo cambiado
# ...completás el orden y los porqués...
git review walkthrough build    # valida, ordena por tus números y renumera 1..N
```

- `init` escribe un esqueleto determinístico con **todos los archivos** cambiados
  vs la base (el mismo rango que verá un reviewer), cada uno como `## ?. <path>`
  más un placeholder `<!-- why: -->`, encabezado por una sección `## Heads-up` con
  su propio placeholder. `--base <base>` sobreescribe `reviewworkflow.base`.
- **Un walkthrough que llegó con un merge no se reconcilia, se reemplaza.** Tu PR
  se mergea, el sidecar viaja a la base con él, arrancás la rama siguiente y tocás
  uno de los mismos archivos: esa entrada sigue con un porqué sobre un cambio que
  ya salió. `init` le pregunta a git si el tip que lo escribió ya está en la base
  y, cuando lo está, escribe un esqueleto nuevo y lo dice — sin `--force`, porque
  el archivo es trackeado y el anterior está a un `git checkout --`. El panel
  llama a ese estado *from a merged PR* y no *may be out of date*: no quedó atrás,
  es de un rango que cerró.
- **Corré `init` de nuevo cada vez que el PR se mueva.** Un walkthrough se escribe
  cuando el PR está terminado, y después el PR sigue cambiando — vuelven los
  comentarios del review y cambian tres archivos más. `init` sobre un walkthrough
  existente lo **actualiza**: cada entrada cuyo archivo sigue en rango conserva su
  número, su porqué y su `> key`, los archivos que entraron al rango llegan como
  placeholders `## ?.` para completar, y las entradas cuyo archivo salió se
  descartan y se nombran por stderr (están en git; `git checkout --
  .review/walkthrough.md` las trae de vuelta). `--force` es la otra dirección:
  descartar todo y escribir un esqueleto en blanco.
- Vos (el autor) hacés solo la parte no mecánica: reemplazás cada `?` por un
  número de orden y cada placeholder por una nota corta.
- **`## Heads-up`** es lo único que un reviewer lee antes de abrir un archivo: los
  invariantes que este PR puede romper, las partes sutiles o riesgosas, de qué
  desconfiar. `git review start` lo imprime al entrar. Borrá la sección entera si
  el PR no tiene nada delicado — una sección vacía es peor que ninguna.
- **`> key`** marca las entradas esenciales. Escribilo en una línea propia, como
  primera línea del porqué, en los pocos archivos que llevan el cambio — los que
  un reviewer no puede leer por arriba — y dejá el resto sin marcar; los archivos
  generados, los lockfiles y los renames mecánicos son justamente lo que queda sin
  marca. No lleva valor: el porqué dice el resto. El modo walk etiqueta esas
  entradas con `(key)` y las cuenta al entrar. El revisor puede arrancar con
  `git review start --keys` para recorrer solo esas entradas (y, después, cualquier archivo que el
  walkthrough no tenga como entrada). El marcador solo
  sirve mientras sea selectivo, así que `build` avisa si están todas marcadas (o
  si un walkthrough largo no marca ninguna).
- **`> at:`** lo escribe `build`, no vos: un ancla que registra contra qué versión
  de cada archivo se escribió su porqué. En el `build` siguiente (o
  `build --check`), toda entrada cuyo archivo cambió desde entonces se nombra —
  los porqués que conviene releer. La deriva compara el *conjunto* de paths, así
  que sin esto un PR que sigue cambiando los archivos que ya anota pasa en verde
  con prosa que describe la primera versión de cada uno. Es una **nota, nunca un
  fallo**: tocar un archivo sin reescribir su porqué suele estar bien, y una
  verificación que se pone roja por eso es de las que la gente termina apagando.
  El reviewer nunca ve el marcador.
- **Guías de autoría (opcionales):** convenciones solo de **contenido** — qué
  marcar `> key`, cómo escribir los porqués y el Heads-up, costumbres locales.
  **No** cambian el formato del walkthrough y `build` no las valida: la CLI las
  detecta y las nombra, y el que las lee es el agente que completa el walkthrough.
  Son dos, y contestan preguntas distintas:

  |             | De quién                                        | Dónde                                                                       |
  |-------------|-------------------------------------------------|-----------------------------------------------------------------------------|
  | compartida  | cómo **este proyecto** quiere que se anoten sus PRs | `.review/walkthrough-guide.md`, committeada con el código                 |
  | tuya        | cómo **vos** anotás                             | `<git-common-dir>/review-walkthrough-guide.md`, fuera del working tree      |

  La tuya vive en el gitdir por las mismas tres razones que el borrador del
  revisor: nunca aparece en `git status`, nunca se stagea ni se commitea, y
  `finish` no puede llevársela a `review-fixes/` — cosa que haría, porque la
  extracción es `git add -A`. Creá cualquiera de las dos con
  [`git review walkthrough guide`](#git-review-walkthrough).

  **Las dos aplican cuando las dos tienen contenido, y la tuya gana donde se
  contradicen** — la misma precedencia que un borrador tiene sobre el walkthrough
  del autor. `init` y `draft` nombran las que están en vigor en el esqueleto mismo
  y las reportan por stderr — y `build` también, que es el verbo que hace cumplir la
  regla que una guía más suele llevar («marcá pocas key»). El esqueleto las nombra de
  dos formas: escrito a un archivo da los **paths**, y con `--stdout` **inlinea el
  contenido**, porque ese esqueleto viaja por un pipe y el path absoluto de un gitdir
  no es algo que el agente del otro lado pueda abrir necesariamente. Una guía vacía o de puro whitespace no es una guía: se
  reporta como vacía y no se aplica nada. Las dos se resuelven en el repositorio
  donde estás parado, `draft` incluido — las convenciones de quien anota, no una
  guía del tip del PR. `clean` no toca ninguna de las dos.
- `build` valida el archivo, ordena las entradas por tus números, las renumera
  `1..N` y lo reescribe, preservando el heads-up. `--check` valida **sin escribir**
  y sale con código distinto de cero ante cualquier problema — pensado para CI.
  Falla si queda algún placeholder `?.`, `<!-- why` o `<!-- heads-up`, si `> key`
  lleva un valor, si un path aparece dos veces, si el encabezado de una entrada no
  tiene exactamente la forma `## <N>. <path>`, o ante **drift**: el conjunto de
  paths tiene que coincidir exactamente con los archivos cambiados del PR
  (excluyendo `.review/`).

Completar el orden y los porqués es una tarea perfecta para delegarle a un
agente de IA — apuntalo al diff y dejá que escriba los placeholders. Funciona
de los dos lados: el autor del PR puede hacer que un agente redacte el
walkthrough junto con el cambio, y puede ser **todavía más útil del lado del
reviewer** — un reviewer humano necesitaría ya entender el PR para curar a
mano un orden de lectura sobre él, lo cual es circular, mientras que un agente
que lee todo el diff puede escribir ese orden *antes* de que hayas leído un
solo archivo (mirá el caso de review individual en
[Flujo típico](#flujo-típico)).

### Escribir uno para el PR de otra persona

La mayoría de los PRs no traen walkthrough, y no podés commitear uno en una rama
que no es tuya. `git review walkthrough draft` escribe el mismo esqueleto para la
rama que le indiques, **fuera del working tree** — bajo `$GIT_DIR`, donde
`git status` no lo ve, `git review start` no se tropieza con él y `git review
finish` no puede arrastrarlo a tus ediciones extraídas. No hay nada que stagear,
y nada que deshacer:

```sh
git review walkthrough draft feature/checkout          # esqueleto para el PR de otro
# ...completás el orden y los porqués (a mano, o se lo pasás a un agente)...
git review walkthrough draft --build feature/checkout  # valida, ordena y renumera
git review start feature/checkout                      # entra en walk con tu orden
```

- Toma la rama como argumento, igual que `git review start` — estás parado en la
  base, no en el PR — y por defecto usa la rama en la que estás o, si lo corrés
  desde adentro de una review, la rama que esa review está leyendo. Si escribís
  un borrador para esa rama y ese origen, se usan el tip, la base y el corte de
  `--from` fijados por la review, aunque indiques la rama explícitamente.
  `--local`, `--offline` y
  `--delta` seleccionan el origen o rango como en `start`. Nunca hace fetch.
- Dentro de la review correspondiente, `draft --build` valida y guarda el
  rango de esa review. Desde otra rama valida el rango guardado del borrador.
  `start --from-draft` reabre ese rango, incluso si la base explícita difiere
  de `reviewworkflow.base`. Pasá los mismos flags de origen y delta del
  borrador.
- `--build` aplica la misma validación que `build` sobre el sidecar del autor:
  placeholders, drift, paths duplicados, `> key` con valor. Es un control de
  calidad, no una compuerta: un borrador sin validar ya se puede leer.
- **Corrélo de nuevo cada vez que el PR avanza.** Un borrador no se puede
  desfasar *durante* una review —`start` congela el tip— pero sobrevive a esa
  review, y la siguiente es sobre un rango que se movió. Correr `draft` sobre uno
  que ya existe lo **actualiza** en los mismos términos que `init`: cada entrada
  cuyo archivo sigue en rango conserva su número, su why y su `> key`, los
  archivos que el PR cambió desde entonces llegan como placeholders `## ?.`, y
  las entradas cuyo archivo **el PR ya no cambia** se descartan y se nombran.
  `--delta` angosta lo que una review *lee*, nunca lo que tu orden puede
  contener: las entradas de archivos que el PR cambia en commits que ya leíste
  se conservan, así que apuntarlo a un orden que escribiste para el PR entero no
  te cuesta nada de él. `--force` es la vuelta al esqueleto en blanco — y a
  diferencia del sidecar del autor, este archivo no está en git, así que esa no
  tiene vuelta atrás.
- Tu borrador **tiene precedencia** sobre el walkthrough del propio PR mientras
  tenga algo adentro, y `git review status` marca la review como `walk (draft)`
  para que un orden de lectura que escribiste vos nunca se confunda con el del
  autor. Un borrador vacío no es un orden de lectura: la review cae al walkthrough
  del PR, y te dice cuál de los dos usó. Escribir uno sobre un PR que ya tiene te
  lo avisa; borrá el borrador para volver al de ellos.
- **Editalo con la review abierta.** Es un archivo, no un sidecar congelado, así
  que podés reescribir tu orden (o sacarle un `> key`) mientras la review está en
  curso. Si eso deja el cursor pasado la última entrada, `git review` lo vuelve a
  poner sobre la última y te lo dice: nunca confunde que hayas editado con un
  `git commit` de más.
- Es tuyo y es local, así que nada lo tira a tus espaldas: sobrevive a `abort`, a
  `finish` y a `git review clean` (arrancá la rama de nuevo y tu orden de lectura
  sigue ahí), `git review save` lo archiva junto con la review pausada, y los dos
  comandos que lo descartan son los que le apuntás vos — `git review forget
  --draft <rama>` (o `--all`), y `git review forget --saved`, que se lleva junto
  con la review la copia que esa review archivó, y lo dice — el borrador es de la
  rama, así que dos reviews pausadas de una misma rama comparten el nombre, y sólo
  la que lo escribió se lo lleva, de vuelta o al tacho. Si escribís un
  borrador nuevo para una rama mientras su review está pausada, `git review
  continue` se niega en vez de pisar uno de los dos: descartá el que no quieras y
  retomá. `git review save` se niega en el caso espejo — cuando tenés un borrador
  para archivar y otra review pausada ya tiene uno archivado con ese nombre — y
  avisa cuando el que reemplaza no lo puede reclamar ninguna review.

#### Pasarle el borrador a un agente

`--stdout` y `--build --from` son las dos puntas de un mismo circuito: dejan que
alguien que no sos vos complete el orden de lectura **sin escribir nunca en tu
gitdir**.

```sh
git review walkthrough draft --stdout feature/checkout > order.md   # no crea nada
# ...un agente completa order.md, donde le quede cómodo...
git review walkthrough draft --build --from order.md feature/checkout
# o leyéndolo de la entrada estándar:
git review walkthrough draft --build --from - feature/checkout < order.md
```

- **`--stdout`** imprime exactamente lo que el archivo hubiera tenido y no crea
  nada — ni borrador, ni directorio, ni siquiera un temporal; `git status` es
  idéntico antes y después. Todas las notas van a stderr, así que redirigir
  stdout te deja un archivo válido y nada más. También imprime sobre un borrador
  existente, y lo deja intacto: imprimir no destruye nada. Lo único que difiere
  de la forma escrita es la línea de cierre, que bajo `--stdout` nombra
  `--build --from` — el comando que instala *lo que te acaban de dar*, en vez de
  uno que reconstruiría en silencio otro archivo.
- **`--build --from <archivo>`** (o `-` para la entrada estándar) valida ese
  contenido con **las mismas ocho reglas** que cualquier otro borrador, contra el
  mismo rango resuelto por los mismos `--local` / `--offline` / `--delta`, y lo
  instala en la ubicación canónica. De ahí en más es un borrador como cualquier
  otro: `status` dice `walk (draft)`, `save` lo archiva con la review pausada y
  `forget --draft` lo descarta. Los finales CRLF y el BOM UTF-8 —lo que produce
  un agente que escribe desde PowerShell— se normalizan, no se toman como deriva.
- **No se escribe nada salvo que haya pasado todo.** Si ya existe un borrador se
  decide *antes* de leer la fuente, así que un rechazo nunca te cuesta lo que
  pipeaste; y un archivo ilegible, una entrada vacía o cualquier regla de
  validación dejan el borrador que ya tenías byte por byte como estaba.
- `--force` es lo que le permite a `--build --from` reemplazar un borrador que ya
  habías escrito. Las combinaciones que no pueden significar nada (`--stdout` con
  `--build` o `--force`, `--from` sin `--build`, `--from` dos veces) se rechazan
  de entrada, antes de tocar nada.

El autor tiene el mismo circuito de su lado, y existe por el mismo motivo: la
consigna del propio esqueleto dice que quien completa un walkthrough suele ser un
agente.

```sh
git review walkthrough init --stdout > order.md   # no crea nada
# ...un agente completa order.md...
git review walkthrough build --from order.md      # o --from - para leer stdin
```

`init --stdout` imprime el esqueleto —la actualización, si ya hay un walkthrough—
y no toca nada; `build --from` lo valida con las mismas reglas que cualquier otro
build y lo instala. A diferencia del lado del borrador no toma `--force`: `build`
ya reescribe `.review/walkthrough.md` en cada corrida ordinaria, así que pedir
consentimiento acá volvería el flag un reflejo, y el sidecar es un archivo
trackeado — `git checkout --` es la vuelta atrás.

**git review nunca escribe el walkthrough por vos y nunca habla con ningún
servicio.** Te da el esqueleto con la consigna ya escrita adentro, y valida lo
que vuelve. Quién lo completa —vos, un agente, lo que prefieras— es enteramente
decisión tuya.

El walkthrough se arma sobre **historia commiteada** (`base..HEAD`), no sobre el
working tree: commiteá los cambios del PR antes de autorearlo. `init` y `build`
no ven lo que está sin commitear — se niegan con una pista si no hay nada
commiteado, y avisan si hay cambios sin commitear al costado.

El formato del archivo que `build` produce y `start` lee:

```markdown
# Walkthrough

## Heads-up

Las sesiones ahora expiran; todo lo que cacheaba un token queda bajo sospecha.

## 1. src/auth/session.c

> key
Leé esto primero: define la forma del token de la que depende todo lo demás.

## 2. src/auth/login.c

Después el flujo de login que lo consume — fijate el nuevo camino de error.
```

Cada entrada es una línea `## <N>. <path>` (el path tal cual lo reporta git,
escrito en limpio — un nombre con caracteres no-ASCII va tal cual, nunca
C-escapado) seguida de su *porqué* en texto libre, hasta la próxima entrada,
opcionalmente encabezada por el marcador reservado `> key`. Todo lo que
está arriba de la primera entrada es el preámbulo (la sección `## Heads-up`); el
parser lo ignora y `build` lo preserva tal cual, menos los comentarios HTML. La
granularidad es por archivo en v1.

**El bloque de instrucciones.** Los dos esqueletos —el del autor y el del
revisor— abren con un comentario HTML cuya primera línea empieza con
`<!-- git-review-range:`. Nombra el rango en **objetos resueltos** (el SHA del
tip, el OID del límite inferior y su tipo, `commit` o `tree`), registra los flags
de origen y de rango con los que se generó el esqueleto, dice desde qué working
tree se generó, y lista los cuatro comandos `git` que muestran, para cualquier
archivo de la lista, qué le hace el PR y cómo se ve de cada lado.

Está ahí porque quien completa un esqueleto —muchas veces un agente— está parado
en un working tree que tiene los bytes equivocados para la tarea: desde la rama
base los archivos listados siguen con su contenido anterior al PR, así que leerlos
ahí produce prosa segura sobre el código viejo, sin que nada falle para avisarlo.

- Se **regenera** en cada `build` / `draft --build`, con el rango que esa corrida
  acaba de validar, así que nunca describe un rango que ya se movió.
- **Nunca se le muestra al revisor**: `git review start` y
  `git review status --why` no lo imprimen, y no se renderiza en el PR — es un
  comentario HTML.
- Es **neutro para la validación**: ninguna de las reglas de arriba lo mira, y
  borrarlo a mano deja un walkthrough perfectamente válido (sólo perdés el
  registro del rango la próxima vez que lo reanotes).
- **No se ejecuta nada.** Son comandos para que los corra quien anota; git review
  no los ejecuta, ni antes ni después, y no se comunica con ningún servicio.

</details>

<details>
<summary><code>git review next</code> / <code>git review prev</code></summary>

Mueven el cursor de lectura de una review `--step` o walkthrough. El HEAD,
el índice y los archivos quedan en su lugar. Si una revisión anterior tiene
carpetas por commit, ejecutá `preview`, `save` o `finish` desde su carpeta
original para incluir las ediciones de las carpetas registradas.

</details>

<details>
<summary id="git-review-status"><code>git review status</code></summary>

Muestra la review actual: PR de origen, modo, y — en modo `--step` — en qué
commit estás leyendo (`[k/N]`). En sesiones anteriores también muestra las
ediciones bancadas. En modo walk muestra
el cursor de lectura: `walk  [k/N] on <path>`. En modo whole (sin walkthrough —
el default) lista los archivos que toca el rango, numerados, sin cursor; un
rango vacío lo dice explícitamente en vez de no imprimir nada.

- `--porcelain` — salida legible por programas para scripts e integraciones de
  editor: líneas estables separadas por tab (ver abajo). De sólo lectura, igual
  que la salida humana — nunca muta config, refs ni el working tree.
- `--why <path>` — imprime *sólo* el texto explicativo del walkthrough para
  `<path>`, nada más en el stream: sin etiqueta, sin ningún otro dato. Sólo en
  modo walk.

**Códigos de salida** — no sólo bajo `--porcelain`: los mismos códigos salen de
todo verbo que detecte la situación (`status`, `list`, `abort`, `finish`,
`preview`, `save`, y `next`/`prev` para el `3`), así que un script nunca tiene
que distinguir según qué comando corrió:

| Código | Significado                                                                                                                      |
|--------|----------------------------------------------------------------------------------------------------------------------------------|
| `0`    | éxito                                                                                                                            |
| `1`    | error — metadata de review ausente o corrupta, uso inválido, no es un repositorio git                                            |
| `2`    | HEAD no está en una rama de review (el caso común, sin nada raro)                                                                |
| `3`    | el cursor del walkthrough quedó fuera de rango porque HEAD se movió de la base de la review — se recupera con `git reset --soft` |

**Formato de `--porcelain`** — una línea por registro, campos separados por
tab, primero el tipo de registro y, si tiene, un path o id **inmediatamente
después** — nunca al final, así los campos nuevos siempre se agregan al final
de la línea. Un consumidor debe ignorar cualquier campo final que no reconozca
en una línea de un tipo que sí conoce, y cualquier línea cuya etiqueta no
reconozca: el formato sólo crece.

```
state	<branch>	<source>	<tip>	<mode>	<walkthrough>[	<position>	<total>	<recorded>	<current>[	<essential>]]
finish	conflict	<onto>
draft	<path>
entry	<position>	<id>[	<essential>	<annotated>|<banked>]
subject	<position>	<asunto>
author	<position>	<autor>
base	<base>
```

- `state` — exactamente una línea, siempre la primera. `mode` es
  `whole` \| `step` \| `walk`. `walkthrough` es `none` \| `applied` \| `degraded`
  (siempre `none` en modo step, porque ahí el campo es posicional).
  `position`/`total`/`recorded`/`current` aparecen sólo con cursor (modo
  `step`/`walk`); `current` es un SHA corto en step, un path en walk. `total` es
  el total vigente, derivado en el momento; `recorded` es el registrado al
  iniciar la review — difieren cuando la base se movió, aunque el cursor siga en
  rango. `essential` (`1`/`0`) aparece sólo en modo walk.
- `finish` — sólo mientras un `git review finish` está **sin completar**
  en esta rama de review: su salida está en otro checkout y `finish --resume` cierra la sesión (`state` es siempre `conflict` acá; un cierre completo
  ya sacó a `HEAD` de `review/*`, así que `status` nunca lo ve — usá `list` para
  eso). `onto` es `1` si el finish usó `--onto-source`, `0` si no. Se omite el
  registro entero cuando no hay ningún cierre en curso. Con este registro
  presente, el consumidor no debe ofrecer navegación por la secuencia.
- `draft` — cero o uno: está exactamente cuando esta review lee **tu propio**
  borrador de walkthrough y no el del autor del PR, que es la misma condición que
  marca el `walk (draft)` legible. `<path>` es la ruta absoluta de ese borrador,
  ya resuelta — el cliente la abre y nunca arma una. Los borradores sueltos, sin
  review propia, no se reportan acá: eso es
  [`config --porcelain`](#git-review-config).
- `entry` — cero o más. En step/walk, uno por posición en el orden de lectura
  (paths de walk o commits de step, el mismo orden que recorren `next`/`prev`),
  incluida una entrada de walk que el walkthrough no anota — se agrega al final
  del orden en vez de omitirse. En modo whole, uno por archivo que el rango
  toca — un listado, no una secuencia: `state` sigue sin
  `position`/`total`/`recorded`/`current` en whole. En modo walk los campos
  finales son `essential` (`1`/`0`) y `annotated` (`1`/`0`, `0` en un archivo
  sin entrada propia en el walkthrough — el walkthrough committeado mismo
  siempre cae en este grupo, porque nunca puede anotarse a sí mismo); en modo
  step es sólo `banked` (`1`/`0`, existe una edición bancada bajo
  `refs/review-edits/`); en modo whole ninguno de los dos grupos está presente,
  así que el registro termina en el path. Un rango vacío produce cero registros
  `entry` y sigue terminando en éxito.
- `subject` y `author` — sólo en modo step, uno de cada uno por posición, con el
  asunto del commit y su autor en la forma `Nombre <correo>`. Se emparejan con
  `entry` por `position`, nunca por orden de aparición. Un asunto puede estar
  vacío (un commit cuyo mensaje no tiene primera línea): el registro se emite
  igual, con el campo vacío, para que "sin asunto" se distinga de "este
  git-review no reporta asuntos".
- `file` — sólo en modo step: cero o más líneas del commit **actual** (el del
  cursor / `state.current`), no de todos los commits del rango. Cada línea es
  `file<TAB>position<TAB>path` con posición 1-based *dentro de ese commit* y un
  path con las mismas reglas de bytes que el resto de paths. Los clientes usan
  esta lista para dibujar el inventario de archivos del paso; abrir el diff de
  un archivo queda del lado del host (git / el editor), no en el porcelain. Un
  commit que no toca archivos emite cero líneas `file`. Walk y whole no emiten
  ninguna (en whole los paths ya van como `entry`). `state.total` sigue contando
  sólo las líneas `entry` (commits).
- `base` — sólo en modo whole, y sólo si la review tiene una base registrada: el
  ref contra el que se armó su rango. Registro único y sin posición — la base es
  de la review, no de una entrada. Sin base registrada la línea se omite entera,
  nunca se emite en blanco.

**Campos de texto libre.** `subject`, `author` y `base` llevan texto escrito por
una *persona*, no producido por git, y a diferencia de un path **puede contener
un tab literal**. De ahí la regla para estos registros —y para cualquier registro
futuro con texto libre—: el texto libre es siempre el **último campo** de su
registro, y hay a lo sumo uno por registro. Se emite byte a byte, sin escapar y
sin citar. Se lee como *"todo lo que sigue al N-ésimo tab, hasta el fin de
línea"*, no como *"el campo N-ésimo"* — un `split` por tab truncaría en silencio
un asunto que contenga uno. Por ese mismo motivo estos registros no admiten
campos nuevos al final: lo que haya que agregar va en un registro propio. Un
newline nunca puede aparecer en ellos.

Un path siempre sale exactamente como lo devuelve `git diff --name-only` (con
`core.quotePath=false`): bytes literales, sin escapar, para espacios y
caracteres no-ASCII; la cita propia de git, intacta, para el caso raro de un
path con `"` o `\`. El límite de campo siempre es el tab, nunca el espacio — un
path de git nunca contiene un tab literal.

</details>

<details>
<summary><code>git review list</code></summary>

Muestra *todas* las ramas `review/*` en curso a la vez (con su PR de origen, modo
y posición `[k/N]` para reviews `--step` y walk). Las reviews pausadas con
`git review save` también aparecen, bajo `saved`. La rama en la que estás parado
se marca con un `*`.

Las ramas `review-fixes/*` que dejó un `finish` van al final, bajo `fixes`, con
lo que git puede decir de cada una: `nothing committed on it` (sigue apuntando
donde la creó el `finish`, así que no contiene nada tuyo — `finish` *stagea* tus
ediciones, no las commitea), `already in the base`, o `has commits the base does
not have`. Se descarta una con `git review clean --fixes-only <rama>`.

- `--porcelain` — inventario legible por programas, el mismo formato separado
  por tab que [`status --porcelain`](#git-review-status):

  ```
  branch	<name>	<saved>	<current>	<orphan>[	<mode>[	<position>	<total>]]
  branch-draft	<name>
  finish	<branch>	pending|conflict	<onto>
  fixes	<name>	<current>	<session>	empty|merged|unmerged|unknown
  ```

  `branch-draft` va detrás de su fila `branch`, cero o una vez por fila, cuando esa
  review carga un borrador de walkthrough — la misma condición que el sufijo
  `(draft)` de la salida legible, en **todos** los modos y no sólo en walk, y
  sobre custodia (el archivo existe) y no sobre qué se está leyendo. Es un
  registro propio y no un campo porque `branch` termina en dos campos opcionales
  que se omiten juntos, así que un sexto campo no se podría distinguir de
  `position`.

  `saved`, `current` y `orphan` son `1`/`0` (`orphan` significa que la rama no
  tiene metadata de review — hecha a mano, o dejada por un comando que murió
  antes de escribirla). Cuando `orphan` es `1` no hay `mode`/`position`/`total`
  que reportar. `position` y `total` son los valores registrados al iniciar la
  review, no re-derivados — para los números vigentes y derivados de una review
  puntual, corré `status --porcelain` parado en ella. Cualquiera de los dos
  campos se omite, nunca se rellena con el `?` que usa la salida humana, si la
  clave de config correspondiente falta. Sale con `0` incluso con el inventario
  vacío (que no haya reviews no es un error); `1` sólo si corre fuera de un
  repositorio git.

  Se emite una línea `fixes` por cada rama `review-fixes/<x>` que exista, detrás
  de todos los registros `branch`. `current` es `1` si es la rama en la que estás
  parado (la única que `clean` nunca va a borrar). `session` es `1` si `review/<x>`
  todavía existe, que es lo que separa un `clean <x>` alcanzando con necesitar
  `--fixes-only` para no llevarse la sesión. El último campo contesta cuánto
  trabajo tuyo cuesta descartarla:

  | estado     | significado                                                                  |
  |------------|------------------------------------------------------------------------------|
  | `empty`    | la punta sigue siendo la de su rama de origen — nunca commiteaste nada encima |
  | `merged`   | contenida en `reviewworkflow.base`                                            |
  | `unmerged` | tiene commits que la base no tiene                                            |
  | `unknown`  | no hay `reviewworkflow.base` utilizable, así que no hay contra qué comparar   |

  `empty` se pregunta primero y sin mirar la base: una rama de fixes intacta está
  parada en la punta del PR, que la base normalmente *no* contiene, así que el
  test de merged por sí solo la reportaría como trabajo a punto de perderse
  cuando no hay ninguno.
  Se emite una línea `finish` por cada `review/<x>` con un cierre sin resolver:
  `pending` tras un finish completo que aún espera confirmación/aborto (las
  ediciones están en `review-fixes/<x>` o en la rama del PR; `HEAD` puede haber
  salido ya de `review/*`), y `conflict` cuando un finish se detuvo antes de
  cerrar la sesión. `onto` es `1` si ese finish usó `--onto-source`, `0` si no. Se
  empareja con la fila `branch` del mismo nombre. Las reviews sin cierre en
  curso no emiten registro `finish`.

</details>

<details>
<summary><code>git review save</code> / <code>git review continue</code></summary>

`git review save` te deja apartar una review y retomarla después. Convierte la
`review/<rama>` actual en `review-saved/<rama>` y te devuelve a la rama o al
commit separado de inicio, con todo lo necesario para retomar donde lo dejaste:

- En modo PR completo, el diff del PR staged y tus ediciones sin commitear.
- En modo walk, lo mismo, más el cursor de lectura — `git review continue` te deja
  de vuelta en la entrada exacta en la que estabas.
- En modo `--step`, el diff del PR staged, tus correcciones y la posición de
  lectura. En sesiones anteriores con carpetas por paso, Save también archiva
  sus correcciones en `refs/review-saved-edits/`.

Continue restaura las correcciones de archivos ordinarios en el working tree.
Los cambios de puntero y las transiciones entre submódulos y rutas ordinarias
se restauran en el índice sin mover los checkouts hijos. Al capturar ediciones,
un puntero staged que difiere del commit revisado tiene prioridad.

Si la rama de regreso está activa en otro worktree, Save deja la review como
está. Cambiá ese worktree a otra rama y volvé a intentar.

Save y Continue reservan el destino antes de copiar las refs de ediciones o el
borrador. Una rama llamada `review-saved` o `review` puede bloquear el destino
correspondiente. La colisión conserva el checkout, el índice y los datos de la
review original. Continue también restaura el checkout tras un fallo al cambiar
de rama o aplicar las correcciones cuando puede hacerlo sin pisar cambios. Una
interrupción posterior puede dejar visibles el original y el destino. Las refs
de ediciones y el borrador de origen se liberan cuando el destino toma custodia.

`git review continue` convierte `review-saved/<rama>` de nuevo en la
`review/<rama>` activa y restaura ese estado exacto — en modo `--step` te deja de
vuelta en el mismo commit, con `git review next` / `git review prev` funcionando
como antes. Sin argumento retoma la única review guardada, o las lista si hay más
de una; nombrá una rama para elegir cuál.

Sin `--porcelain`, Continue conserva la salida humana. Con la opción, devuelve
el status completo resultante entre los registros `continue-state 1` y
`continue-state complete`. Una reanudación aislada incluye `review-checkout`
dentro de ese sobre. Un fallo del informe final conserva la reanudación exitosa
y la ruta del checkout, y omite el marcador final. Los clientes refrescan sin
repetir la operación.
`list --porcelain` anuncia `capability continue-state` y un `continue-guard`
opaco cuando hay reviews guardadas. Pasá ese token como
`git review --expect-state <token> continue --porcelain <rama>` para validar el
inventario mostrado y la rama actual dentro de la operación. Una diferencia sale
con código 4 antes de los efectos; siguen vigentes las guardas de custodia y
working tree.

Ambas operaciones vuelven a comprobar y transfieren la custodia de comentarios
antes de crear una rama o cambiar el índice o el checkout. Si la transferencia
falla, la sesión original y cualquier candidato de recuperación quedan
disponibles. Podés reintentar cuando se resuelva la causa del fallo.

Si el código ya quedó staged y falla la entrega de comentarios Shared, conserva el
código y los comentarios pendientes para reintentar sólo la entrega.

Empezar un `git review start` nuevo sobre una rama que ya tiene una review
guardada se rechaza, para que no pierdas la pausada sin querer — retomala o
descartala con `git review forget --saved` primero.

</details>

<details>
<summary id="git-review-config"><code>git review config</code></summary>

Lee o escribe la configuración propia de git-review-workflow — la base contra la
que se arma el rango de una review completa, y el remoto del que se trae la
copia a revisar. Espeja `git config` a propósito: clave sola lee, clave más valor
escribe. Válido en cualquier repositorio git, con o sin review activa (no hay
exit `2`).

```
git review config                         # config efectiva, para leer
git review config <clave>                 # una clave (base | remote)
git review config <clave> <valor>         # fija <clave>
git review config --unset <clave>         # borra <clave>
git review config --porcelain [<rama>]    # legible por máquina + candidatas
```

- `base` — el commit-ish contra el que se arma el rango. Sin default de producto:
  una review completa sin ella falla y pide configurarla. Es el mismo valor que
  `git config reviewworkflow.base` (la clave cruda queda como detalle de
  implementación).
- `remote` — de dónde se traen las reviews (default `origin`).
- `--porcelain` — registros separados por tab para scripts y el panel del
  editor:

  ```
  config	<clave>	<valor>
  candidate	<name>	remote|local	<current>
  draft	<src>	<path>	<annotated>	<total>	<source>	<range>
  delta	<rama>	<tip>	remote|local
  offer	<layout>	recommended|available[	<covered>	<total>]
  ```

  Con una `<rama>`, `offer` lista las formas de leerla, los mismos registros que
  imprime `start --prepare`: `walk`, `keys`, `draft`, `draft-resume`,
  `draft-update`, `step` y `whole`. `walk` es `recommended` sólo cuando su
  walkthrough anota al menos cuatro de cada cinco archivos que podría, y trae la
  cuenta: `<covered>` archivos con entrada sobre `<total>` fuera de `.review/`.
  Por debajo de eso es `available`, y al lado se ofrece `draft`. Un walkthrough
  que es igual donde empieza el PR no es de este PR, y no da ninguna oferta
  `walk` ni `keys`.

  Una clave sin valor efectivo omite su línea `config` entera (así `base` no
  aparece hasta configurarla; `remote` siempre está). `candidate` lista cada
  rama elegible para empezar una review; `current` es `1`/`0`. Con una
  `<rama>` opcional también emite filas `delta` si esa rama tiene un
  marcador `--delta` previo — cero, una o dos: las reviews remotas y locales
  guardan markers separados, y cada eje presente emite su fila (`origin` es
  `remote` o `local`).
  `draft` lista todos los borradores de walkthrough que empezaste y no pausaste,
  un registro por cada uno, **con y sin argumento de rama** — un borrador es un
  hecho del working tree, no de la rama que consultaste. `<path>` es absoluta y
  ya resuelta, así que el cliente la abre y nunca la arma;
  `<annotated>`/`<total>` es el avance contado sobre el archivo: una unidad por
  encabezado de entrada más la sección `## Heads-up` cuando tiene algo escrito,
  así que un esqueleto recién generado sobre N archivos es `0/N+1`. Borrar la
  sección entera es legal, y ahí el total baja en vez de quedar fuera de
  alcance. `<annotated> == <total>` dice que no queda ningún placeholder de los
  que `--build` rechaza — sigue sin prometer que `--build` vaya a pasar, porque
  el rango pudo haber derivado por debajo. `<source>` (`remote` \| `local` \|
  `offline`) y `<range>`
  (`full` \| `delta`) son los flags con los que se generó el borrador, leídos de
  su bloque de instrucciones, y valen `unknown` si ese bloque se borró a mano. El
  borrador de una review pausada no aparece — no por una regla, sino porque
  `git review save` movió el archivo al namespace archivado.
- `--` termina el parseo de opciones, así un valor que empieza con `-` (un
  nombre de rama legal) no se toma como flag: `git review config base -- -foo`.

</details>

<details>
<summary><code>git review finish</code></summary>

- Por defecto — crea `review-fixes/<rama>` sobre el tip del PR con tus ediciones
  staged, para que las revises y commitees vos. Si no hiciste ediciones, la rama
  se crea igual (en el tip, sin nada staged) para que la sesión se cierre del
  mismo modo — `git review finish --abort` la deshace, o `git review clean`
  tira el leftover.
- `--onto-source` deja tus ediciones staged sobre la rama local del PR. Si falta, la crea en el commit revisado. Si existe, tiene que apuntar a ese commit. La rama que crea sigue a la remota cuando hay una ref de seguimiento.
- `--update-source` avanza la rama local del PR al commit revisado cuando admite un fast-forward y deja ahí tus ediciones staged. Undo restaura el commit local anterior si la rama y las ediciones siguen como las dejó Finish.
- `--destinations --porcelain` consulta los destinos disponibles sin tocar las ediciones. Si la rama está adelantada, diverge o está en uso en otro worktree, elegí la rama separada.
- La apertura de una review, Finish, Undo (incluso con `--force`), Save,
  Cancel y la navegación por commits se detienen si el destino pisaría un
  archivo ignorado del working tree o descartaría trabajo local en un checkout
  de Git anidado. Esto incluye submódulos que un commit anterior dejó en disco.
  En Windows, la comprobación incluye las variantes de mayúsculas y minúsculas
  de caracteres fuera de ASCII y los nombres cortos que genera el sistema de
  archivos.
  Mové el archivo o checkout que bloquea el cambio, o preservá los cambios en
  el repositorio anidado, y volvé a intentar. Al actualizar la rama del PR, un
  hook de checkout puede crear una colisión durante Finish y Undo sigue
  disponible.
- Cuando un submódulo pasa a ser un directorio común, podés revisar y editar
  los archivos que el padre ya rastrea como cualquier otro archivo del padre.
  Los checkouts que queden en disco conservan sus cambios staged y protegen
  sus archivos locales fuera de esas rutas. Cuando el padre deja de rastrear
  un archivo, el checkout retenido más cercano lo restaura desde su propio
  índice si Git todavía no lo restauró y la ruta sigue libre. Esto también
  funciona cuando ninguno de los dos commits tiene el gitlink y cuando Git
  elimina directorios vacíos. Si un archivo abierto del hijo cambia durante
  el traspaso, el comando indica dónde quedó la copia de recuperación, en
  un directorio ignorado junto a la ruta original.
- Los snapshots de la review capturan los cambios en rutas que el padre ya
  rastrea y los archivos nuevos del padre. Para incluir un submódulo nuevo,
  agregá su gitlink al índice explícitamente con Git. Finish aislado conserva
  los gitlinks del índice con cualquier formato de diff de submódulos.
- Si la rama remota tiene commits que la review no cubrió, un finish en este
  checkout dice cuántos, según tu último fetch. Commiteá tus ediciones antes de
  traerlos.
- Commiteá tus ediciones antes de cambiar de rama: Git se lleva las que no estén
  commiteadas.
- Después de `--workspace`, este checkout sigue en la review con todo el PR staged.
  Cambiar de rama acá se llevaría esos cambios. Salí con
  `git review clean --keep-fixes <rama>`, o reabrí la review con `--abort`.
- En cualquiera de los dos casos el resultado queda local — revisalo y pusheá a
  mano cuando estés listo.
- `--resume` — completa un finish que ya dejó tu código staged y se detuvo antes
  de entregar Shared o de cerrar la sesión. No vuelve a extraer el código.
- `--abort` — deshace el último finish y te devuelve a `review/<rama>` justo donde
  estabas editando, igual que `git merge --abort` revierte un merge. Se niega si
  cambiaste la rama del finish desde entonces, para que no pierdas trabajo; agregá
  `--force` para descartar esos cambios y abortar de todas formas. Si otro
  worktree tiene abierta la rama de review, liberala y volvé a intentar. Undo
  conserva la entrega de Shared en el índice y las notas publicadas si Git
  rechaza ese checkout.
- Se niega sobre un `git review compare` de solo lectura — no hay una rama
  escribible a la cual devolver tus ediciones.

</details>

<details>
<summary><code>git review preview</code></summary>

Muestra las ediciones que hiciste hasta ahora — el mismo diff que `git review
finish` extraería, tus ediciones sobre el tip del PR — pero **nunca commitea,
nunca cambia de rama y nunca toca tu árbol de trabajo ni el índice**, así volvés
directo a editar donde lo dejaste. Pensalo como "¿qué me daría `finish` ahora
mismo?".

- `--stat` — muestra un resumen tipo diffstat en lugar del diff completo.

</details>

<details>
<summary><code>git review abort</code></summary>

Cancela la review actual en un paso. Te devuelve a la rama o al commit separado
de inicio y borra `review/<rama>` y sus ediciones bancadas. Como la review se
canceló (no se completó), vuelve el marcador de `--delta` a tu última review
real, así un `--delta` posterior no se saltea commits que nunca revisaste.

</details>

<details>
<summary><code>git review clean</code></summary>

- Sin `<rama>`, borra todos los leftovers que correspondan (`review/*` y, por
  defecto, `review-fixes/*`).
- `--keep-fixes` — borra solo `review/*` (el undo del finish / leftover de la
  sesión) y deja `review-fixes/*`. Útil después de un `finish` exitoso cuando
  querés soltar el punto de undo y quedarte con las edits staged.
- `--fixes-only` — su espejo: borra solo `review-fixes/*` y deja la sesión de
  review en pie, hasta los edit refs bancados, el punto de undo del finish y los
  marcadores de `--delta`. Para cuando terminaste con las ediciones que extrajo
  un `finish` —commiteadas y pusheadas, o no valen la pena— pero todavía querés
  poder hacer `git review finish --abort`. Pasar los dos flags es un error.
- Omite la rama actual salvo al aceptar un cierre aislado completado con
  `--keep-fixes <rama>`. Si el checkout de salida no está disponible,
  restauralo antes de aceptar. Para una salida independiente,
  `git review finish --abort` puede reabrir la review para volver a entregarla.
- También descarta los edit refs bancados commit-a-commit y los registros de
  undo del finish (incluido el flag `reviewresume` de una versión anterior), incluso cuando
  no queda ninguna rama de review.
- Revierte el marcador de `--delta` al borrar un `review/*` **incompleto** (igual
  que `git review abort`). Un finish completado conserva el marcador. Borrá
  marcadores a mano con `git review forget --delta`.
- Deja intactas las reviews guardadas (`review-saved/*`) — para descartar una usá
  `git review forget --saved`.
- Deja intactos también tus borradores de walkthrough, por la misma razón: los
  escribiste a mano y sobreviven a la review para la que los escribiste. Para
  borrar uno, `git review forget --draft`.

</details>

<details>
<summary><code>git review forget --delta</code></summary>

Descarta el tip de la última review que usa `--delta`. Las reviews completadas
conservan ese marcador a través de `git review clean`; usá este comando cuando
quieras olvidarlo vos.

- `<rama>` — olvidar el/los marcador(es) de una rama de origen: el remoto y el de
  `--local` si existe.
- `--all` — olvidar todos los marcadores (no toca `reviewworkflow.base`).
- `--stale` — olvida los marcadores cuya ref de origen ya no existe. Contrasta
  los marcadores remotos con las refs del remoto configurado y aplica el
  mismo mapeo de refspecs que Start. Contrasta los marcadores de `--local`
  con las ramas locales. Mantiene las refs de seguimiento tal como están.
  Si falla la consulta remota, conserva todos los marcadores.
- `--dry-run` — con `--stale`, lista lo que olvidaría sin hacerlo. Se rechaza con
  los otros modos, donde el objetivo ya es explícito.

</details>

<details>
<summary><code>git review forget --saved</code></summary>

Descarta una review apartada con `git review save`: borra `review-saved/<rama>`,
sus ediciones bancadas y su metadata. Como una review guardada quedó pausada (no
completada), también vuelve el marcador de `--delta` a tu última review real, igual
que hace `git review abort`.

- `<rama>` — descartar la review guardada de una rama de origen.
- `--all` — descartar todas las reviews guardadas.
- `--dry-run` — listar lo que se descartaría sin descartarlo.

</details>

<details>
<summary><code>git review forget --draft</code></summary>

Borra un walkthrough que escribiste para el PR de otra persona con
[`git review walkthrough draft`](#git-review-walkthrough). `git review clean`
nunca los toca —son prosa que escribiste a mano, y una re-review de la rama los
vuelve a leer—, así que este es el comando para tirar uno.

- `<rama>` — borrar el borrador escrito para una rama.
- `--all` — borrar todos los borradores, más los que hayan quedado archivados
  por una review pausada que ya no existe (una cuya `review-saved/<rama>`
  borraste a mano): a esos no los alcanza ningún otro comando.
- `--reviewed` — borrar sólo los que ya cumplieron: los escritos contra un tip
  que tu última review completa de esa rama cubrió. Es la escoba de los que no
  podés nombrar —un borrador se deletrea por su rama, y después de unas cuantas
  reviews nadie recuerda cuáles todavía guardan prosa—. El borrador que una
  review viva está leyendo se saltea y se nombra en vez de borrarse: pedirlo por
  nombre está bien, que pase adentro de un barrido que no enumeraste no.
- `--dry-run` — listar lo que se borraría sin borrarlo.
- Borrar el borrador de una review que sigue viva está permitido (volver al orden
  del autor es algo legítimo de querer) y nombra la review que lo estaba leyendo
  —incluida una review de `git review compare`, que lee un borrador archivado bajo
  un nombre distinto del suyo.
- Toma un nombre de rama, y rechaza cualquier cosa que no lo sea.
- Un borrador que viajó con una review pausada es de esa review, y se va con ella
  con `git review forget --saved`.

</details>

## Configurar la rama base

La rama base es donde se integran los PRs (`develop`, `main`, `master`, …) y
varía por equipo, así que no hay default — configurala una vez por repositorio,
como se muestra en [Inicio rápido](#inicio-rápido):

```sh
git config reviewworkflow.base develop
```

<details>
<summary>Orden de resolución, y configurar el remoto</summary>

Orden de resolución: argumento posicional `base` (o `--base <base>`) →
`reviewworkflow.base`. Si no hay ninguno, una review completa falla y te pide que
la configures. La base es cualquier commit-ish — una rama, un tag (`v1.0`) o un
commit — no solo un nombre de rama.

### Configurar el remoto

Por defecto los comandos hacen fetch y push contra `origin`. Si revisás un
repositorio que no es tuyo (un `upstream` con tu `origin` como fork, por
ejemplo), apuntá el flujo a ese remoto:

```sh
git config reviewworkflow.remote upstream
```

Afecta a `git review start` y `git review forget --delta --stale`. Una review
`--offline` ignora el remoto por completo; `--local` todavía lo usa para
resolver la base.

### Silenciar las notas que ofrecen un comando

Varias notas terminan nombrando el comando que hace lo que sigue — `use --local
to review what you have checked out`, `then run git review walkthrough
draft --build`, `no authoring guide. Create one with: …`. En una terminal ese
nombre *es* la respuesta. Donde ya hay un botón que lo corre, es ruido sobre un
control que está en pantalla:

```sh
git config reviewworkflow.advice false
```

Eso deja todas las notas que dicen qué *pasó* — una entrada que el PR ya no
cambia, una rama que difiere de la que tenés checkouteada, un cursor que se
movió — y saca las que quien tiene su propia interfaz no necesita: las ofertas
de un comando, y el estado que ya viaja como registro porcelain (qué guía de
autoría está en vigor, que tu borrador tapa el walkthrough del autor).

`GIT_REVIEW_ADVICE=0` en el entorno hace lo mismo para una invocación y gana
sobre la config, como los knobs de git. Sin definir significa encendido, así que
una terminal conserva todas las notas de siempre. Las extensiones de editor
setean la variable por su cuenta —ellas tienen los botones—, así que ahí no hay
nada que configurar.

### Es por repositorio por diseño

Tanto `reviewworkflow.base` como `reviewworkflow.remote` son simples claves de
`git config`, así que se guardan **por repositorio** (en el `.git/config` de cada
uno). No hay perfiles ni un archivo de config compartido: cada repositorio en el
que trabajás mantiene su propia base y su propio remoto de forma independiente, y
nunca se mezclan entre sí:

```sh
# repo A: los PRs se integran en main, traídos desde origin (el default)
cd ~/proyecto-a && git config reviewworkflow.base main

# repo B: los PRs se integran en develop, revisados desde un upstream ajeno
cd ~/proyecto-b
git config reviewworkflow.base develop
git config reviewworkflow.remote upstream
```

Lo mismo aplica a los marcadores de `--delta`: también viven en la config de cada
repo. Si querés un valor de respaldo para *todos* tus repos, configuralo de forma
global (`git config --global reviewworkflow.base main`); un valor por repo lo
sobrescribe, y un argumento posicional `base` sobrescribe a ambos.

</details>

## Flujo típico

```sh
git config reviewworkflow.base develop      # una vez por repo

# Lado autor: shippear un walkthrough de lectura con el PR (a menudo escrito
# por un agente de IA como autor), curando el orden en que conviene leer los
# archivos y un porqué en cada uno:
git review walkthrough init                  # esqueleto de cada archivo cambiado
# ...completar el orden, un porqué en cada uno, el heads-up y los marcadores > key...
git review walkthrough build                 # ordenar, renumerar y validar
git add .review/walkthrough.md && git commit # viaja con el PR

# Lado reviewer: no hay nada especial que correr — un PR que trae un
# walkthrough se detecta solo:
git review start feature/login              # heads-up + entrada 1; entra en modo walk
# ...leer la primera entrada y su porqué, editar inline si querés, correr tests...
git review next                              # pasar a la siguiente entrada
git review next                              # ...hasta recorrer todo el orden...
git review finish                            # extraer tus ediciones a review-fixes/feature/login
git diff --cached && git commit -m "address review comments"
git review clean feature/login              # limpiar

# Re-revisar después de que el autor pushea más commits:
git review start feature/login --delta       # solo los commits nuevos
git review start feature/login --delta --step  # ...y recorrerlos de a uno

# O recorrer el PR commit por commit desde el principio:
git review start feature/login --step        # arrancar en el primer commit
git review next                              # leer el siguiente commit
git review next                              # ...hasta "no more commits"
git review finish                            # recoger tus cambios sobre el PR completo

# Elegir un commit de inicio explícito:
git review start feature/login --from a1b2c3d

# Revisar la rama en la que ya estás (omitiendo el nombre):
git switch feature/login && git review start         # contra la base configurada
git review start --base develop                       # ...o contra una base explícita

# Comparar contra un tag en vez de una rama:
git review start feature/login v1.0

# Comparar dos releases en modo lectura:
git review compare v1.0 v2.0

# Revisar tu propia rama local antes de pushear, contra la base de origin:
git review start feature/login --local

# Lo mismo, pero sin acceso a la red:
git review start feature/login --offline
```

<details>
<summary>¿El PR no tiene walkthrough? Generá el tuyo, solo para esta review</summary>

Este es un buen lugar para delegarle a un agente de IA el paso de "completar
el orden y los porqués" en vez de hacerlo a mano: todavía no leíste el PR, así
que curar el orden de lectura vos mismo es circular — un agente que lee todo
el diff puede escribir ese orden antes de que mires un solo archivo.

```sh
# No hace falta que el equipo se suba: escribí tu propio orden de lectura para
# cualquier PR que estés revisando. Vive fuera del working tree — no hay nada
# que stagear, commitear ni deshacer — y start lo lee en lugar del walkthrough
# del PR (si trae uno):
git review walkthrough draft feature/login
# ...completar el orden y un porqué en cada uno (o apuntarle un agente al diff)...
git review walkthrough draft --build feature/login
git review start feature/login               # recorre tu orden; status dice walk (draft)
# ...leer, editar, finish o abort como siempre...
# El borrador sobrevive a clean/abort — borralo solo cuando quieras:
# git review forget --draft feature/login
```

Mirá [`git review walkthrough`](#git-review-walkthrough) → *Escribir uno para
el PR de otra persona* para precedencia, ediciones a mitad de review, y cómo
`save`/`continue` llevan el borrador con una review pausada.

</details>


Para la custodia de buffers de los clientes, `comments status --all --porcelain`
incluye los contextos retenidos aunque haya una review activa. Es incompatible
con `--context`. El registro `comments-owner` informa contexto, origen y rama
custodia (o campo vacío si ninguna sesión lo reclama); ni labels ni rutas son
claves de custodia.
La etiqueta de `comments-context` nombra la rama de origen, también en resultados
retenidos tras Finish o una comparación guardada, aunque esa rama ya no exista.
