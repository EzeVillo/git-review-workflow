# Contributing to the VS Code extension

This covers working *on* the extension. For what it does and how to use it, see
the [README](README.md); for the CLI and the workflow itself, the
[project README](../README.md) and [CONTRIBUTING.md](../CONTRIBUTING.md) at the
root.

## The CLI is the only source of truth

The extension never derives review state on its own. Everything it shows comes
from re-invoking `git review status --porcelain` / `--why` / `list --porcelain`
and reading the result — it does not read git config, refs or branches to work
out the mode, the position or the sequence, and it does not write config, move
refs or touch the index to change them.

The rule that follows from that, and the one to remember when adding anything
here: **if the panel needs something the CLI does not report, it gets added to
the CLI.** Never to the extension. A value this side could compute from the
repository is still a second source of truth, and the moment the two disagree
the panel is lying about a review the reviewer is trusting it with.

`../specs/002-extension-vscode/` has the original design;
`../specs/005-ciclo-review-panel/` adds the lifecycle; and
`../specs/006-superficie-panel-completa/contracts/cli-invocation.md` is the
current closed list of what the extension may invoke (including housekeeping,
preview, compare, and walkthrough).

One thing that list does not yet settle: the panel shells out to git directly to
build the file list behind a multi-file diff — `readCommitChanges` for a commit
in step, `readRangeChanges` for the range in whole, both in
`src/commands/openEntry.ts`. Neither derives anything about the review: the
commit id comes from the CLI, `HEAD` on a review branch is the merge-base by
construction, and git is only asked which files are on each side so the diff
knows what to open. But they are direct git calls in a codebase whose whole
point is not making them, and no spec covers them either way. Left as is on
purpose, to be decided.

The one thing the extension does keep between sessions is which file you last
opened from whole's list, per review branch, in the host's `workspaceState`
(`LAST_OPENED_KEY` in `src/extension.ts`). That is not review state and does not
compete with the CLI for it: whole has no cursor and there is no verb to ask,
so where you had got to is only ever known by the editor that opened the diff.
It is stored by path, and the model drops it when that path is no longer in the
range — the mark can only ever point at a row the CLI just reported.

## Developing

```sh
npm install
npm run watch      # esbuild in watch mode
```

### Running it in a real editor

Open this folder in VS Code and press F5 (the *Run Extension* launch
configuration) to launch an Extension Development Host — a second window with
the extension loaded from this checkout. Changes need a reload of that window
(*Developer: Reload Window*), not a restart.

The panel only has something to show inside a repository with an active review.
The sandbox builds a throwaway pull request to open there:

```sh
../tests/sandbox.sh                 # prints where it built the repo
git -C <sandbox>/work review start feature/checkout
```

It also builds one branch per state the panel can reach but a single well-formed
pull request never shows — start `feature/notifications` for the unannotated
entries that close a reading order, `feature/telemetry` for whole mode,
`feature/legacy` for the degraded note — plus a completed finish with undo
still available (`feature/shipping` → `review-fixes/…`, panel
`finish-pending`) and a finish stopped mid-conflict (`feature/conflict`,
panel `finish-conflict`), and leaves three saved reviews on `develop`, which
is the empty state's inventory: one row offering `Continue`, and two that
explain why they cannot. On `develop` the panel also shows a finish-pending
screen for `feature/shipping` (*Clean* / *Undo finish*; Start lives on the
Command Palette if you need another PR). The mid-conflict branch appears as
an active leftover with a `?` hover — switch to `review/feature/conflict`
for the conflict banner. The script prints the whole map when it finishes.

Its empty twin, `../tests/sandbox-min.sh`, is the other half of the picture: two branches, no
walkthrough and no configured base, which is the only way to open the panel on its setup screen and
walk the flow forward the way a new user meets it.

Then open `<sandbox>/work` in the development host. Note that the host inherits
the `PATH` of the VS Code that launched it, not the one `env.sh` sets up inside
the sandbox: either install this checkout (`../install.sh`) or point the
`gitReview.path` setting at `bin/git-review` (`bin/git-review.exe` on Windows),
which the sandbox compiles and `cli/build.sh` updates.

### Previewing the panel

```sh
npm run preview        # writes out/preview/index.html and prints its file:// URL
npm run preview:watch  # regenerates on save; reload the browser
```

Renders the panel's states side by side in a browser — walk, step, whole,
loading and the empty states — at sidebar width, with a switch for the dark,
light and high-contrast themes. It's the real `panelHtml()` fed by
`parsePorcelain()` + `buildPanelModel()` over sample porcelain output, so it
follows the source with nothing to keep in sync by hand; edit
`preview/fixtures.ts` to add a state.

Three things it can't show: the buttons have no extension behind them; the
theme variables in `preview/build.ts` are an approximation of VS Code's, not
the ones your editor resolves (a `--vscode-*` variable the panel starts using
has to be added there too, or it will look wrong in the preview and fine in the
editor); and the `loading` pane is that state held still — the timing around it
(the delay before the skeleton appears, the cap on a slow `--why`) only happens
while navigating. For anything beyond the render, use F5.

## Testing

```sh
npm run test:unit      # pure functions, no VS Code host
test/run-docker.sh     # integration, in a Linux container
```

Unit tests are pure functions and run anywhere in milliseconds. **The
integration suite runs in the container** — like the CLI's bats suite, and for
the same reason. It shells out to a real `git review` for every fixture and
every panel refresh, each verb costs a dozen processes, and a process costs
about 50ms on Windows against 1ms on Linux (`CreateProcess`, the DLL loads and
the antivirus scan). The whole suite takes 38 seconds in the container against
16 minutes natively on Windows — the same 66 tests, passing either way. CI still
runs it on real Ubuntu, macOS and Windows runners, so this skips no coverage.

```sh
test/run-docker.sh                     # the whole suite
test/run-docker.sh open-entry          # specs whose path matches
MOCHA_GREP='opens the diff' test/run-docker.sh
test/run-docker.sh -- sh               # a shell inside the container
```

The first run builds the image ([`test/Dockerfile`](test/Dockerfile): node, git,
xvfb and Electron's shared libraries) and downloads a VS Code. After that,
`node_modules`, that download and the npm cache live in named volumes, so a run
is only the suite. To start from scratch:

```sh
docker volume rm grv-vscode-node-modules grv-vscode-test-cache grv-vscode-npm-cache
```

`npm run test:integration` still runs the suite directly, which is what CI
invokes and what the container runs internally. Reach for it when you need the
editor on your own machine — a screenshot, a debugger, a platform-specific
failure — knowing it will be slow on Windows. It needs **Node 22 or newer**:
`@vscode/test-electron` 3.x asks for it, and 3.x is the first release that
locates the macOS binary through the app bundle's `Info.plist` instead of the
historical `Contents/MacOS/Electron` — a name VS Code renamed to `Code` in 1.110
and stopped shipping a symlink for, which fails on macOS alone with
`spawn .../Contents/MacOS/Electron ENOENT`. On Linux without a display, run it
under `xvfb-run -a`.

En CI, la integración corre en un grupo Linux, uno macOS y dos Windows, con
tiempos medidos por sistema: preparar cada job cuesta unos dos minutos en
Windows, así que más grupos sólo alargan la cola. Los dos archivos Windows más costosos tienen casos independientes y se
seleccionan por título; los demás conservan su ejecución completa. Mocha
mantiene el orden original y ejecuta sus hooks alrededor de los casos elegidos.
Para reproducir un grupo desde este directorio en el sistema correspondiente:

```sh
VSCODE_TEST_SHARD=1 VSCODE_TEST_SHARDS=2 npm run test:integration
```

Las dos variables son obligatorias juntas; sin ellas se ejecuta la suite
completa. `MOCHA_FILE` y `MOCHA_GREP` conservan su uso de diagnóstico. El selector
y su perfil viven en `../scripts/ci-shards.cjs` y
`../.github/ci/test-timings.json`. CI comprueba cobertura completa y publica
las estimaciones; no falla ni cancela tests por superar un objetivo de duración.

Whichever way you run them, the tests resolve the `git review` in this checkout:
`runTests.ts` puts `../bin` at the front of the `PATH` it hands to the test
host, so both the fixtures and the extension under test find it there — no
`../install.sh` needed, and a CLI installed elsewhere on your `PATH` cannot
shadow the tree you are testing. The container has to defend that: it sets
`VSCODE_CLI=1`, because otherwise VS Code resolves a login shell's environment
and replaces its own with it, dropping that `PATH` and leaving every test
failing as `cli-missing`.

They also load the extension from `dist/`, which they rebuild first
(`pretest:integration`) whether you run them on their own or through `npm test`,
so a green run is always about the code you have now.

Two of the specs open editor tabs and are flaky on Windows for reasons that have
nothing to do with the extension — the container takes them out of the picture,
but the Windows runner still hits them. Before chasing a *"no se abrió ningún
tab"* there, re-run the suite on an unmodified checkout to see whether it was
already failing.

## Packaging

Bump the extension version (stamps `package.json` and the package's own entries
in `package-lock.json` so they cannot drift — same idea as the CLI's root
`./bump-version.sh`) before packaging:

```sh
./bump-version.sh X.Y.Z   # from this directory
# or from the monorepo root: ./vscode-extension/bump-version.sh X.Y.Z
# then move Unreleased notes under ## [X.Y.Z] in CHANGELOG.md
npm run package           # esbuild --production, then vsce package
```

Produces a `.vsix` you can install with
`code --install-extension git-review-workflow-<version>.vsix`.

Pushing the matching tag publishes the same VSIX to the VS Code Marketplace and
to Open VSX (see [Open VSX](#open-vsx) below), and attaches it to a non-latest
GitHub Release:

```sh
git tag vscode-vX.Y.Z
git push origin vscode-vX.Y.Z
```

The tagged commit must already carry the bumped version and its CHANGELOG
section, and its CI on `main` must have passed: the workflow checks it first and
publishes nothing otherwise. The repository secret `VS_MARKETPLACE_TOKEN` authenticates the
Marketplace upload; it is configured in GitHub Actions and never belongs in the
checkout or a command line.

Two things travel into that package and are therefore user-facing: the
[README](README.md), which the Marketplace renders as the extension's *Details*
tab, and the [CHANGELOG](CHANGELOG.md), which it renders as *Changelog*. Keep
their links **absolute** — a relative one is rewritten against the repository
root, not against this directory, and ends up broken on the Marketplace.

### Open VSX

Cursor, Windsurf y VSCodium no instalan desde el Marketplace de Microsoft sino
desde [Open VSX](https://open-vsx.org/). Por eso `release-vscode.yml` sube el
mismo `.vsix` a los dos registros: después del Marketplace corre
`ovsx publish` (versión fijada en el workflow) con el secreto `OVSX_PAT`, y
recién entonces publica el GitHub Release. Si falta el secreto, el job falla
antes de instalar dependencias con `OVSX_PAT is not set.`

Open VSX también rechaza una versión que ya tiene. Si un reintento encuentra
la versión publicada, compara su SHA-256 con el VSIX recuperado del Release en
borrador: si coinciden, sigue; si difieren, falla sin finalizar el Release.

#### Configuración única (la hace Ezequiel)

Hay que completarla antes del próximo tag `vscode-v*`. Sin el secreto, ese
release se detiene en el chequeo; sin el reclamo aprobado, la versión puede
quedar inactiva en Open VSX.

1. **Cuenta de Open VSX.** Entrar en <https://open-vsx.org> con la cuenta de
   GitHub `EzeVillo` (ícono de cuenta, arriba a la derecha).
2. **Cuenta de Eclipse.** Crearla en
   <https://accounts.eclipse.org/user/register> y completar el campo
   *GitHub Username* con `EzeVillo`, la misma cuenta del paso anterior.
3. **Publisher Agreement.** En <https://open-vsx.org/user-settings/profile>,
   usar *Log in with Eclipse*, después *Show Publisher Agreement*, leerlo hasta
   el final y aceptar con *Agree*. Sin este acuerdo Open VSX no acepta
   publicaciones.
4. **Namespace `EzeVillo`.** Tiene que coincidir con `publisher` en
   `package.json` y existir antes del token, porque el token se limita a él.
   En <https://open-vsx.org/user-settings/namespaces>, crear el namespace
   `EzeVillo`. Quien lo crea queda como miembro, sin necesidad de token. Open VSX
   exige el Publisher Agreement del paso anterior.
5. **Token de acceso.** En <https://open-vsx.org/user-settings/tokens>,
   *Generate New Token* con una descripción como `GitHub Actions
   git-review-workflow`. Elegir `EzeVillo` en *Namespace* y marcar *Publishing
   only*: el token sólo puede publicar en ese namespace, no crear namespaces ni
   borrar extensiones. *Extension* queda vacío hasta que exista la primera
   versión. El valor se muestra una sola vez y no vence hasta que se borre.
6. **Secreto `OVSX_PAT`.** Cargar el token como secreto del repositorio, en
   *Settings → Secrets and variables → Actions*, o con `gh`, que lo pide por
   consola sin mostrarlo:

   ```powershell
   gh secret set OVSX_PAT --repo EzeVillo/git-review-workflow
   ```

7. **Reclamar el namespace y esperar la aprobación antes del primer tag.**
   Crearlo no lo hace propio. Como `EzeVillo` también es publisher en el
   Marketplace de Microsoft, Open VSX marca como riesgo alto toda versión
   publicada en un namespace homónimo sin verificar, y la versión puede quedar
   inactiva hasta que se apruebe el reclamo. Desde la página del namespace en
   <https://open-vsx.org/user-settings/namespaces>, *Claim Ownership* abre la
   plantilla del issue en `EclipseFdn/open-vsx.org`. Corresponde la *Option 1*
   («VS Code Publisher with Repo»), porque la extensión del Marketplace declara
   este repositorio, que pertenece a la misma cuenta de GitHub que hace el
   pedido. La aprobación queda registrada en ese issue (etiqueta `granted`), y
   <https://open-vsx.org/api/EzeVillo/details> pasa a responder
   `"verified":true`. La API sin `/details` puede seguir mostrando
   `"verified":false` hasta 10 minutos, porque la CDN la guarda en caché.

Para comprobarlo después del primer release, debe responder con los datos de
la extensión en vez de `Extension not found`:
<https://open-vsx.org/api/EzeVillo/git-review-workflow>.

Si un release falla en el paso de Open VSX (por ejemplo, porque faltaba el
namespace), el Release de GitHub queda en borrador. Basta con corregir la causa
y usar *Re-run failed jobs*: el Marketplace reconoce el VSIX ya subido y el
reintento publica en Open VSX ese mismo archivo.

## Comentarios de una review: desarrollo local

El compositor multilínea vive en una pestaña webview: la API pública de VS Code
no ofrece diálogos personalizados con ese formulario. Su contenido tiene ancho
acotado y se centra en el editor. Los desplegables, sus opciones, el textarea y
ambos botones usan las variables del tema; `color-scheme` también sigue los temas
claro, oscuro y de alto contraste para los controles nativos del navegador.
El explorador de comentarios usa el mismo marco centrado, con más ancho para leer,
lista y prosa desplazables, y un botón Close además de Escape. Cerrar queda
bloqueado mientras se abre un diff o se borra una entrada.

Los adaptadores consumen `comments status --porcelain` como consulta independiente;
los fallos de comments no reemplazan el estado principal. La revisión de bytes
`unreadable` bloquea escrituras sin inventar un count cero. `comments-owner`
identifica la custodia de cada sesión y `status --all` permite guardar sólo los
Markdown afectados por un descarte explícito. No se guarda código ni se usa Save All.

Cada mutación usa el lock del cliente, conserva el guard capturado antes de mover
el foco, guarda únicamente los Markdown exactos y vuelve a leer su revisión.
Un save falso, cancelado, con excepción o que deja el buffer sucio impide invocar
la CLI. El cuerpo viaja por stdin UTF-8 cerrado, separado del argv y del log.
La selección histórica usa ordinal físico y revisión; los visores leen blobs
inmutables con `GIT_NO_LAZY_FETCH=1` y no sustituyen objetos perdidos por vacío.

El fixture común es `tests/fixtures/comments/client-records.tsv`; cada cliente
comprueba todos sus tags. La matriz del canónico tiene 28 acciones (27 donde
`openAllChanges` está excluida), y los seis controles de documento no son acciones
de menú. Los escenarios y la evidencia ejecutada están en
`specs/016-comentarios-review/quickstart.md`.

Los paquetes locales de comentarios usan la CLI candidata 0.10.0. Esta excepción
está autorizada únicamente para probar el conjunto: no acredita publicación ni
habilita tags, npm, Marketplace o cambios remotos. Los smokes reales de IDE siguen
siendo necesarios antes de publicar.

Los destinos de captura provienen de `comments-capability` en `comments status
--porcelain`. Compare sólo permite Local y sus notas se conservan al cerrar o
limpiar; no existe la acción Save comments. Con un destino el formulario omite
el selector y lo envía explícitamente; con varios exige elegir en cada captura.
