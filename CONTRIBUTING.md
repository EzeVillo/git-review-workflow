# Contributing

Thanks for taking the time to contribute! Bug reports, fixes and ideas are all welcome.

For Windows setup and local testing of VS Code, the TUI, Visual Studio, and
JetBrains, see the [English guide](LOCAL-TESTING.md) or the
[Spanish guide](PRUEBAS-LOCALES.md).

Para compilar y probar VS Code, la TUI, Visual Studio o JetBrains en Windows, seguí la
[guía rápida de pruebas locales](PRUEBAS-LOCALES.md).

Two companion documents are worth knowing about: `AGENTS.md` holds the binding rules and a map of
where review state lives, and `decisiones.md` (in Spanish) records why things are the way they
are — the bug that motivated a decision and the alternative that was ruled out. Neither is required
reading to send a patch, but `decisiones.md` is the fastest way to find out what broke the last time
someone changed the thing you are about to change.

## Development

The CLI is the Go module in `cli/`. Run the checks locally before opening a pull
request:

```sh
./lint-docker.sh    # shellcheck, over the same files CI checks
./tests/run-docker.sh
(cd cli && gofmt -l . && go vet ./... && go test ./...)
```

The first two run in a container, which is the recommended way and needs nothing beyond git
and Docker; the last one needs Go:
shellcheck isn't part of any toolchain this project already needs, and the test suite is slow enough
on Windows to be worth avoiding (see
[Running the tests](#running-the-tests) below). The tools themselves work the same if you have them
installed:

```sh
shellcheck install.sh uninstall.sh web-install.sh web-uninstall.sh bump-version.sh \
  tui/bump-version.sh vscode-extension/bump-version.sh jetbrains-plugin/bump-version.sh \
  visualstudio-extension/bump-version.sh jetbrains-plugin/verification-report.sh \
  tests/sandbox.sh tests/sandbox-min.sh tests/helpers/sandbox-comments.sh \
  scripts/ci-bats.sh scripts/stage-npm.sh scripts/check-release-assets.sh \
  scripts/render-homebrew-formula.sh scripts/smoke-review.sh scripts/ci-smoke.sh \
  cli/build.sh scripts/build-linux.sh tests/run-docker.sh tests/differential/run-docker.sh tests/mutants/run-docker.sh npm/git-review \
  tests/helpers/docker-image.sh tests/helpers/coverage.sh \
  tests/differential/setup.sh tests/differential/state.sh tests/differential/steps.sh
sh cli/build.sh --test   # the suite runs bin/git-review
bats tests/
(cd tests/suite && go test -count=1 .)
```

`bin/` is build output and is not in git.

CI runs all of them on every push and pull request (see
[`.github/workflows/ci.yml`](.github/workflows/ci.yml)). Please make sure they pass before
requesting a review. The extension has its own suite and its own container — see
[`vscode-extension/CONTRIBUTING.md`](vscode-extension/CONTRIBUTING.md).

Una corrida nueva de CI cancela la anterior de la misma rama o PR, incluidos
sus jobs pendientes, para liberar capacidad para el cambio más reciente.
La agrupación usa el workflow y la referencia completa de GitHub; ramas y PR
distintos conservan sus corridas independientes.

CI conserva toda la cobertura en los tres sistemas y se reparte para que la
corrida completa termine lo antes posible, no para que cada job sea corto. La
cuenta ejecuta veinte jobs a la vez, cinco de ellos macOS: más jobs que eso
esperan, y cada uno repite su preparación. Bats usa 2 grupos Linux y 10 Windows;
la integración de VS Code, 1 y 2. La suite en Go (`tests/suite`) no se reparte:
corre entera en un job por sistema.

Todo lo de macOS corre en un solo job (`macos`), una suite después de la otra,
porque GitHub suele no tener máquinas para darle (`decisiones.md` §42). Cada paso
corre aunque uno anterior haya fallado, así una corrida los informa todos.

`scripts/ci-bats.sh` corre varios archivos Bats a la vez, uno por núcleo del
runner (`TEST_JOBS` lo cambia). Por eso cada archivo tiene que usar su propio
`HOME` y sus propios temporales, y no escribir en el checkout. Informa en vivo
qué empieza y qué termina, y al final imprime los logs completos, con los
fallidos en último lugar.

El perfil `.github/ci/test-timings.json` registra tiempos propios de cada
sistema y `scripts/ci-shards.cjs` asigna primero lo más costoso al grupo menos
cargado. Los archivos Windows más largos se cortan en bloques de casos
independientes, conservando sus hooks; los demás se ejecutan completos. Los
casos y archivos nuevos también entran, con una duración provisional.
Para comprobar el reparto:

```sh
node --test scripts/ci-shards.test.mjs
node scripts/ci-shards.cjs check
node scripts/ci-shards.cjs bats 1 10 Windows  # paths, filtros y conteos del primer grupo
TEST_SHARD=1 TEST_SHARDS=10 RUNNER_OS=Windows sh scripts/ci-bats.sh
```

Los tiempos estimados se publican como información en el resumen de CI;
superarlos no falla ni cancela pruebas. El perfil conserva la procedencia de sus
mediciones; si una suite crece, actualizar las mediciones y el reparto juntos.
La matriz y la selección conservan sus controles para no perder grupos ni casos.
El porqué está en `decisiones.md` §34. Las mediciones anteriores, con otro
objetivo, están en
[`specs/ci/2026-11-05-reparto-windows.md`](specs/ci/2026-11-05-reparto-windows.md) y
[`specs/ci/2026-11-06-presupuesto-diez-minutos.md`](specs/ci/2026-11-06-presupuesto-diez-minutos.md).

Cada resultado Bats incluye duración y salida del fallo. El lint también valida
la sintaxis con el `sh` de cada runner, incluido Bash 3.2 de macOS.

### Pointing `git review` at this checkout

`./install.sh` compiles `cli/` and installs that binary into `~/.local/bin` (or `PREFIX`).
It needs Go. An edit does not show up until you run `./install.sh` again.

`cli/build.sh` writes the binary of this machine into `bin/` without installing it:
`bin/git-review`, or `bin/git-review.exe` on Windows. `cli/build.sh --test` writes
the one that the Bats suite needs, with the fault injection that the published
binary does not have (`-tags testhooks`).

`npm link` points a global install at this checkout. The launcher reads
`npm/binaries/`, which is build output and is not in git. Stage a release build first:

```sh
cli/build.sh --all /tmp/git-review-dist
sh scripts/stage-npm.sh /tmp/git-review-dist
npm link
```

If `./install.sh` already put a binary earlier on `PATH`, remove it so it cannot
shadow the link:

```sh
./uninstall.sh
```

To check which one you're actually running, compare the version to
[`VERSION`](VERSION):

```sh
where git-review        # or: command -v -a git-review
git review --version
```

### Running the tests

```sh
./tests/run-docker.sh                       # everything
./tests/run-docker.sh review.bats           # a Bats file
./tests/run-docker.sh TestCommentsStatus    # Go tests, as in go test -run
```

The CLI has two suites that run the real binary against real repositories. Bats is
the original one, and [`tests/suite`](tests/suite) is its replacement in Go: the
files move from one to the other in groups, and a new test goes to the Go suite
unless its subject still has a Bats file. The reasons are in `decisiones.md` §43.

The Go suite also runs straight on Windows, because it builds each repository once
and copies it for every test:

```sh
cd tests/suite
go test -count=1 .                        # it compiles the CLI by itself
go test -count=1 -run 'CommentsStatus' .
```

Keep `-count=1`: Go would otherwise repeat a cached result, because it does not see
that `cli/` changed. `GIT_REVIEW_BIN` is a directory with a binary that is already
built with `cli/build.sh --test`.

To move a Bats file, write its tests in Go with the same names and check that both
notice the same mistakes before deleting it, in the same commit:

```sh
./tests/mutants/run-docker.sh --run 'TestClean$' clean.bats
```

This breaks the CLI in one place at a time, among the lines that the Bats file runs,
and lists every mistake that only Bats noticed.

Los fixtures de Markdown de `tests/fixtures/comments` de Markdown conservan bytes con `-text`: BOM, EOL mixtos y EOF sin
LF son parte del contrato. Los helpers comparan presencia, contenido y estado
de Git fuera del working tree; las consultas no deben escribir objetos ni
refrescar el índice. Las barreras de concurrencia usan FIFO con timeout en los
dos extremos, y los fallos de I/O se inyectan por operación para que funcionen
también como root. No sustituir esas comprobaciones por `chmod` ni por sleeps.
Al ejecutar Bats directamente en macOS, instalar GNU `timeout` con
`brew install coreutils`; si sólo está disponible como `gtimeout`, exponer un
symlink llamado `timeout` en un directorio del PATH. CI expone sólo ese binario
para conservar la cobertura de las herramientas BSD del sistema.
La evidencia de GNU/BSD/BusyBox awk y los controles negativos está en
[`specs/016-comentarios-review/quickstart.md`](specs/016-comentarios-review/quickstart.md).

The script builds a small image ([`tests/Dockerfile`](tests/Dockerfile): bats, git and Go) on first
use, compiles the CLI inside it and mounts the repo read-only; tests create their temp repos inside the container, so the host
filesystem is never on the hot path.

On Windows this is not just a convenience. Every test spawns many `git`
processes, and creating a process costs about 50ms there against 1ms on Linux —
`CreateProcess`, the DLL loads and the antivirus scan, all of which Linux's
`fork()` does not do — so a single file can take minutes for the same work the container does in
seconds. Nothing is skipped by running it this way: CI still runs the suite on real Ubuntu, macOS
and Windows runners.

### What the tests do not reach

```sh
./tests/run-docker.sh --coverage                # the whole suite
./tests/run-docker.sh --coverage step.bats      # what one file runs
```

This compiles the CLI with Go's coverage counters, runs Bats, the Go suite and the Go unit
tests against it and writes `coverage/` (not in git): `summary.txt` per file,
`functions.txt`, and `index.html`, the source with what nothing ran in red. Use it
to find untested paths. A covered line was executed, which does not mean that a
test would notice it breaking. The run is Linux with a current Git, so the
branches for Windows, macOS and older versions of Git always show as uncovered.

### Comparing with a released version

```sh
./tests/differential/run-docker.sh                     # 300 sequences against v0.11.0
./tests/differential/run-docker.sh --against v0.12.0   # any release, shell or Go
./tests/differential/run-docker.sh --count 1000 --from 5000
./tests/differential/run-docker.sh --seed 35           # replay one sequence
```

Coverage says nothing about combinations of commands. This runs random sequences
of commands, edits, branch switches and pushes with the released CLI and with this
checkout, from the same repository, and compares the exit code, the output and the
state of the repository after every step. Run it before a release and after a
rewrite. Equal differences are grouped, and each group names the seed that
reproduces it. It is not part of CI, because a difference can also be a change
made on purpose: look at each group, and turn every regression into a test.
The steps it draws from are in
[`tests/differential/steps.go`](tests/differential/steps.go); a new verb or flag
has to be added there. It does not cover submodules, interrupted commands or
Windows and macOS.

### Trying the commands by hand

The fixtures for `--step` and walk mode live inside the bats `setup()` functions and are deleted by
`teardown()`, so there is nothing left to experiment with.
[`tests/sandbox.sh`](tests/sandbox.sh) builds the same kind of pull request in a directory that
survives the run:

```sh
./tests/sandbox.sh                    # (re)build, then print how to enter it
./tests/sandbox.sh -d /tmp/box        # somewhere other than the default
```

It rebuilds from scratch on every call — break the sandbox however you like and run it again to get
the identical starting state back. The toy pull request (`feature/checkout`) is four commits over
five files (one file touched twice, so
`--step` and walk disagree), with a committed walkthrough whose reading order is not the diff order
and two paths carrying a space and a non-ASCII byte. Nothing in the test suite depends on it; it
exists purely to run the real commands against something realistic.

Around it are the states one well-formed pull request cannot show, one branch each:
`feature/notifications` (a walkthrough annotating two of its four files, so the other two land
unannotated at the end of the reading order),
`feature/telemetry` (no walkthrough — `start` enters whole mode on its own), and
`feature/legacy` (a walkthrough naming paths a rename removed, so the review degrades to whole with
a note). On `develop`, three saved reviews make up the inventory `git review list` prints: one
resumable, one blocked by an active `review/*` for the same branch, and one with no metadata behind
it. Those three are the only part built by *running* the commands rather than by writing the
repository directly — the branch config under
`review-saved/*` is theirs to write, and a second copy of it here would go stale in silence. That
phase fails soft: if a verb is broken the script warns and the rest of the sandbox still comes out
usable.

The full sandbox also creates `comments-team/` with four independent repositories:
`choice-new/` and `choice-continue/` open the existing comment-context selector for
copied Shared with incompatible history, `renamed/` continues compatible history
without a prompt, and `stale/` leaves Bob reviewing an old tip after Alice publishes.
Each starts with an active review. Open one folder per client window and follow
`comments-team/LEEME.md` for both choices, Finish/Undo/Cancel and the real merge
conflict. Rebuilding the full sandbox resets these cases too. `sandbox-min.sh`
keeps its empty setup state.

There is a second, deliberately empty one next to it —
[`tests/sandbox-min.sh`](tests/sandbox-min.sh) — for the opposite question: what does someone who
just installed this see, before any of those states exists?

```sh
./tests/sandbox-min.sh                # (re)build, then print how to enter it
```

Two branches and nothing else: `develop` with three files, and `feature/discount` changing three of
them over two commits, all of it plain ASCII. No walkthrough, no reviewer draft, no authoring guide,
no saved review, no `--delta` marker, no leftover review branch — and no
`reviewworkflow.base` either, which is the only way to reach the panel's setup screen, since the
full sandbox arrives configured. Nothing here runs `git review`, so unlike the sandbox above it
cannot fail because a verb is broken. Its directory (and its marker) are its own, so the two never
overwrite each other by accident.

> The PowerShell installer tests (`*-ps1.bats`) need `pwsh`, which the container
> does not have, so they do not really run there — rely on CI (or local Windows)
> for those.

## The VS Code extension

[`vscode-extension/`](vscode-extension/) is a separate npm project with its own checks, which CI
runs as a second job. It shells out to the `git review` on
`PATH`, so install this checkout (`./install.sh`) before running it in an editor. The tests need no
install: they put this checkout's `bin/` at the front of the `PATH` they hand the test host.

```sh
cd vscode-extension
npm install
npm run watch      # esbuild, rebuilds dist/ on save
```

### Running it in a real editor

Open `vscode-extension/` in VS Code and press F5 (the *Run Extension* launch configuration). That
opens a second window — the Extension Development Host — with the extension loaded from this
checkout; changes need a reload of that window (Developer: Reload Window), not a restart.

The panel only has something to show inside a repository with an active review, so build one with
the [sandbox](#trying-the-commands-by-hand) and open
`<sandbox>/work` in the development host:

```sh
./tests/sandbox.sh                    # from the repo root
git -C <sandbox>/work review start feature/checkout
```

To walk the panel the way a new user meets it — setup screen first, then a whole-mode review of a
three-file branch — open the [empty sandbox](#trying-the-commands-by-hand) instead
(`./tests/sandbox-min.sh`) and start nothing: it has no base configured yet.

The development host inherits the `PATH` of the VS Code that launched it, not the one the sandbox's
`env.sh` sets up: either install this checkout (`./install.sh`) or point the `gitReview.path`
setting at the binary that `cli/build.sh` writes: `bin/git-review` on Unix, `bin/git-review.exe` on
Windows.

### Testing it

```sh
npm run test:unit                        # pure functions, no editor, milliseconds
./vscode-extension/test/run-docker.sh    # integration, in a container
```

The integration suite drives a real editor and a real `git review`, so it runs in a container for
the same reason the bats suite does — 38 seconds there against 16 minutes natively on Windows, for
the same 66 tests. The first run builds the image and downloads a VS Code; after that both live in
named volumes. It loads the extension from `dist/` and rebuilds it first (`pretest:integration`), so
a green run is always about the code you have now.

`npm run test:integration` runs the same suite directly, which is what CI does and what the
container runs inside. Use it when you need the editor on your own machine, and expect it to be slow
on Windows.
[`vscode-extension/CONTRIBUTING.md`](vscode-extension/CONTRIBUTING.md) has the detail, including the
two specs that open editor tabs and are flaky on Windows for reasons that have nothing to do with
the extension.

### Previewing the panel

The webview's HTML is a pure function with no `vscode` import, so the panel's states can be rendered
in an ordinary browser without launching an editor:

```sh
npm run preview        # writes out/preview/index.html and prints its file:// URL
npm run preview:watch  # regenerates on save; reload the browser
```

It shows every state side by side at sidebar width — walk, step, whole and the empty ones — with a
switch for the dark, light and high-contrast themes. The sample states in [
`preview/fixtures.ts`](vscode-extension/preview/fixtures.ts)
are sample `status --porcelain` output run through the real parser and model, so the preview follows
the source instead of being maintained alongside it.

It is only good for the render: the buttons have no extension behind them, and the theme variables
in `preview/build.ts` approximate VS Code's. A `--vscode-*`
variable the panel starts using must be added there too, or it will look wrong in the preview and
fine in the editor. For behaviour, use F5.

## Publicación de la landing

La dirección pública es **https://git-review.ezevillo.com/**. Desde el 3 de
noviembre de 2026 se publica `docs/` directamente en su propio
subdominio, sin prefijo, proxy del portfolio ni redirects de compatibilidad.
No mantener Netlify ni reactivar GitHub Pages.

`landing/worker.mjs` atiende sólo los videos (`/media/*.mp4`). Los assets estáticos
de Cloudflare ignoran `Range`, y sin respuestas 206 el navegador no puede
adelantarlos. El resto de `docs/` se sirve directo. Se prueba con
`node --test landing/range.test.mjs`.

`wrangler.jsonc` declara el Worker `ezevillo-git-review-workflow` y su Custom
Domain. La zona está activa en Cloudflare. Conservar los secretos de GitHub Actions
`CLOUDFLARE_API_TOKEN` y `CLOUDFLARE_ACCOUNT_ID`, con los permisos de Workers y
Custom Domains. El dominio sigue registrado en DonWeb.

La landing conserva su cadencia independiente con tags `landing-vX.Y.Z`.
`.github/workflows/release-landing.yml` verifica el commit etiquetado y publica
con Wrangler 4.148.0. Los pushes comunes a `main` y los tags de CLI/clientes no
publican la web. No cambiar versiones de CLI/clientes para publicar la landing.

Verificar en el contenedor según las reglas del repo: checker de logo, checker
de landing y `tests/run-docker.sh release-landing.bats`. Un dry run de Wrangler
permite comprobar el empaquetado sin publicar. Para una primera carga manual,
después de verificar y autenticar, se puede ejecutar Wrangler con `deploy`.

Cada guía tiene canonical e idiomas bajo este mismo subdominio. `docs/robots.txt`
anuncia su sitemap. Los trackers de Umami conservan ID y etiqueta pero aceptan
sólo `git-review.ezevillo.com`; la recepción de métricas se comprueba en Umami.
Las homepages de paquetes, extensiones y fórmulas se actualizan en el código;
las tiendas y paquetes publicados recogen el cambio en sus próximos releases.

La guía común de DNS, secretos y pendientes está en
[docs/cloudflare-migration.md](https://github.com/EzeVillo/EzeVillo/blob/main/docs/cloudflare-migration.md). Los commits locales no publican.

### Guías y descubrimiento

La landing enlaza una guía en dos URLs estables, con HTML legible sin JavaScript:

- `docs/guides/review-pull-requests-locally/index.html` (inglés).
- `docs/es/guias/revisar-pull-requests-localmente/index.html` (español).

Mantener ambas versiones, sus enlaces `hreflang` y `docs/sitemap.xml` al editar o agregar
una guía. Las dos usan `docs/guides/guide.css`, con la tipografía y los colores de la landing.
Cada página declara datos estructurados JSON-LD (`SoftwareApplication` en la portada,
`TechArticle` en las guías); al cambiar título, descripción o fechas, actualizar también ese bloque.
`docs/_redirects` redirige con 301 las variantes `index.html` y sin barra final a la URL canónica,
porque `html_handling` las responde con 307. Una guía nueva agrega sus dos líneas.
`docs/404.html` se sirve para cualquier ruta inexistente (`not_found_handling: "404-page"`):
lleva `noindex`, enlaces absolutos desde la raíz y queda fuera del sitemap.
`node scripts/check-landing.mjs` valida las URLs públicas, rutas locales, assets, fragmentos,
idiomas, datos estructurados, redirecciones, la página 404 y el sitemap. Corre en CI y en la
validación anterior a publicar la landing.

Con la imagen de marketing disponible, verificar idiomas, navegación desde la raíz del sitio,
responsive y eventos de la página, sin publicar ni cargar un tracker real:

```sh
mkdir -p demo/marketing/landing-qa
MSYS_NO_PATHCONV=1 docker run --rm --entrypoint node \
  -v "$PWD:/src:ro" -v "$PWD/demo/marketing/landing-qa:/output" \
  git-review-marketing /src/scripts/marketing/verify-landing.cjs
```

Las capturas quedan en `demo/marketing/landing-qa/`, ignorado por Git. No hace falta volver a
grabar las demos para verificar una edición de la web.

`docs/robots.txt`, servido desde `https://git-review.ezevillo.com/robots.txt`, anuncia:

```text
Sitemap: https://git-review.ezevillo.com/sitemap.xml
```

Se puede presentar ese mismo sitemap en Search Console. El portfolio anuncia sólo
su propio sitemap. El archivo y las guías se publican junto con el resto de `docs/`,
exclusivamente por el tag de landing.

### Medición web

Las tres páginas incluyen el snippet público de Umami aportado por Ezequiel. El identificador
se comparte con los demás proyectos de `ezevillo.com`; `data-tag="git-review-workflow"` permite
filtrar este proyecto en el Overview de Umami. El mismo identificador puede usarse en otros
subdominios con su propia etiqueta, instalándolo una sola vez por página. El campo
Domain de Umami debe ser `ezevillo.com`, sin ruta; no crea por sí solo un filtro por proyecto.

`data-domains="git-review.ezevillo.com"` limita el tracking a ese hostname, sin contar localhost ni el
dominio de preview de Cloudflare. El navegador sigue descargando el script en previews, pero el
tracker no registra esas visitas. El verificador local bloquea el tracker antes de cargarlo.
La versión publicada incorpora esta integración; verificar los eventos en el panel de Umami.
El identificador es público; no agregar credenciales privadas.

Los enlaces preparados usan `install_click` (`interface`, `method`) y `docs_click`
(`destination`). `docs/analytics.js` agrega `demo_play` (`interface`), una vez por interfaz
y carga de página, e `install_command_copy` (`method`) solo cuando la copia terminó bien.
Copiar la configuración de base no cuenta como instalar. Las propiedades son etiquetas
cerradas: nunca el comando copiado, URL libre, repositorio, rama o contenido del usuario.
Un fallo del tracker no debe afectar la página.

Las visitas y los clics permiten seguir el descubrimiento, no miden instalaciones ni uso real
de la CLI. No se incorporó telemetría de producto. Evitar interpretar una descarga o un clic
de tienda como un usuario activo.

## Marketing video and GIFs

La campaña tiene una demo de 40 segundos y tres GIF por cliente: VS Code,
JetBrains y Visual Studio. Cada toma usa el IDE real, este checkout del cliente
y la CLI real sobre un repositorio descartable. El guion es el mismo: un pull
request de 14 archivos agrega un límite de cinco intentos de login. El revisor
inicia la review guiada, lee la política y el motivo del autor, corrige `>` por
`>=`, corre los tests, deja un comentario para el autor en la ruta de login y
termina la review: la corrección y el comentario quedan staged en
`review-fixes/rate-limit`.

### Captura por cliente

| Cliente | Captura | Material sin editar |
|---|---|---|
| VS Code | `launch.cjs` abre VS Code con la extensión compilada; `capture.cjs` hace la review | `demo/marketing/` |
| JetBrains | `jetbrains/launch.sh` abre IntelliJ IDEA con el plugin compilado; `jetbrains/capture.cjs` hace la review | `demo/marketing/jetbrains/` |
| Visual Studio | `visualstudio/film.ps1` hace la review sobre el mismo pull request, en C#, en un runner Windows descartable de GitHub Actions | `demo/marketing/visualstudio/` |

Las rutas de scripts de esta sección son relativas a `scripts/marketing/`.
Para grabar y componer desde cero, ejecutar desde Git Bash en Windows:

```sh
sh scripts/marketing/run.sh vscode
sh scripts/marketing/run.sh jetbrains
```

Los dos graban en Docker, con un perfil aislado y Xvfb, el pull request que crea
`fixture.cjs`. `screen.cjs` mueve el puntero y escribe con xdotool: toda acción
pasa por la interfaz, y DevTools o `jetbrains/CaptureActivity.kt` sólo informan
dónde está cada control. Ese archivo se agrega a una copia del plugin en el
contenedor, nunca al paquete publicable. La primera corrida descarga VS Code
1.136.1 o IntelliJ IDEA. Grabar un cliente por vez: el IDE y el montaje juntos
pueden agotar la memoria de Docker Desktop.

Visual Studio necesita Windows, una instalación real del IDE y una ventana
visible mientras se graba. Seguir
[su procedimiento](scripts/marketing/visualstudio/README.md).

Las capturas en Docker producen `raw.mp4`, `chapters.json`, un PNG por capítulo y
`verification.json`, y fallan si la review no termina como dice el guion: tests
en verde, sólo la corrección y el comentario staged, y la rama del pull request
sin cambios. `before-tests.txt` guarda los tests que fallan antes de la
corrección. No reemplazar salida de tests, estados ni controles por una
reconstrucción gráfica.

### Composición compartida

El compositor escribe el MP4 en inglés, el poster y los GIF publicables en
`docs/media/`, con prefijos `vscode`, `jetbrains` y `visualstudio`.
Las tomas, los capítulos, los frames de QA y las pruebas del estado de git quedan
en `demo/marketing/`, ignorado por git. La captura y el render no pushean ni
publican; el workflow publica `docs/` únicamente al pushear un tag `landing-vX.Y.Z`.

Para recomponer el material existente sin grabar otra review:

```sh
sh scripts/marketing/run.sh --render vscode
sh scripts/marketing/run.sh --render jetbrains
sh scripts/marketing/run.sh --render visualstudio
```

`clients.mjs` concentra los nombres y CTA; `render.mjs` contiene los títulos y
la duración de las seis escenas. Un `cuts.json` junto a la toma puede reemplazar
los recortes de cada escena por listas `[inicio, duración_original,
duración_final]`; la duración en pantalla de cada escena no cambia.

De VS Code salen además `vscode-overview.gif`, el que muestran los README de la
raíz, y dos cortos con la misma música, `demo/marketing/vscode-short-es.mp4` y
`vscode-short-en.mp4`, para el portfolio.

`music.mjs` sintetiza la misma partitura instrumental original de 120 BPM
para los tres clientes, sin samples ni grabaciones externas. El render la mezcla
como AAC estéreo a 48 kHz, aproximadamente −18 LUFS, con cierre suave. Sólo se
publican videos y posters en inglés; la landing mantiene el texto y la
transcripción en ambos idiomas. Los GIF son silenciosos y el video empieza
únicamente cuando el visitante lo reproduce.

### Verificación e integración

Con los assets de **los tres clientes** presentes:

```sh
sh scripts/marketing/run.sh --verify
```

El verificador comprueba decodificación, dimensiones, duración, audio,
reproducción en el navegador, selección de cliente, idiomas y página responsive.
Revisar además el poster, los frames de lectura/edición/tests/cierre y los
screenshots desktop/mobile: un archivo válido puede cortar el panel o esconder
el resultado que la escena debe mostrar.

La landing selecciona la demo con `data-demo-client` y admite los enlaces
`#demo-vscode`, `#demo-jetbrains` y `#demo-visualstudio`. Los dos README de
la raíz muestran un GIF de VS Code como muestra inmediata y enlazan a los tres;
cada README de cliente muestra su propio póster y sus tres GIF mediante URLs
absolutas para mantener válidos los enlaces empaquetados. El recorrido antiguo
de terminal no se promociona en los README ni en la landing.

## The JetBrains IDE plugin

[`jetbrains-plugin/`](jetbrains-plugin/) is a separate Gradle module (Kotlin + IntelliJ Platform
Plugin). Same rule as the VS Code extension: the CLI is the source of truth; the plugin only invokes
porcelain/argv and paints a
`PanelModel`. Platform pin and versions live only in
[`jetbrains-plugin/gradle.properties`](jetbrains-plugin/gradle.properties). See
[`jetbrains-plugin/CONTRIBUTING.md`](jetbrains-plugin/CONTRIBUTING.md) for the full guide —
building, the sandbox IDE, the tests and the zip.

One zip, many IDEs: compatibility is declared in `plugin.xml` with
`com.intellij.modules.platform` + `Git4Idea`, and Android Studio / Rider are excluded via
`<incompatible-with>`. That is what Marketplace uses — not a product checkbox in Gradle. `runIde`
still boots IntelliJ IDEA as the development host; smoke other products by installing
`build/distributions/*.zip` from disk.

```sh
cd jetbrains-plugin
./gradlew test              # domain unit tests (no IDE)
./gradlew runPanelPreview   # Swing fixtures, no full IDE
./gradlew runIde            # sandbox IDEA host with the plugin loaded
./gradlew verifyPlugin      # pluginVerifier on the claimed multi-IDE set
./gradlew verifyPlugin -PverifierIdes=idea                       # IDEA alone, what CI runs
./gradlew verifyPluginProjectConfiguration verifyPluginStructure # descriptor and configuration
```

All three run on every push and none of their *warnings* fail the build: a since-build below the
target platform, a name the Marketplace will object to, a deprecated or internal API the plugin
reached for. They exit zero and the finding scrolls past in the log, which is how a version gets
published with one nobody read. CI tees the output and `./verification-report.sh <log>` turns it
into GitHub annotations plus a job summary — run it the same way locally over a
`./gradlew ... 2>&1 | tee verification.log`. Real problems still fail their own step.

### Shell: which wrapper?

The Gradle wrapper lives **inside** `jetbrains-plugin/` (not at the monorepo root). Use the form
that matches your shell:

| Shell                          | Command                                           |
|--------------------------------|---------------------------------------------------|
| Git Bash / WSL / Linux / macOS | `cd jetbrains-plugin && ./gradlew runIde`         |
| PowerShell / cmd               | `cd jetbrains-plugin` then `.\gradlew.bat runIde` |

Do **not** run `.\gradlew.bat` from Git Bash (MINGW64) — bash looks for a command named
`.gradlew.bat` and fails with `command not found`. Use
`./gradlew` there.

### Running it in a real IDE (like VS Code F5)

`./gradlew runIde` is the IntelliJ equivalent of opening `vscode-extension/`
and pressing F5: it downloads the pinned IDEA (first run is slow), then opens a **sandbox IDE** with
this checkout’s plugin loaded. It does **not** inject the plugin into the IDEA you already use for
coding.

The tool window only has something useful to show inside a single-root git repo with an active
review, so use the same [sandbox](#trying-the-commands-by-hand)
as for VS Code:

```sh
# from the monorepo root (Git Bash / WSL / Linux / macOS)
./tests/sandbox.sh
git -C <sandbox>/work review start feature/checkout

# or, to see the panel as a new user meets it (setup screen first, nothing else):
./tests/sandbox-min.sh
```

Then in the sandbox IDEA:

1. **File → Open** → `<sandbox>/work` only (one git root; multi-root is not supported).
2. **Settings → Tools → git review → Path to git-review** → absolute path to this checkout’s
   `bin/git-review` if that IDEA’s `PATH` does not see the CLI (same caveat as the VS Code Extension
   Development Host).
3. Open the **git review** tool window (tool window bar / View → Tool Windows).
4. Drive the flow from the panel where buttons exist, and from **Tools → git review** for the full
   action set (Next, Finish, Open, …).

Kotlin changes are not hot-reloaded like `npm run watch` + Reload Window:
rebuild and run `runIde` again (or restart the sandbox IDE after a rebuild).

Product surface (27 actions, situations, critical strings, **and panel layout**)
is checked by:

```sh
# from the monorepo root
node scripts/check-client-product-surface.mjs
# IntelliJ structural layout parity (all OSes in CI):
cd jetbrains-plugin && ./gradlew test
```

### Side-by-side parity check (feature 010)

To validate that the plugin panel offers the same controls, order, labels, and grouping as the VS
Code panel (product parity, not pixels):

```sh
# Terminal A — VS Code panel preview (real panelHtml)
cd vscode-extension && npm run preview

# Terminal B — IntelliJ panel preview (real PanelRenderer)
cd jetbrains-plugin && ./gradlew runPanelPreview
```

Walk the same situations in both windows. Any missing control, wrong order, or relabelled button is
a bug — fix `domain/PanelLayout.kt` or the canonical
`panel_layout:` block, never by loosening the tests.

More validation detail:
[`specs/010-panel-intellij-acciones/quickstart.md`](specs/010-panel-intellij-acciones/quickstart.md)
and [`jetbrains-plugin/CONTRIBUTING.md`](jetbrains-plugin/CONTRIBUTING.md).

### UX vs the VS Code panel

**Parity is product, not pixels.** Both clients share the same CLI contract, the same
action/situation matrix, and the same `panel_layout:` disposition ([
`contracts/client-product-surface.yaml`](contracts/client-product-surface.yaml)). The IntelliJ panel
is **native Swing** on purpose (not a CEF/HTML clone of
`panelHtml.ts`): theming, accessibility, and HiDPI follow the IDE. Layout is a pure domain
projection (`panelLayout`) rendered by a generic Swing
`PanelRenderer`.

So it will *look* different from the VS Code sidebar even when every action exists. Actions that are
“in the panel” in VS Code may appear as tool-window controls **and/or** as `Tools → git review` /
keymap actions in IDEA — that is allowed by the surface contract (`surface: panel | action | both`).
If a control is missing from both the panel and the menu for a situation the YAML enables, that is a
product gap to fix, not a platform limitation.

## The Visual Studio extension

[`visualstudio-extension/`](visualstudio-extension/) is a separate .NET 8 solution with its own
checks. It shells out to the `git review` on `PATH`, same rule as the other two clients — see
[`visualstudio-extension/CONTRIBUTING.md`](visualstudio-extension/CONTRIBUTING.md) for building,
running it in a real Visual Studio, and testing it.

CI runs it on `windows-latest` alone: the VSIX targets net472 and is built by the MSBuild of a
Visual Studio installation, which no other runner has. That last step is the gate — net472 is off
by default (`GitReviewPackVsix`), so a break that only happens there survives every `dotnet build`
and `dotnet test`.

## Releasing

> Maintainers only.

CLI releases are cut by pushing a `vX.Y.Z` tag.

**Every release, CLI, client or landing, needs a green CI on `main` for the tagged commit.** Push
the commit first, wait for its whole CI run to pass, then push the tag. The release workflow checks
that before anything else and publishes nothing if the run failed, was cancelled or has not
finished. A newer push to `main` cancels the run of the previous commit. When GitHub has no macOS
machine to give, re-run the cancelled jobs of the CI run (`gh run rerun <ci-run> --failed`), and
once it is green, the release (`gh run rerun <release-run> --failed`). CI does not run on tags.

1. Use [`bump-version.sh`](bump-version.sh) to stamp `VERSION`, `cli/version.go` and `package.json`
   together. Those three are what the tag, the binary and npm publish. Homebrew stays on the last
   published formula until the release workflow rewrites it from
   [`Formula/git-review-workflow.rb.in`](Formula/git-review-workflow.rb.in). The first tag that
   ships binaries has to be newer than `v0.11.0`: for that release and every older tag,
   `web-install` runs the installer of that tag, because they are the shell CLI.

   ```sh
   ./bump-version.sh X.Y.Z
   # write the ## [X.Y.Z] heading and its section in CHANGELOG.md
   git diff                       # review the stamped files
   git commit -am "Release X.Y.Z"
   git push origin HEAD           # and wait for a green CI on main
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

   **The CHANGELOG section is written by hand before tagging, and it is what gets published.** The
   release body is that section, not `--generate-notes`, which enumerated every commit since the
   previous tag — the four clients share this history, so a CLI release was listing their commits
   too. A version with no section falls back to a pointer at the file, which is a floor, not the
   intention. `tests/release-notes.bats` fails if `VERSION` names a version `CHANGELOG.md` does not
   document.

   **A client's `min_cli_version` may not name a version that has not shipped.** If a client needs a
   verb this release introduces, this `vX.Y.Z` is cut *first* and the client's floor moves after — see
   [`decisiones.md`](decisiones.md) §14.

2. Pushing the tag triggers the [release workflow](.github/workflows/release.yml).

    - checks that CI passed on `main` for that commit,
    - checks the tag against `VERSION`, `cli/version.go` and `package.json`,
    - builds the seven binaries (`git-review` / `git-review.exe` plus `LICENSE`), checks them
      against `SHA256SUMS`, adds the four `web-install` / `web-uninstall` scripts of the tagged
      commit, and attests all of it,
    - creates the GitHub Release with the matching `CHANGELOG.md` section as its body. A repeated
      run uploads only assets that are missing and refuses to replace one whose bytes differ,
    - renders the Homebrew formula from the template (url and sha256 per platform) and commits it
      on the default branch, so `brew install` (without `--HEAD`) installs that version, and
    - stages the seven binaries and publishes one npm package, `git-review-workflow`, via Trusted
      Publishing (OIDC). There is no `NPM_TOKEN` secret — the repo and `release.yml` workflow are
      registered as a trusted publisher on npmjs.com, and provenance is attached automatically.
      If that version is already in the registry, the publish is skipped.

### VS Code extension

Versioned independently of the CLI. Stamp every place that must agree with
[`vscode-extension/bump-version.sh`](vscode-extension/bump-version.sh)
(`package.json` + the package's own entries in `package-lock.json`), then fill the CHANGELOG heading
by hand and package/publish:

```sh
./vscode-extension/bump-version.sh X.Y.Z
git diff vscode-extension/
# move Unreleased notes under ## [X.Y.Z] in vscode-extension/CHANGELOG.md
cd vscode-extension && npm run package   # then publish the .vsix as usual
```

### JetBrains IDE plugin

Versioned independently of the CLI, and released by its own tag namespace:
`vX.Y.Z` cuts a CLI release, `jetbrains-v*` publishes the plugin. The sole source of truth for the
number is `pluginVersion` in
[`jetbrains-plugin/gradle.properties`](jetbrains-plugin/gradle.properties)
(Gradle patches `plugin.xml` and the zip name from it at build time). Stamp it with [
`jetbrains-plugin/bump-version.sh`](jetbrains-plugin/bump-version.sh), fill the CHANGELOG heading by
hand, then tag:

```sh
./jetbrains-plugin/bump-version.sh X.Y.Z
git diff jetbrains-plugin/gradle.properties
# move Unreleased notes under ## [X.Y.Z] in jetbrains-plugin/CHANGELOG.md
git commit -am "Release jetbrains-plugin X.Y.Z"
git push origin HEAD           # and wait for a green CI on main
git tag jetbrains-vX.Y.Z
git push origin jetbrains-vX.Y.Z
```

[`.github/workflows/release-jetbrains.yml`](.github/workflows/release-jetbrains.yml)
takes it from there: it refuses to run if CI did not pass on `main`
for that commit or if the tag disagrees with `pluginVersion`, runs the tests and the same verifier the Marketplace runs, publishes with
`publishPlugin`, and creates a GitHub Release for the tag with the zip attached and the CHANGELOG
section as notes.

Two things worth knowing about that workflow:

- It needs a `JETBRAINS_MARKETPLACE_TOKEN` repository secret — a permanent token from
  plugins.jetbrains.com (*Profile → My Tokens*) with rights over this plugin. The **first** upload
  of a listing goes through JetBrains review and has to be done by hand; every version after that
  goes over the API.
- The Marketplace rejects a version it already has, which is why the trigger is a tag and not a
  push: "the plugin changed" is only publishable when
  `pluginVersion` changed.

#### What the listing shows, and where it comes from

Everything below travels **inside the zip** — publishing is the only way to change it:

| Listing field | Source |
|---|---|
| Name | `pluginName` in `gradle.properties` |
| Overview body | `<description>` in `plugin.xml` — the **only** copy; `build.gradle.kts` deliberately does not set `pluginConfiguration.description`, which would overwrite it |
| *What's New* / update dialog | the section for this version in `jetbrains-plugin/CHANGELOG.md`, rendered to HTML by the `org.jetbrains.changelog` plugin |
| Icon | `META-INF/pluginIcon.svg` (+ `_dark`), generated — see *Logo assets* |
| Vendor | `<vendor>` in `plugin.xml` |
| Compatible products / builds | `<depends>` + `<incompatible-with>`, and `pluginSinceBuild` |

The **tagline** — the first sentence of that description — is shared with the VS Code and Visual
Studio listings and checked by `scripts/check-client-product-surface.mjs` (`listing.tagline`);
change it in `contracts/client-product-surface.yaml` and all three at once, never in one place.

Everything else on the listing page — **screenshots**, category/tags, source-code and
documentation links, license, pricing — is portal-side: edit it on plugins.jetbrains.com, no
release needed.

To build the zip locally without releasing anything:

```sh
cd jetbrains-plugin && ./gradlew buildPlugin
```

## Comentarios de una review: desarrollo local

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
`openAllChanges` está excluida), y los cinco controles de documento no son acciones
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
