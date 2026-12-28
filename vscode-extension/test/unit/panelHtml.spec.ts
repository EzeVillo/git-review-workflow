import * as assert from "node:assert";
import {MIN_CLI_VERSION} from "../../src/cli/version";
import {FILE_FILTER_COPY, FILE_FILTER_MIN_FILES} from "../../src/review/userCopy";
import {panelHtml} from "../../src/views/panelHtml";

const html = panelHtml("TESTNONCE");

/**
 * Propiedades estructurales del HTML del panel (no cómo se ve, eso se mira a
 * ojo): las tres cosas que un webview puede romper en silencio — el tema, la
 * accesibilidad y la CSP.
 */
describe("panelHtml", () => {
    it("declara la CSP con el nonce y sin permitir orígenes externos", () => {
        assert.ok(html.includes("default-src 'none'"));
        assert.ok(html.includes("script-src 'nonce-TESTNONCE'"));
        assert.ok(html.includes("style-src 'nonce-TESTNONCE'"));
        assert.ok(!html.includes("unsafe-inline"), "unsafe-inline anularía el nonce");
        assert.ok(!html.includes("unsafe-eval"));
    });

    it("el único script y el único style llevan el nonce", () => {
        const scripts = html.match(/<script[^>]*>/g) ?? [];
        const styles = html.match(/<style[^>]*>/g) ?? [];
        assert.strictEqual(scripts.length, 1);
        assert.strictEqual(styles.length, 1);
        assert.ok(scripts[0].includes('nonce="TESTNONCE"'));
        assert.ok(styles[0].includes('nonce="TESTNONCE"'));
        assert.ok(!html.includes("<script src"), "nada se carga de un origen remoto");
    });

    it("no hardcodea colores: todo sale del tema del host (FR-031)", () => {
        const literals = html.match(/#[0-9a-fA-F]{3,8}\b/g) ?? [];
        assert.deepStrictEqual(literals, [], `un color literal no se adapta al tema: ${literals.join(", ")}`);
        assert.ok(!/\brgb\(/.test(html));
        assert.ok(html.includes("var(--vscode-foreground)"));
        assert.ok(html.includes("var(--vscode-focusBorder)"), "el foco por teclado necesita ser visible");
    });

    it("el contenido variable nunca se inserta como HTML", () => {
        assert.ok(!html.includes("innerHTML"));
        assert.ok(!html.includes("outerHTML"));
        assert.ok(!html.includes("insertAdjacentHTML"));
        assert.ok(!html.includes("document.write"));
        assert.ok(html.includes("textContent"));
    });

    it("los controles son botones reales, no divs clickeables", () => {
        assert.ok(html.includes('createElement("button")') || html.includes('el("button"'));
        assert.ok(!/onclick=/.test(html), "nada de handlers en atributos: la CSP los bloquearía");
    });

    it("un boton sin texto visible igual tiene nombre accesible", () => {
        // Icono sin texto visible: sin aria-label/title un lector de pantalla
        // anuncia un botón mudo.
        assert.ok(/node\.setAttribute\("aria-label", label\)/.test(html));
        assert.ok(/node\.title = label/.test(html));
        assert.ok(
            /iconButton\("prev", "prev", "[^"]+"\)/.test(html) && /iconButton\("next", "next", "[^"]+"\)/.test(html),
            "prev/next se dibujan con el helper que exige la etiqueta"
        );
        assert.ok(html.includes('svg.setAttribute("aria-hidden", "true")'), "el ícono no se anuncia dos veces");
    });

    it("los iconos son svg inline: nada que cargar desde afuera", () => {
        // Los codicons son una fuente: usarlos obligaría a servir el .ttf y abrir
        // `font-src` en la CSP de arriba.
        assert.ok(html.includes("createElementNS"), "los paths se crean en el namespace de SVG");
        assert.ok(!html.includes("@font-face"));
        const csp = /content="([^"]*)"/.exec(html)?.[1] ?? "";
        assert.ok(csp.includes("default-src"), "no se encontró la CSP para afirmar sobre ella");
        assert.ok(!csp.includes("font-src"), "una fuente de íconos obligaría a ampliar la CSP");
        assert.ok(!html.includes("codicon.ttf"));
        assert.ok(html.includes("stroke: currentColor"), "el ícono toma el color del botón, no uno propio");
    });

    it("los controles de navegación se deshabilitan también en los extremos", () => {
        // Sin DOM en este contexto: se afirma sobre el origen del `disabled` para
        // que no vuelva a atarse sólo a `busy` (mudo en el último paso).
        assert.ok(/prev\.disabled\s*=\s*model\.busy\s*\|\|\s*model\.atFirst/.test(html));
        assert.ok(/next\.disabled\s*=\s*model\.busy\s*\|\|\s*model\.atLast/.test(html));
        assert.ok(html.includes("button[disabled]"), "y el estado tiene que verse, no sólo existir");
    });

    it("la lupa va sólo en walk y se apaga mientras algo corre", () => {
        assert.ok(
            /if \(model\.mode === "walk"\) \{\s*const search = iconButton\("search", "goToEntry", "Go to entry"\);\s*search\.disabled = model\.busy;/.test(html),
            "step y whole ya listan sus archivos: ahí la lupa sería otra puerta a lo mismo"
        );
    });

    it("la lista de archivos se filtra sin perder lo escrito al redibujar", () => {
        assert.ok(html.includes(JSON.stringify(FILE_FILTER_COPY)));
        assert.ok(html.includes(`const FILE_FILTER_MIN_FILES = ${FILE_FILTER_MIN_FILES};`));
        assert.ok(/if \(n >= FILE_FILTER_MIN_FILES\)/.test(html));
        // El modelo llega de nuevo al abrir cada archivo y redibuja todo: el
        // foco se guarda antes y se devuelve después, en los dos dibujos.
        assert.ok(/holdFileFilterFocus\(\);\s*render\(model\);\s*restoreFileFilterFocus\(\);/.test(html));
        assert.ok(/painted = SKELETON;\s*holdFileFilterFocus\(\);/.test(html));
        assert.ok(/input\.value = fileFilter;/.test(html));
        assert.ok(html.includes(".file-row[hidden] { display: none; }"), "sin esto el display de la fila le gana a hidden");
        assert.ok(html.includes('querySelectorAll("button, input")'), "el esqueleto también congela el campo");
    });

    it("pide el modelo recién después de registrar el listener que lo recibe", () => {
        // Ocultar la vista destruye el contexto del webview: esto corre de nuevo
        // en cada reapertura. Si `ready` sale antes del listener, el modelo que
        // responde el host llega al vacío y el panel queda en blanco.
        const listener = html.indexOf('window.addEventListener("message"');
        const ready = html.indexOf('postMessage({type: "ready"})');
        assert.ok(listener !== -1, "el webview tiene que escuchar el modelo");
        assert.ok(ready !== -1, "el webview tiene que anunciar que ya escucha");
        assert.ok(ready > listener, "el handshake no puede adelantarse a su propio listener");
    });

    it("guarda el modelo recibido y redibuja el guardado al recargarse", () => {
        assert.ok(html.includes("vscode.setState(event.data.model)"));
        assert.ok(/const saved = vscode\.getState\(\);\s*if \(saved && UNVERIFIED\.indexOf\(saved\.situation\) === -1\) \{ receive\(saved\); \}/.test(html));
    });

    it("lo que no se repinta de memoria son las respuestas sobre el entorno", () => {
        // Repintar un cli-missing guardado es el cartel apareciendo "mientras
        // carga": el host todavia no volvio a mirar y el panel ya lo afirma.
        assert.ok(/const UNVERIFIED = \["cli-missing", "cli-outdated", "error"\];/.test(html));
        assert.ok(/\} else \{ paintWaiting\(\); \}/.test(html), "sin modelo confiable se espera, no se afirma");
    });

    it("antes del primer modelo el panel dice que esta leyendo, no queda en blanco", () => {
        // Los otros dos paneles ya esperan con esta misma frase; el webview se
        // quedaba en blanco, que es donde el modelo guardado se colaba a llenar
        // el hueco con lo que dijera la sesion anterior.
        assert.ok(html.includes("Reading the review state"), "la espera usa la frase de los otros dos paneles");
        assert.ok(
            /function paintWaiting\(\) \{[^]*?painted = undefined;/.test(html),
            "la espera no deja nada dibujado que un clic pueda tomar por vigente"
        );
        assert.ok(
            /box\.setAttribute\("role", "status"\);\s*box\.setAttribute\("aria-busy", "true"\);/.test(html),
            "la espera se anuncia a un lector de pantalla"
        );
    });

    it("la carga es una sola fase: el why en vuelo tambien cuenta como pendiente", () => {
        // Sin el segundo término el panel vuelve a dos fases: `working…` sobre
        // la entrada vieja y después "Loading the why…" sobre la nueva.
        assert.ok(
            /m\.busy === true \|\| \(m\.why !== undefined && m\.why\.state === "loading"\)/.test(html),
            "el estado pendiente tiene que cubrir busy y el why en vuelo"
        );
        assert.ok(!html.includes('note("working…")'), "la nota de working la reemplaza el esqueleto");
    });

    it("el esqueleto no se dibuja antes del delay que evita el parpadeo", () => {
        // Sin el delay, una navegación rápida muestra el esqueleto un frame y
        // desaparece: peor que no mostrar nada.
        assert.ok(/const SKELETON_DELAY_MS = \d+;/.test(html));
        assert.ok(/showTimer = setTimeout\(paintSkeleton, SKELETON_DELAY_MS\)/.test(html));
        // Y con el panel todavía en blanco no hay parpadeo que evitar: ahí el
        // esqueleto entra ya, o la vista recién reabierta se queda vacía.
        assert.ok(/if \(painted === undefined\) \{\s*\/\/[^]*?paintSkeleton\(\);/.test(html));
    });

    it("un why lento no retiene la entrada indefinidamente", () => {
        assert.ok(/const WHY_WAIT_MS = \d+;/.test(html));
        assert.ok(/Date\.now\(\) - pendingSince >= WHY_WAIT_MS/.test(html), "falta el techo de espera del why");
    });

    it("los controles no actuan sobre una entrada que ya no es la dibujada", () => {
        // El `disabled` no alcanza: entre el clic y el esqueleto hay una ventana
        // en la que sigue en pantalla la entrada anterior, y "File" abriría el
        // archivo equivocado.
        assert.ok(/function stale\(\) \{ return painted !== model; \}/.test(html));
        assert.ok(/if \(stale\(\)\) \{ return; \}\s*vscode\.postMessage/.test(html));
    });

    it("el esqueleto se anuncia a un lector de pantalla y respeta reduced-motion", () => {
        // Bloques grises son invisibles para quien no los ve: sin el texto, el
        // panel queda mudo justo mientras carga.
        assert.ok(/body\.setAttribute\("role", "status"\)/.test(html));
        assert.ok(/body\.setAttribute\("aria-busy", "true"\)/.test(html));
        assert.ok(/el\("span", "sr-only", "Loading the entry…"\)/.test(html));
        assert.ok(/el\("span", "sr-only", "Loading the why…"\)/.test(html));
        assert.ok(html.includes("prefers-reduced-motion: reduce"), "el pulso es decoración, no información");
    });

    it("dibuja los cuatro estados del why y los cinco estados vacíos", () => {
        for (const state of ["present", "absent", "failed"]) {
            assert.ok(html.includes(`"${state}"`), `falta el estado ${state} del why`);
        }
        for (const situation of ["no-review", "out-of-range", "cli-missing", "cli-outdated"]) {
            assert.ok(html.includes(`"${situation}"`), `falta el estado vacío ${situation}`);
        }
    });

    it("nombra el minimo de CLI desde MIN_CLI_VERSION (cli-missing y cli-outdated)", () => {
        assert.ok(
            html.includes(`The git-review CLI (${MIN_CLI_VERSION} or newer) was not found.`),
            "cli-missing debe citar el minimo actual"
        );
        assert.ok(
            html.includes(`The installed git-review CLI is older than ${MIN_CLI_VERSION}.`),
            "cli-outdated debe citar el minimo actual"
        );
    });

    it("cli-missing y cli-outdated recomiendan npm con Copy y otras opciones", () => {
        assert.ok(html.includes("Install with npm (recommended):"));
        assert.ok(html.includes("Update with npm (recommended):"));
        assert.ok(html.includes("npm install -g git-review-workflow"));
        assert.ok(html.includes("npm install -g git-review-workflow@latest"));
        assert.ok(html.includes('type: "copyCliInstall"'));
        assert.ok(html.includes('kind: "install"') || html.includes('kind: kind'));
        assert.ok(html.includes('button("Other install options", "installCli", "link")'));
        // Ya no hay un primary que solo abre el README.
        assert.ok(!html.includes('button("Install the CLI"'));
        assert.ok(!html.includes('button("Update the CLI"'));
    });

    it("el pie scrollea entero y ninguna seccion abierta scrollea por dentro", () => {
        // Una barra por seccion abierta partia el pie en cajas que se recortaban
        // por separado, ninguna capaz de mostrar su seccion entera. La barra es
        // una sola y es la del pie, como el JScrollPane del plugin de JetBrains
        // y el ScrollViewer del de Visual Studio.
        assert.ok(
            /\.pane-footer \{[^}]*max-height: 55%;[^}]*overflow-y: auto;/.test(html),
            "el unico contenedor scrolleable del pie es el pie, y va capado al 55%"
        );
        assert.ok(
            !/\.tools\[open\] \.tools-inner \{[^}]*overflow: auto/.test(html),
            "una seccion abierta no se recorta a si misma"
        );
        assert.ok(
            !/:has\(\.tools\[open\] ~ \.tools\[open\]\)/.test(html),
            "sin reparto entre secciones: cada una pide el alto de su contenido"
        );
        assert.ok(
            /\.tools\[open\] \.tools-body \{\s*grid-template-rows: 1fr;/.test(html),
            "1fr es minmax(auto, 1fr): el track abierto nunca baja del min-content"
        );
    });

    it("el inventario solo ofrece Continue sobre una fila guardada y resumible", () => {
        // Las dos guardas son lo que evita ofrecer una accion que el verbo
        // rechazaria; sin ellas el boton queda para cualquier fila.
        assert.ok(/if \(review\.saved\) \{/.test(html), "solo las guardadas llevan accion");
        assert.ok(
            /go\.disabled = model\.busy \|\| !review\.resumable/.test(html),
            "una fila no resumible, o una mutacion en curso, deshabilitan el boton"
        );
        assert.ok(/button\("Continue", "continueReview", null, null, index\)/.test(html));
    });

    it("las acciones del inventario van en una fila debajo de la meta", () => {
        // No en la misma flex que "step · 2/4": en sidebar angosto eso
        // partía los botones a medias. Meta, y debajo .rev-actions compactas.
        assert.ok(html.includes('el("div", "rev-meta", reviewMeta(review))'));
        assert.ok(html.includes('el("div", "rev-actions")'));
        assert.ok(html.includes(".rev-actions"), "estilo de la fila de botones");
        assert.ok(html.includes("flex: 0 1 auto") || html.includes("width: auto"),
            "botones del inventario no toman todo el ancho del sidebar");
    });

    it("un Continue deshabilitado dice por que lo esta", () => {
        assert.ok(/go\.title = review\.orphan/.test(html), "el motivo depende de la fila");
        assert.ok(html.includes("use Discard") || html.includes("Discard"),
            "huerfana guardada: apunta a Discard en el panel");
        assert.ok(html.includes("You are already reviewing this branch"));
    });

    it("una review rota en el inventario se borra a un clic", () => {
        assert.ok(/function reviewMeta\(review\)/.test(html));
        assert.ok(html.includes('button(review.orphan ? "Delete leftover" : "Delete", "discardInventory"'),
            "rota/pausada llevan boton discardInventory");
        // El tooltip dice qué se borra, no qué comando corre.
        assert.ok(html.includes("Delete this paused review and its edits"),
            "el hover de una pausada nombra lo que se pierde");
        assert.ok(html.includes("Delete this leftover branch"),
            "y el de una rota nombra la rama");
    });

    it("la seccion Edits you extracted se dibuja sola y solo con filas", () => {
        assert.ok(html.includes('toolsSection("Edits you extracted"'),
            "es una seccion plegada del pie, como los ordenes terminados");
        assert.ok(/if \(!model\.fixes \|\| model\.fixes\.length === 0\) \{\s*return null;/.test(html),
            "sin ramas de fixes no hay seccion vacia");
    });

    it("Discard all corre clean --fixes-only sin rama, nunca el cleanReview de mas alcance", () => {
        // discardAllFixes resuelve a `clean --fixes-only` sin rama, que por diseno
        // de clean nunca toca review/*. cleanReview es el "clean" a secas que si
        // se lleva las review/* vivas: mas alcance del que esta seccion promete.
        assert.ok(html.includes('button("Discard all", "discardAllFixes")'),
            "el boton de la seccion posta discardAllFixes");
        assert.ok(!/"cleanReview"[^)]*fixes/.test(html), "la seccion no invoca cleanReview");
    });

    it("la fila de fixes nombra el verbo y apaga la rama en la que estas", () => {
        assert.ok(html.includes('iconButton("trash", "discardFixes", "Discard the extracted edits"'),
            "un solo control, destructivo y con nombre accesible");
        assert.ok(html.includes("discard.disabled = model.busy || fixes.current;"),
            "la current no se puede borrar: la CLI la saltea");
        assert.ok(html.includes("You are on this branch; switch away first"));
        assert.ok(html.includes("Delete this branch of edits"));
    });

    it("el badge de una fila de fixes dice los cuatro estados y no los pliega", () => {
        assert.ok(html.includes('return "empty";'));
        assert.ok(html.includes('return "merged";'));
        assert.ok(html.includes('return "unmerged";'));
        assert.ok(html.includes('return "unknown";'));
    });

    it("una review activa en otra rama explica por que no hay botones", () => {
        // Sin saved ni orphan no hay verbo seguro: badge ? con title al hover.
        assert.ok(html.includes("function inventoryHelpTitle(review)"));
        assert.ok(html.includes("Still active — switch to this branch to work on it."));
        assert.ok(html.includes("Finish waiting on") || html.includes("use Undo above"));
        assert.ok(html.includes("badge help") || html.includes('"badge help"'));
        assert.ok(/help:\s*\[/.test(html), "el ? de ayuda es un path SVG inline");
    });

    it("una review readonly (compare) avisa y no sugiere finish en el panel", () => {
        // Finish vive en view/title y se oculta con gitReview.readonly; el
        // webview solo muestra la nota para que el revisor entienda por que.
        assert.ok(
            /if \(model\.readonly\) \{/.test(html) || /model\.readonly/.test(html),
            "el panel lee readonly del modelo"
        );
        assert.ok(
            html.includes("read-only") || html.includes("Read-only") || html.includes("compare"),
            "nota visible de compare de solo lectura"
        );
    });

    it("no-review ofrece compare y walkthrough en el pie; finish-pending no", () => {
        // finish-pending es una pantalla propia de post-cierre, sin empty state
        // ni pie plegable: cada seccion del footer es un <details> por defecto.
        assert.ok(html.includes('function renderCompareSection(model)'));
        assert.ok(html.includes('function renderEmptyStartBlock(model)'));
        assert.ok(html.includes('function renderPaneFooter(model)'));
        assert.ok(html.includes('function renderSetup(model)'));
        assert.ok(html.includes('function renderSettings(model)'));
        assert.ok(html.includes('el("details", "tools")'));
        assert.ok(html.includes('"Compare"'));
        assert.ok(
            !html.includes('toolsSection("Other actions"'),
            "el titulo que no nombraba su contenido no vuelve"
        );
        assert.ok(html.includes('"Settings"'));
        assert.ok(html.includes("compareSectionOpen"), "el toggle sobrevive al redibujado del modelo");
        assert.ok(html.includes("settingsOpen"), "Settings sobrevive al redibujado");
        // Split Outline/Timeline solo con base: setup (sin base) no usa fills.
        assert.ok(html.includes("!model.noBaseConfigured") || html.includes("model.noBaseConfigured"));
        assert.ok(html.includes(".pane-footer"), "footer anclado al pie");
        assert.ok(html.includes(".pane-body"), "cuerpo scrolleable encima del footer");
        assert.ok(html.includes("max-height: 55%"), "el footer no borra el body al abrir");
        assert.ok(html.includes("grid-template-rows"), "apertura animada 0fr→1fr");
        assert.ok(html.includes('el("div", "pane-main")'), "split body+footer en no-review con base");
        assert.ok(html.includes('button("Compare revisions", "compareReview")'));
        // La etiqueta sigue al estado que reporta la CLI: el mismo verbo crea y
        // actualiza, y "Init" sobre un archivo con contenido prometeria lo que
        // ese verbo ya no hace.
        assert.ok(html.includes('button(initLabel, "walkthroughInit", null, null, 0)'));
        assert.ok(html.includes('"Init"') && html.includes("actionLabel"));
        assert.ok(html.includes('button("Build", "walkthroughBuild", null, null, 0)'));
        // Los dos verbos son la botonera de la FILA, no un bloque suelto encima:
        // sin esto la palabra "Walkthrough" se decia tres veces seguidas.
        assert.ok(
            !html.includes('"Walkthrough: Init"') && !html.includes('"Walkthrough: Build"'),
            "el prefijo se va del panel: el titulo de la seccion ya lo dice"
        );
        const walkSection = /function renderWalkthroughSection\(model, guides\) \{([^]*?)\n {2}\}/.exec(html)?.[1] ?? "";
        assert.ok(walkSection.length > 0, "no se encontro renderWalkthroughSection");
        assert.ok(
            !walkSection.includes("walkthroughInit") && !walkSection.includes("walkthroughBuild"),
            "init y build los dibuja la fila, no la seccion"
        );
        assert.ok(html.includes("renderCompareSection"), "Compare en el pie compartido");
        assert.ok(html.includes('case "no-review"') && html.includes("renderEmptyStartBlock"));
        assert.ok(html.includes("noBaseConfigured") && html.includes("renderSetup"));
        // Setup sin base tiene que hacer la pregunta, no describir la pantalla:
        // el parrafo de abajo es respaldo, no el unico dato para contestarla.
        assert.ok(
            html.includes("Which branch do pull requests land on in this repo?"),
            "renderSetup hace la pregunta que la pantalla existe para contestar"
        );
        assert.ok(
            html.includes("Reviews compare the branch you are reading against it"),
            "y sigue diciendo para que se usa la base"
        );
        assert.ok(html.includes('"setRemote"') || html.includes("'setRemote'") || html.includes("setRemote"));
        const pendingBranch = /case "finish-pending": \{([^]*?)\n {6}case "out-of-range"/.exec(html)?.[1] ?? "";
        assert.ok(pendingBranch.length > 0, "no se encontro el caso finish-pending");
        assert.ok(
            !pendingBranch.includes("renderEmptyStartBlock")
            && !pendingBranch.includes("renderCompareSection")
            && !pendingBranch.includes("renderPaneFooter")
            && !pendingBranch.includes("renderSetup"),
            "finish-pending no reutiliza el empty state de no-review"
        );
        const newCheckout = /if \(model\.finishWorkspace\) \{([^]*?)\} else \{/.exec(pendingBranch)?.[1] ?? "";
        assert.ok(
            newCheckout.includes("This folder still shows the whole PR as uncommitted changes. Switching branches here would take them along."),
            "tras un cierre en otra carpeta avisa que esta sigue en la review"
        );
    });

    it("no-review ofrece cuatro enlaces de Support; finish-pending no", () => {
        // Orden fijo del footer: Walkthrough -> ordenes terminados -> Compare
        // -> Settings -> Support.
        assert.ok(html.includes("function renderSupport("));
        assert.ok(html.includes('"Support"'));
        assert.ok(html.includes("supportOpen"), "el toggle sobrevive al redibujado del modelo");
        assert.ok(html.includes('type: "openSupport"') || html.includes("type: \"openSupport\""));
        assert.ok(html.includes('"star"') || html.includes("'star'"));
        assert.ok(html.includes('"bug"') || html.includes("'bug'"));
        assert.ok(html.includes("Star on GitHub"));
        assert.ok(html.includes("Report a bug"));
        assert.ok(html.includes('"sponsor":"Sponsor"'));
        assert.ok(html.includes('"contact":"Contact"'));
        assert.ok(!html.includes("GitHub repository"), "repo y star eran la misma URL: solo star");
        assert.ok(html.includes("renderPaneFooter") && html.includes("renderSupport"));
        const footer = /function renderPaneFooter\(model\) \{([^]*?)\n {2}\}/.exec(html)?.[1] ?? "";
        const walkIdx = footer.indexOf("renderWalkthroughSection");
        const spentIdx = footer.indexOf("renderSpentDrafts");
        const compareIdx = footer.indexOf("renderCompareSection");
        const settingsIdx = footer.indexOf("renderSettings");
        const supportIdx = footer.indexOf("renderSupport");
        // Compare monta algo fuera de la review que estas por hacer, asi que va
        // debajo de las dos secciones que si son de ella.
        assert.ok(walkIdx >= 0 && spentIdx > walkIdx, "los ordenes terminados van debajo de Walkthrough");
        assert.ok(spentIdx >= 0 && compareIdx > spentIdx, "Compare va debajo de los ordenes terminados");
        assert.ok(compareIdx >= 0 && settingsIdx > compareIdx, "Settings va debajo de Compare");
        assert.ok(settingsIdx >= 0 && supportIdx > settingsIdx, "Support va debajo de Settings");
        const pendingBranch = /case "finish-pending": \{([^]*?)\n {6}case "out-of-range"/.exec(html)?.[1] ?? "";
        assert.ok(
            !pendingBranch.includes("renderSupport") && !pendingBranch.includes("openSupport"),
            "finish-pending no dibuja Support"
        );
    });

    it("error y out-of-range ofrecen How to fix it con el stderr de la CLI", () => {
        assert.ok(html.includes('case "out-of-range"'));
        assert.ok(html.includes('case "error"'));
        // Ambos empty states cablean el mismo boton: el stderr de la CLI ya
        // trae el how-to y el host lo re-muestra.
        const howTo = 'button("How to fix it", "outOfRangeHelp", "primary")';
        const outOfRangeIdx = html.indexOf('case "out-of-range"');
        const errorIdx = html.indexOf('case "error"');
        assert.ok(outOfRangeIdx >= 0 && errorIdx >= 0);
        assert.ok(html.includes(howTo));
        assert.ok(
            html.slice(errorIdx, errorIdx + 400).includes("outOfRangeHelp"),
            "error debe ofrecer How to fix it como out-of-range"
        );
    });

    it("el mensaje del inventario lleva un indice, nunca el nombre de la rama", () => {
        // El nombre viaja al panel para mostrarlo; lo que vuelve es la posicion,
        // que el host resuelve contra su propio inventario.
        assert.ok(
            /\{type: message, index: index\}/.test(html),
            "el unico dato de un mensaje es el indice"
        );
        assert.ok(
            !/postMessage\([^)]*\bname\b/.test(html),
            "el nombre de la rama no vuelve del webview"
        );
    });

    it("modo whole dibuja la lista de archivos, no un mensaje fijo de 'sin walkthrough' (FR-010)", () => {
        // El mensaje de "sin walkthrough" no puede ser incondicional: sin atarlo
        // a model.files, la lista nunca se dibuja.
        assert.ok(
            !/appendChild\(empty\("This review has no walkthrough[^)]*\)\);\s*\}\s*else if \(model\.current\)/.test(
                html
            ),
            "el mensaje de 'sin walkthrough' ya no puede ser incondicional en whole"
        );
        assert.ok(/model\.files\.forEach/.test(html), "falta el recorrido de la lista de archivos");
        assert.ok(
            /button\(file\.display, "openChange", [^,]+, "diff", file\.position\)/.test(html),
            "cada fila tiene que abrir el diff de su propia entrada por posición, no la actual"
        );
    });

    it("whole marca la ultima fila abierta, y solo desde el modelo", () => {
        // La marca sale de `lastOpened` del modelo: si alguien la ata a una
        // variable del propio webview, muere cada vez que la vista se reconstruye
        // y deja de sobrevivir al cierre del editor.
        assert.ok(
            /if \(file\.display === model\.lastOpened\) \{/.test(html),
            "la marca tiene que decidirse comparando contra el modelo"
        );
        assert.ok(/row\.className = "file-row opened"/.test(html));
        assert.ok(/row\.setAttribute\("aria-current", "true"\)/.test(html), "la marca no puede ser sólo visual");
        assert.ok(html.includes(".file-row.opened"), "y necesita su regla de estilo");
        assert.ok(
            /\.file-row\.opened \{[^}]*border-left-color: var\(--vscode-textLink-foreground\)/.test(html),
            "en alto contraste el fondo solo no alcanza: hace falta la barra del margen"
        );
    });

    it("whole ofrece abrir todos los cambios juntos, sin indice de fila", () => {
        // El equivalente del diff que step abre por commit. Sin índice: la
        // unidad acá es el rango entero, no una de las filas.
        assert.ok(
            /button\("Diff", "openAllChanges", null, "diff"\)/.test(html),
            "falta el control que abre el rango completo"
        );
        assert.ok(/allButton\.title = "[^"]+"/.test(html), "en esta pantalla 'Diff' a secas se confunde con el de la fila");
        const filesBody = /function renderFiles\(model\) \{([^]*?)\n  \}/.exec(html)?.[1] ?? "";
        assert.ok(filesBody.length > 0, "no se encontró renderFiles para afirmar sobre él");
        assert.ok(filesBody.includes('"openAllChanges"'), "el control vive en la lista de whole");
        assert.ok(
            !/openAllChanges", null, "diff", /.test(html),
            "abrir todo el rango no lleva índice de entrada"
        );
    });

    it("un rango sin archivos en whole dice explícitamente que no hay nada, sin lista rota (FR-007)", () => {
        assert.ok(
            html.includes("This review's range does not touch any files."),
            "falta el mensaje explícito del rango vacío"
        );
        assert.ok(/model\.files\.length === 0/.test(html), "el vacío tiene que decidirse por files, no por el modo");
    });

    it("whole no dibuja controles de navegación ni posición de cursor", () => {
        // La lista es un inventario: renderNavRow (prev/next) sólo puede llamarse
        // fuera de la rama de whole.
        const wholeBranch = /if \(model\.mode === "whole"\) \{([^]*?)\} else if \(model\.current\)/.exec(html)?.[1] ?? "";
        assert.ok(!wholeBranch.includes("renderNavRow"), "whole no tiene extremos que deshabilitar");
    });

    it("sin reviews en el repositorio el estado vacio queda como estaba", () => {
        // Sin filas no se monta el inventario ni el separador after-inv: solo
        // Start en el body + footer (Walkthrough / Compare / Support).
        assert.ok(
            /if \(reviews\.length > 0\) \{/.test(html),
            "el inventario solo se dibuja cuando hay filas"
        );
        assert.ok(html.includes("Reviews in this repository"));
        assert.ok(html.includes("after-inv"), "con filas el Start lleva separador bajo el inventario");
    });

    // ── finish (contracts/finish-state.md) ──────────────────────────────────

    it("finish-conflict entra por la rama de review, no por el estado vacio (FR-027)", () => {
        assert.ok(
            /if \(model\.situation !== "review" && model\.situation !== "finish-conflict"\) \{/.test(html),
            "finish-conflict tiene que seguir mostrando mode/branch/current, no un estado vacio"
        );
        assert.ok(
            /if \(model\.situation === "finish-conflict"\) \{ body\.appendChild\(renderFinishConflictBanner\(model\)\); \}/.test(html),
            "falta insertar el banner cuando el situation es finish-conflict"
        );
    });

    it("el banner de finish-conflict ofrece deshacer y continuar, sin controles de navegacion", () => {
        const bannerBody = /function renderFinishConflictBanner\(model\) \{([^]*?)\n {2}\}/.exec(html)?.[1] ?? "";
        assert.ok(bannerBody.length > 0, "no se encontro renderFinishConflictBanner para afirmar sobre el");
        assert.ok(bannerBody.includes('"Undo", "undoFinish"'));
        assert.ok(bannerBody.includes('"Continue", "resumeFinish"'));
        assert.ok(bannerBody.includes("renderFinishCheckoutRow(model)"));
        assert.ok(html.includes('button("Open result", "openFinishResult"'));
        // Los controles de navegacion se retiran, no solo se deshabilitan: un
        // boton disabled sigue dejando ver una secuencia que ya no corresponde
        // recorrer.
        assert.ok(
            /if \(!model\.navigationLocked\) \{ body\.appendChild\(renderNavRow\(model\)\); \}/.test(html),
            "renderEntry/renderPending tienen que retirar renderNavRow bajo navigationLocked"
        );
    });

    it("finish-pending explains that staged edits need a commit before a branch switch", () => {
        const pendingBranch = /case "finish-pending": \{([^]*?)\n {6}case "out-of-range"/.exec(html)?.[1] ?? "";
        assert.ok(pendingBranch.length > 0, "no se encontro el caso finish-pending en renderEmptyState");
        // Cierre ya hecho: el panel ancla al destino de las edits y al undo,
        // no a un empty state de "empezá otra cosa".
        assert.ok(
            pendingBranch.includes('"Your edits are staged and ready to commit to " + destination + ". Commit them before switching branches."'),
            "el copy debe decir que las edits staged no pertenecen al destino hasta el commit"
        );
        assert.ok(
            pendingBranch.includes("Commit and push"),
            "tiene que recordar commitear y pushear las edits staged"
        );
        assert.ok(pendingBranch.includes("undoFinish"));
        assert.ok(
            pendingBranch.includes('"Keep edits & remove Undo", "cleanReview"'),
            "el que cierra el limbo del undo dice que cierra el ciclo, no solo Clean"
        );
        assert.ok(pendingBranch.includes('"Undo Finish", "undoFinish"'));
        assert.ok(pendingBranch.includes("You can still undo this finish."));
        // El copy no nombra --abort ni --keep-fixes: son los dos botones dibujados
        // debajo (ver AGENTS.md, "La copy de los paneles").
        assert.ok(
            !pendingBranch.includes("--keep-fixes") && !pendingBranch.includes("--abort"),
            "el copy no nombra los comandos que sus propios botones corren"
        );
        assert.ok(
            !pendingBranch.includes("renderEmptyStartBlock") && !pendingBranch.includes("startReview"),
            "Start no va en finish-pending (palette / terminal si hace falta)"
        );
        assert.ok(
            !pendingBranch.includes("renderInventory"),
            "sin inventario: el flujo mental es cerrar o deshacer este finish"
        );
    });

    it("finish-pending nombra el destino real de las ediciones, no la rama de la review (M2)", () => {
        const pendingBranch = /case "finish-pending": \{([^]*?)\n {6}case "out-of-range"/.exec(html)?.[1] ?? "";
        assert.ok(pendingBranch.length > 0, "no se encontro el caso finish-pending en renderEmptyState");
        // El mismo computo que finishReview.ts: onto -> la rama del PR,
        // sin onto -> review-fixes/<x>, nunca "review/<x>" a secas.
        assert.ok(
            pendingBranch.includes('"review-fixes/" + source'),
            "sin --onto-source el destino tiene que ser review-fixes/<x>"
        );
        assert.ok(
            /pending\.onto \? source/.test(pendingBranch),
            "con --onto-source el destino tiene que ser la propia rama del PR, no review/<x>"
        );
    });

    it("el ciclo de vida no se dibuja en el webview: vive en view/title", () => {
        // Finish / Save / Cancel son iconos del chrome del panel (package.json
        // view/title). Duplicarlos acá partía el trio y gastaba el sidebar.
        const barBody = /function renderBar\(model, loading\) \{([^]*?)\n  \}/.exec(html)?.[1] ?? "";
        assert.ok(barBody.length > 0, "no se encontro renderBar para afirmar sobre el");
        assert.ok(!barBody.includes("saveReview"), "Save no va en la barra del webview");
        assert.ok(!barBody.includes("abortReview"), "Cancel no va en la barra del webview");
        assert.ok(!barBody.includes("finishReview"), "Finish no va en la barra del webview");
        assert.ok(!html.includes("Save for later"));
        assert.ok(!html.includes("Cancel review"));
    });

    it("el enfasis de la fila del borrador sigue al progreso, con el orden fijo", () => {
        // Mientras falten entradas el paso siguiente es llenar el borrador;
        // recien con el orden completo lo es arrancar la review. El ORDEN no
        // se mueve: reordenar los botones bajo el cursor es hostil.
        assert.ok(
            /const filled = draft\.total > 0 && draft\.annotated >= draft\.total/.test(html),
            "el progreso decide el enfasis"
        );
        assert.ok(
            /button\("Copy for agent", "copyDraftPrompt", filled \? null : "primary", null, index\)/.test(html),
            "Copy for agent es el primary mientras el borrador este incompleto"
        );
        assert.ok(
            /button\("Validate and start", "startFromDraft", filled \? "primary" : null, null, index\)/.test(html),
            "Validate and start toma el primary recien con el orden completo"
        );
    });

    it("0/0 no es un borrador completo: el enfasis se queda en Copy for agent", () => {
        // La CLI emite 0/0 tanto para un borrador vaciado a mano como para el que
        // un agente recien esta escribiendo (el watcher dispara con el primer
        // Changed, antes del primer "## N."). Leerlo como "completo" manda el
        // enfasis a Validate and start, que ahi esta deshabilitado sin remedio.
        // Se evalua la expresion real del panel, no su texto.
        const expr = /const filled = ([^;]+);/.exec(html)?.[1] ?? "";
        assert.ok(expr.length > 0, "no se encontro la expresion de filled en renderDraft");
        const filled = new Function("draft", "return (" + expr + ");") as (
            draft: {annotated: number; total: number}
        ) => boolean;

        assert.strictEqual(filled({annotated: 0, total: 0}), false, "0/0 no declara ninguna entrada");
        assert.strictEqual(filled({annotated: 0, total: 5}), false, "0/5 esta vacio de anotaciones");
        assert.strictEqual(filled({annotated: 3, total: 9}), false, "3/9 sigue incompleto");
        assert.strictEqual(filled({annotated: 1, total: 1}), true, "1/1 si esta completo");
        assert.strictEqual(filled({annotated: 9, total: 9}), true, "9/9 si esta completo");
    });

    it("los cuatro controles estan siempre: lo que cambia es el enabled", () => {
        // Cuando Validate and start desaparecia, cada fila armaba su propia
        // botonera y ninguna se alineaba con la de al lado.
        const draftFn = html.slice(
            html.indexOf("function renderDraft("),
            html.indexOf("function renderDrafts(")
        );
        assert.ok(draftFn.length > 0, "no se encontro renderDraft para afirmar sobre el");
        assert.ok(
            !/if \(draft\.startable\)/.test(draftFn),
            "ningun control de la fila se dibuja detras de una guarda de presencia"
        );
        for (const id of ["copyDraftPrompt", "startFromDraft", "openDraft", "discardDraft"]) {
            assert.ok(draftFn.includes('"' + id + '"'), id + " se dibuja en toda fila");
        }
        assert.ok(
            /go\.disabled = model\.busy \|\| !draft\.startable \|\| !filled;/.test(draftFn),
            "los dos motivos apagan el control, no lo sacan"
        );
        assert.ok(
            draftFn.includes(
                "This file lost its header, so it cannot be checked. Delete it and write a new one."
            ),
            "un control apagado dice por que lo esta"
        );
    });

    it("Validate and start se apaga con el orden a medio escribir, y lo dice", () => {
        // annotated/total cuenta todo lo que build exige (una unidad por entrada
        // mas el heads-up), asi que annotated == total equivale a "no queda
        // ningun placeholder".
        const draftFn = html.slice(
            html.indexOf("function renderDraft("),
            html.indexOf("function renderDrafts(")
        );
        assert.ok(
            /go\.disabled = [^;]*\|\| !filled;/.test(draftFn),
            "el progreso apaga el control"
        );
        // Los dos motivos son frases distintas y el de los flags manda: sin
        // bloque de instrucciones, llenar el borrador no destraba nada.
        assert.ok(
            /go\.title = !draft\.startable$/m.test(draftFn),
            "el motivo de los flags se evalua primero"
        );
        assert.ok(
            draftFn.includes(
                "Every file still needs a number and a line saying why it matters"
            ),
            "y el del progreso dice que le falta al borrador"
        );
    });

    it("Open y Discard son los dos glifos de la cabecera, al lado del progreso", () => {
        // Con los cuatro como botones la fila medía el doble, y un boton sin caja
        // entre botones con caja se lee como deshabilitado -- un icono no.
        const draftFn = html.slice(
            html.indexOf("function renderDraft("),
            html.indexOf("function renderDrafts(")
        );
        assert.ok(
            /iconButton\("file", "openDraft", "Open the reading order", index\)/.test(draftFn),
            "Open es un glifo, y lo que se lee en voz alta nombra la fila"
        );
        assert.ok(
            /open\.title = "Open the reading order for editing"/.test(draftFn),
            "el tooltip sigue diciendo que se abre para editar"
        );
        assert.ok(
            /iconButton\("trash", "discardDraft", "Discard the reading order", index\)/.test(draftFn),
            "Discard tambien, con un nombre propio y no la etiqueta de antes"
        );
        assert.ok(
            /discard\.disabled = model\.busy/.test(draftFn),
            "el destructivo se apaga durante una mutacion"
        );
        assert.ok(
            /discard\.title = "Delete this reading order"/.test(draftFn),
            "y el hover dice que se borra, no que comando corre"
        );
        // Van en la cabecera, no en la botonera: el orden del codigo es el que
        // los pone al lado del badge.
        assert.ok(
            draftFn.indexOf('rev-head-actions') < draftFn.indexOf('el("div", "draft-actions")'),
            "los glifos se arman antes que la botonera, en la cabecera"
        );
        assert.ok(
            /head\.appendChild\(rowIcons\)/.test(draftFn),
            "y se cuelgan de la cabecera, no del cuerpo"
        );
        assert.ok(
            !/button\("(Open|Discard)"/.test(draftFn),
            "ya no queda ninguno de los dos como boton con etiqueta"
        );
        // El glifo del tacho tiene que existir en el catalogo: ICONS[name] sin
        // entrada es un throw en el render, no un icono que falta.
        assert.ok(/^    trash: \[/m.test(html), "el tacho esta en el catalogo de iconos");
    });

    it("la botonera del borrador es una grilla de dos columnas, no una fila que envuelve", () => {
        // Dos etiquetas largas no entran en una linea de anchos libres, y al
        // envolver cada fila partia en un lugar distinto: celdas iguales se
        // alinean siempre.
        assert.ok(
            /\.draft-actions \{[^}]*display: grid;[^}]*\}/.test(html),
            "grilla, no flex con wrap"
        );
        assert.ok(
            /\.draft-actions \{[^}]*grid-template-columns: 1fr 1fr;[^}]*\}/.test(html),
            "dos columnas de ancho parejo"
        );
    });

    it("el badge cierra la linea de toda fila, con los iconos a su izquierda", () => {
        // Asi los estados de las tres secciones caen en la misma columna: el
        // hueco lo toma el grupo de iconos, y el badge que sigue no abre otro.
        assert.ok(
            /\.rev-head-actions \{[^}]*margin-left: auto;[^}]*}/.test(html),
            "el grupo derecho arranca con el hueco"
        );
        assert.ok(
            html.includes(".rev-head-actions ~ .badge { margin-left: 0; }"),
            "y el badge que lo sigue no abre un segundo hueco"
        );
        for (const fn of ["renderDraft(", "renderGuide(", "renderWalkthroughRow("]) {
            const body = html.slice(html.indexOf("function " + fn));
            const icons = body.indexOf("head.appendChild(rowIcons)");
            const badge = body.indexOf('head.appendChild(el("span", "badge"');
            assert.ok(icons > 0 && badge > 0, "no se encontro la cabecera de " + fn);
            assert.ok(badge > icons, "el badge va despues de los iconos en " + fn);
        }
    });

    it("una botonera de un solo control va a la izquierda, no en media grilla", () => {
        // Una celda de 1fr con un boton adentro lo estira a media pantalla y le
        // centra el texto: se lee como un error de alineacion. La grilla es de
        // las botoneras de DOS, donde alinea una fila con la de al lado.
        for (const fn of ["renderGuide(", "renderWalkthroughRow("]) {
            const body = html.slice(html.indexOf("function " + fn), html.indexOf("function " + fn) + 4000);
            assert.ok(
                body.includes('el("div", "rev-actions")'),
                fn + " usa la botonera del inventario"
            );
            assert.ok(
                !body.includes('el("div", "draft-actions")'),
                fn + " no usa la grilla de dos columnas"
            );
        }
    });

    it("el progreso del borrador va como badge en la cabecera de la fila", () => {
        // Es un dato del largo de un badge: una linea suelta por fila
        // multiplicaba el alto del bloque por nada.
        const draftFn = html.slice(
            html.indexOf("function renderDraft("),
            html.indexOf("function renderDrafts(")
        );
        assert.ok(
            /head\.appendChild\(el\("span", "badge", draft\.annotated \+ "\/" \+ draft\.total\)\)/.test(draftFn),
            "el conteo va en la cabecera, al lado del nombre"
        );
        assert.ok(
            !/rev-meta", draft\.annotated/.test(draftFn),
            "y ya no ocupa una linea propia"
        );
    });
});
