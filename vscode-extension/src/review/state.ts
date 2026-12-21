import * as vscode from "vscode";
import {isContinueReply, parseContinueGuard} from "./continueReply";
import {hasCommentPaths} from "./commentPaths";
import {hasSaveState, parseSaveReply, SaveReply} from "./saveReply";
import {parseStateGuard} from "./staleGuard";
import {hasNavigationState, isNavigationReply, parseInlineWhy} from "./navigationReply";
import {CommentDocumentKind, CommentsReport, parseComments, parseCommentsAddReply} from "../cli/commentsPorcelain";
import {
    CandidateBranch,
    CandidateRemote,
    DraftRecord,
    EffectiveConfig,
    parseConfigPorcelain,
    GuideRecord,
    WalkthroughRecord,
} from "../cli/configPorcelain";
import {invokeGitReview, InvokeOptions} from "../cli/invoke";
import {
    BranchRecord,
    FixesRecord,
    EntryRecord,
    parseListFixes,
    parseListPorcelain,
    parsePorcelain,
    StateRecord,
    ComparisonRecord,
    StatusFinishRecord,
} from "../cli/porcelain";
import {isOutdated} from "../cli/version";
import {
    CLI_PROBE_RETRIES,
    CLI_PROBE_RETRY_DELAY_MS,
    cliLooksMissing,
    versionVerdict,
} from "./cliProbe";
import {Situation, situationFor, situationForExitCode} from "./situation";

export type {Situation} from "./situation";

export interface ReviewState {
    finishWorkspace?: string;
    continueGuard?: string;
    guard?: string;
    navigationState?: boolean;
    saveState?: boolean;
    commentsPaths?: boolean;
    inlineWhy?: string;
    /** One primary report and its comment completion share this host read id. */
    readId?: number;
    comments?: CommentsReport;
    situation: Situation;
    /** Sólo presente cuando situation === "review". */
    state?: StateRecord;
    entries: EntryRecord[];
    /**
     * Inventario de reviews del repositorio (`list --porcelain`). Se puebla
     * con `no-review` (el panel lo dibuja) y con `finish-pending` (deriva la
     * situación y el source del Clean / Undo; el panel no lista filas).
     * Dentro de una review activa no se invoca: un proceso extra por refresco
     * iría contra SC-002 (contracts/cli-invocation.md § `list --porcelain`).
     */
    branches: BranchRecord[];
    /**
     * Las ramas `review-fixes/*` que dejó un `finish` (registro `fixes` del
     * mismo `list --porcelain`, sin invocaciones nuevas). Opcional como
     * `drafts` y `guides`, que son los otros dos contenidos del pie de
     * `no-review`: dentro de una review el inventario no se invoca, y ahí la
     * ausencia es el dato — no un reporte viejo ni un `[]` que diga "no hay".
     */
    fixes?: FixesRecord[];
    /**
     * La config efectiva y las ramas candidatas de `git review config
     * --porcelain` — lo que el asistente de inicio necesita antes de que
     * exista una review (contracts/config-porcelain.md). Se puebla con
     * `no-review` y con `finish-pending` (Start sigue en la paleta), con el
     * mismo criterio que `branches`: con una review activa esto no se invoca
     * (T022a), así que en cualquier otra situación quedan ausentes, nunca un
     * reporte viejo.
     */
    config?: EffectiveConfig;
    /** Ver `config`; ausente (no `[]`) cuando el reporte no llegó, para no confundirlo con "cero candidatas". */
    candidates?: CandidateBranch[];
    /**
     * Remotos del repositorio (`remote-candidate`). Ausente cuando el reporte
     * no llegó; `[]` si llegó sin remotes (repositorio sin `git remote`).
     */
    remotes?: CandidateRemote[];
    /**
     * Borradores de walkthrough sueltos del working tree (registro `draft` de
     * `config --porcelain`, 012). Se pueblan en el mismo reporte que `config`,
     * sin invocaciones nuevas. Ausente cuando ese reporte no llegó; `[]` si
     * llegó y no hay ninguno.
     */
    drafts?: DraftRecord[];
    /**
     * Las dos guías de autoría (registro `guide` de `config --porcelain`), en el
     * orden de la CLI y siempre las dos. Ausente cuando ese reporte no llegó;
     * `[]` con una CLI que no conoce el registro.
     */
    guides?: GuideRecord[];
    /**
     * El walkthrough del autor para la rama que está puesta (registro
     * `walkthrough` de `config --porcelain`). Llega en el mismo reporte que
     * `config`, sin invocaciones nuevas. Ausente cuando ese reporte no llegó, y
     * también con una CLI anterior al registro -- que es lo mismo para el panel:
     * sin fila no hay bloque.
     */
    walkthrough?: WalkthroughRecord;
    /**
     * Asunto y autor de cada commit de la secuencia, por `position`. Sólo en
     * modo step, y sólo con una CLI que los reporte: ausentes significa "esta
     * CLI no los provee", no "esta review no los tiene" (FR-003/FR-004).
     */
    subjects?: Map<number, string>;
    authors?: Map<number, string>;
    /**
     * Base contra la que se armó el rango. Sólo en modo whole, y sólo si hay
     * una registrada: sin base el registro no llega, y eso no es un error.
     */
    base?: string;
    /**
     * Archivos del commit actual en modo step (registros `file`). Ausente o
     * vacío fuera de step o cuando el commit no toca paths. No son las
     * entradas de la secuencia (`entries` sigue siendo commits).
     */
    files?: EntryRecord[];
    /**
     * El cierre trabado que llevó a `situation === "finish-conflict"`
     * (contracts/finish-state.md). Ausente en cualquier otra situación — el
     * cierre `pending` que lleva a `finish-pending` no vive acá, sino en la
     * fila `finish` del `BranchRecord` correspondiente dentro de `branches`,
     * que es donde `list --porcelain` lo reporta.
     */
    finish?: StatusFinishRecord;
    /**
     * Compare de solo lectura (`status --porcelain` → registro `readonly`).
     * Ausente cuando la CLI no lo emitió; no se inventa `false`.
     */
    readonly?: true;
    comparison?: ComparisonRecord;
    /**
     * Walk solo-keys (`status --porcelain` → registro `keys`). Ausente cuando
     * la CLI no lo emitió; no se inventa `false`.
     */
    keysOnly?: true;
    /**
     * El orden de lectura es el borrador del revisor (`status --porcelain` →
     * registro `draft`, 011). Ausente cuando la CLI no lo emitió.
     */
    draft?: true;
    /**
     * Ruta absoluta de ese borrador, tal como la reportó la CLI (012). Aparte
     * del booleano: la presencia es la presencia, y el cliente abre esta ruta
     * en vez de armarla.
     */
    draftPath?: string;
    /** stderr crudo de la CLI; presente en error/out-of-range/cli-missing/cli-outdated. */
    stderr?: string;
}

export type ReviewStateOptions = InvokeOptions;

const EMPTY_ARRAYS = {
    entries: [] as EntryRecord[],
    branches: [] as BranchRecord[],
};

/** Lo que el sondeo de `--version` encontró, cuando encontró algo que reportar. */
interface VersionIssue {
    situation: Situation;
    stderr?: string;
}

/**
 * Corre `--version` y traduce el resultado a `cli-missing`/`cli-outdated`, o
 * `undefined` si la CLI está presente y al día (contracts/cli-invocation.md
 * § "git review --version").
 *
 * Declarar la ausencia pide EVIDENCIA de ausencia (`versionVerdict`), no un
 * fallo cualquiera: durante el arranque del host la primera invocación es la
 * que más chances tiene de salir mal por motivos que no son la CLI, y ahí el
 * cartel de instalar aparecía arriba de una CLI instalada. Sin evidencia se
 * reintenta, y el panel espera en vez de afirmar.
 */
async function checkCliVersion(options: ReviewStateOptions): Promise<VersionIssue | undefined> {
    let probe = await invokeGitReview("--version", [], options);
    let verdict = versionVerdict(probe);
    // Un veredicto sin evidencia se reintenta ANTES de publicar nada: el panel
    // sigue sin modelo (su superficie de espera) y lo que el revisor ve es una
    // demora, no un diagnóstico que hay que desmentir diez segundos después.
    for (let attempt = 0; verdict === "unknown" && attempt < CLI_PROBE_RETRIES; attempt++) {
        await new Promise((resolve) => setTimeout(resolve, CLI_PROBE_RETRY_DELAY_MS));
        probe = await invokeGitReview("--version", [], options);
        verdict = versionVerdict(probe);
    }
    if (verdict === "ok") {
        // Sin línea de versión no hay nada que comparar: la CLI contestó, y el
        // `status` que sigue es mejor juez que `isOutdated("")`, que da `true`.
        const version = probe.stdout.trim();
        return version !== "" && isOutdated(version) ? {situation: "cli-outdated"} : undefined;
    }
    // Una CLI que tarda es lo contrario de una CLI que no está — un proceso que
    // no existe no demora en no existir. Ofrecer ahí "instalá con npm" manda a
    // instalar lo que ya está instalado, así que la situación es `error` y lo
    // que se dice es dónde mirar.
    if (probe.timedOut) {
        return {
            situation: "error",
            stderr:
                "`git review --version` did not finish in time and was stopped. "
                + "Run it in a terminal to see how long it takes. "
                + "See the Git Review CLI output channel.",
        };
    }
    const stderr = probe.stderr.trim();
    return {situation: "cli-missing", ...(stderr === "" ? {} : {stderr})};
}

/**
 * Corre `list --porcelain` para el inventario del estado vacío. Su fallo **no**
 * es una situación: un inventario que no se pudo leer deja el estado vacío como
 * era antes de existir esta superficie, no lo convierte en un error — la
 * situación ya la fijó `status --porcelain`, que es quien la reporta.
 */
async function listBranches(
    options: ReviewStateOptions
): Promise<{branches: BranchRecord[]; fixes: FixesRecord[]; continueGuard?: string}> {
    const result = await invokeGitReview("list", ["--porcelain"], options);
    if (result.errorCode || result.timedOut || result.exitCode !== 0) {
        return {branches: [], fixes: []};
    }
    // Una invocación, dos lecturas: las ramas de fixes viajan en la misma
    // salida que el inventario, así que la sección del pie no cuesta un proceso
    // más por refresco.
    return {
        branches: parseListPorcelain(result.stdout),
        fixes: parseListFixes(result.stdout),
        continueGuard: parseContinueGuard(result.stdout),
    };
}

/**
 * Corre `config --porcelain` para el asistente de inicio y el estado vacío
 * (contracts/cli-invocation.md § `config --porcelain`). Mismo criterio que
 * `listBranches`: su fallo **no** es una situación — deja el estado vacío
 * como estaba, sin `config` ni `candidates`, en vez de convertirlo en un error
 * que ya decidió `status --porcelain`.
 */
async function loadConfigReport(
    options: ReviewStateOptions
): Promise<{
    config?: EffectiveConfig;
    candidates: CandidateBranch[];
    remotes: CandidateRemote[];
    drafts: DraftRecord[];
    guides: GuideRecord[];
    walkthrough?: WalkthroughRecord;
}> {
    const result = await invokeGitReview("config", ["--porcelain"], options);
    if (result.errorCode || result.exitCode !== 0) {
        return {candidates: [], remotes: [], drafts: [], guides: []};
    }
    const parsed = parseConfigPorcelain(result.stdout);
    return {
        config: parsed.config,
        candidates: parsed.candidates,
        remotes: parsed.remotes,
        drafts: parsed.drafts,
        guides: parsed.guides,
        ...(parsed.walkthrough !== undefined ? {walkthrough: parsed.walkthrough} : {}),
    };
}

/**
 * Dueño del `ReviewState` derivado de la CLI (data-model.md). Nunca deriva
 * estado por su cuenta: cada `refresh()` reinvoca `git review --version` (sólo
 * cuando hace falta) y `status --porcelain`, y descarta el resultado anterior
 * (FR-001, FR-002). Aplica las dos políticas de concurrencia de research.md
 * Decisión 9: acá, coalescencia de lecturas — un refresco pedido mientras hay
 * uno en vuelo se marca "sucio" y se re-corre una sola vez al terminar.
 */
export class ReviewStateManager {
    /** Observations received before this read are covered by its result. */
    onPrimaryReadStarting?: () => void;
    // Generación en vez de booleano: invalidar mientras un checkCliVersion
    // viejo está en vuelo (p. ej. gitReview.path editado dos veces seguidas)
    // no puede dejar que ese resultado obsoleto marque la generación NUEVA
    // como verificada al volver — sería la misma clase de dato caduco que
    // Decisión 9 evita del lado de las lecturas coalescidas.
    private versionCheckGeneration = 0;
    private versionCheckedGeneration = -1;
    private current: ReviewState = {situation: "no-review", ...EMPTY_ARRAYS};
    private currentCwd?: string;
    private inFlight: Promise<ReviewState> | undefined;
    private primaryInFlight: Promise<ReviewState> | undefined;
    private resolved = false;
    private readId = 0;
    private dirty = false;
    private waiters: Array<(state: ReviewState) => void> = [];

    private readonly changeEmitter = new vscode.EventEmitter<ReviewState>();
    readonly onDidChange = this.changeEmitter.event;

    constructor(private readonly getOptions: () => ReviewStateOptions) {
    }

    get state(): ReviewState {
        return this.current;
    }

    /**
     * `false` hasta que un refresco resolvió una situación. La semilla de
     * arriba es un marcador de posición, no una respuesta: dibujarla le diría
     * al revisor en qué situación está antes de que nadie haya mirado. Mismo
     * papel que `hasResolvedState` en JetBrains y `HasResolved` en Visual
     * Studio; del lado del webview es la superficie de espera.
     */
    get hasResolved(): boolean {
        return this.resolved;
    }

    /**
     * Fuerza que el próximo `refresh()` vuelva a correr `--version` aunque ya
     * se haya verificado antes en esta activación — para cuando cambió lo que
     * `--version` podría reportar (`gitReview.path` editado en caliente).
     */
    invalidateVersionCheck(): void {
        this.versionCheckGeneration++;
    }

    /**
     * Coalescencia de lecturas: un refresco pedido mientras hay uno en vuelo
     * se marca "sucio" y espera al re-run que corre una sola vez al terminar
     * — nunca al resultado del refresco que ya estaba en vuelo cuando llegó,
     * que para ese momento puede haber quedado obsoleto.
     */
    async refresh(): Promise<ReviewState> {
        if (this.inFlight) {
            this.dirty = true;
            return new Promise<ReviewState>((resolve) => this.waiters.push(resolve));
        }

        let result: ReviewState;
        do {
            this.dirty = false;
            this.inFlight = this.readAfterPrimary();
            result = await this.inFlight;
            this.inFlight = undefined;
        } while (this.dirty);

        const waiters = this.waiters;
        this.waiters = [];
        for (const resolve of waiters) {
            resolve(result);
        }
        return result;
    }

    /** Mutations wait for authoritative primary state; documents complete independently. */
    async refreshPrimary(navigationOutput?: string): Promise<ReviewState> {
        const saved = navigationOutput ? parseSaveReply(navigationOutput) : undefined;
        const reply = saved ? {stdout: "", stderr: "", exitCode: 2} : navigationOutput && (isNavigationReply(navigationOutput) || isContinueReply(navigationOutput))
            ? {stdout: navigationOutput, stderr: "", exitCode: 0} : undefined;
        // Reserve the publication before starting it: filesystem callbacks may
        // request a read while the mutation's status/list/config is in flight.
        const pending = Promise.resolve().then(() => {
            this.onPrimaryReadStarting?.();
            return this.doRefresh(true, reply, saved);
        });
        this.primaryInFlight = pending;
        try {
            return await pending;
        } finally {
            if (this.primaryInFlight === pending) this.primaryInFlight = undefined;
        }
    }

    private async readAfterPrimary(): Promise<ReviewState> {
        // Also applies to a dirty rerun of an older background read. Waiting
        // only at refresh() entry would let that rerun supersede the mutation
        // and release its lock with the previous panel still on screen.
        while (this.primaryInFlight) await this.primaryInFlight;
        return this.doRefresh();
    }

    invalidatePendingReads(): void { this.readId++; }

    commentsForComposer(cwd: string | undefined): CommentsReport | undefined {
        const report = this.current.comments;
        if (!cwd || this.currentCwd !== cwd || this.current.readId !== this.readId || this.primaryInFlight ||
            this.versionCheckedGeneration !== this.versionCheckGeneration || !this.current.guard ||
            !report?.guard || report.loading || (report.identity !== "resolved" && report.identity !== "fresh") ||
            report.diagnostics.some(diagnostic => diagnostic.code === "read")) return undefined;
        return report;
    }

    /**
     * A row button sends an index into the last complete report the panel
     * drew. A read that a Git signal starts can publish its first phase,
     * Comments loading and without rows, before that click reaches the host.
     * Resolve the index against the report that read brings, not against the
     * empty list, so the click is not dropped.
     */
    async settledComments(): Promise<CommentsReport | undefined> {
        return this.current.comments?.loading ? (await this.refresh()).comments : this.current.comments;
    }

    captureCommentsAdd() {
        return {state: this.current, generation: this.readId};
    }

    applyCommentsAdd(snapshot: ReturnType<ReviewStateManager["captureCommentsAdd"]>, cwd: string, stdout: string, document: CommentDocumentKind): boolean {
        const reply = parseCommentsAddReply(stdout, document);
        if (!reply || this.current !== snapshot.state || snapshot.generation !== this.readId || snapshot.state.guard !== reply.before ||
            this.getOptions().cwd !== cwd) return false;
        this.setState({...snapshot.state, readId: ++this.readId, guard: reply.after, comments: reply.report}, cwd);
        return true;
    }

    dispose(): void {
        this.changeEmitter.dispose();
    }

    private setState(next: ReviewState, cwd: string | undefined): ReviewState {
        this.resolved = true;
        this.current = next;
        this.currentCwd = cwd;
        this.changeEmitter.fire(next);
        return next;
    }

    private async doRefresh(primaryOnly = false, statusReply?: Awaited<ReturnType<typeof invokeGitReview>>, saveReply?: SaveReply): Promise<ReviewState> {
        const options = this.getOptions();
        const readId = ++this.readId;
        const accept = (next: ReviewState): ReviewState => readId === this.readId ? this.setState(next, options.cwd) : this.current;
        // Sin cwd no hay `git review` que invocar (multi-root ambiguo o workspace
        // sin carpeta): no inventar un proceso en process.cwd() del host.
        if (!options.cwd) {
            return accept({
                situation: "error",
                ...EMPTY_ARRAYS,
                stderr:
                    "Open a single-folder workspace that is a git repository. git review uses one root (like the CLI cwd); multi-root is not supported.",
            });
        }
        const generation = this.versionCheckGeneration;

        if (!statusReply && (this.versionCheckedGeneration !== generation || this.current.situation === "cli-missing")) {
            const versionIssue = await checkCliVersion(options);
            if (versionIssue) {
                return accept({
                    situation: versionIssue.situation,
                    ...EMPTY_ARRAYS,
                    ...(versionIssue.stderr === undefined ? {} : {stderr: versionIssue.stderr}),
                });
            }
            // No marcar la generación como verificada si alguien invalidó
            // mientras este chequeo estaba en vuelo: ese resultado ya es
            // sobre un `gitReview.path` que dejó de ser el vigente.
            if (this.versionCheckGeneration === generation) {
                this.versionCheckedGeneration = generation;
            }
        }

        const result = statusReply ?? await invokeGitReview("status", ["--porcelain"], options);
        if (readId !== this.readId) return this.current;
        if (result.errorCode) {
            this.invalidateVersionCheck();
            // Un spawn que falló no es por sí solo una CLI ausente: con el mismo
            // criterio que el sondeo de versión, sin evidencia esto es un error
            // con su diagnóstico, y el `--version` que acaba de invalidarse lo
            // vuelve a mirar en el refresco siguiente.
            return accept({
                situation: cliLooksMissing(result.errorCode, result.stderr) ? "cli-missing" : "error",
                ...EMPTY_ARRAYS,
                stderr: result.stderr,
            });
        }
        // Un timeout llega con exitCode null y sin errorCode, o sea que caería
        // en `error` con el stderr vacío: el panel diría que algo falló sin
        // decir qué, que es lo peor que puede decir de una CLI que está sana y
        // sólo tardó. La situación sigue siendo `error` (no hay estado que
        // mostrar), pero con un diagnóstico que apunta a dónde mirar.
        if (result.timedOut) {
            return accept({
                situation: "error", ...EMPTY_ARRAYS,
                stderr:
                    "`git review status --porcelain` did not finish in time and was stopped. " +
                    "Run it in a terminal to see how long it takes; if the CLI is an old " +
                    "version, updating it may be enough. See the Git Review CLI output channel.",
            });
        }

        const baseSituation = situationForExitCode(result.exitCode);
        const commentsPending = baseSituation === "review" || baseSituation === "no-review";
        const comments = commentsPending ? {...parseComments(""), loading: true} : undefined;
        const publish = async (next: ReviewState): Promise<ReviewState> => {
            if (readId !== this.readId) return this.current;
            next = {...next, readId, guard: parseStateGuard(result.stdout), navigationState: hasNavigationState(result.stdout), saveState: hasSaveState(result.stdout), commentsPaths: hasCommentPaths(result.stdout), inlineWhy: parseInlineWhy(result.stdout)};
            accept(next);
            if (!commentsPending) return next;
            const complete = async (): Promise<ReviewState> => {
                const response = await invokeGitReview("comments", ["status", "--porcelain"], options);
                if (readId !== this.readId) return this.current;
                const report = parseComments(response.stdout);
                if (response.exitCode !== 0 || response.timedOut || response.errorCode) {
                    report.diagnostics.push({path: "", code: "read", message: response.stderr});
                }
                return accept({...next, comments: report});
            };
            if (primaryOnly) {
                void complete().catch(error => {
                    if (readId !== this.readId) return;
                    const report = parseComments("");
                    report.diagnostics.push({path: "", code: "read", message: String(error)});
                    accept({...next, comments: report});
                });
                return next;
            }
            return complete();
        };
        if (baseSituation !== "review") {
            // El inventario y la config son contenido del estado vacío de
            // `no-review` y de ningún otro: en out-of-range o error lo que hay
            // para mostrar es el stderr, y en cli-missing no hay CLI a la que
            // preguntarle. `finish-pending` se apoya en ESTE mismo inventario
            // (contracts/finish-state.md) — no agrega una invocación nueva:
            // ya se llama a `listBranches` con exit 2, sólo falta mirar si
            // trae una fila `finish … pending`.
            const inventory = baseSituation === "no-review"
                ? saveReply ? {branches: parseListPorcelain(saveReply.list), fixes: parseListFixes(saveReply.list), continueGuard: parseContinueGuard(saveReply.list)} : await listBranches(options)
                : {branches: [] as BranchRecord[], fixes: [] as FixesRecord[], continueGuard: undefined};
            const branches = inventory.branches;
            const hasFinishPending = branches.some((branch) => branch.finish?.state === "pending");
            const situation = situationFor(result.exitCode, false, hasFinishPending);
            const next: ReviewState = {
                situation,
                comments,
                ...EMPTY_ARRAYS,
                branches,
                fixes: inventory.fixes,
                continueGuard: inventory.continueGuard,
                stderr: result.stderr,
            };
            if (situation === "no-review" || situation === "finish-pending") {
                const report = saveReply ? parseConfigPorcelain(saveReply.config) : await loadConfigReport(options);
                // La señal de "el reporte llegó" es config, no el largo de
                // candidates: con esa condición, un reporte exitoso con cero
                // candidatas (un repositorio sin ramas elegibles) era
                // indistinguible de un reporte que falló (M1, revisión Fase 3).
                if (report.config !== undefined) {
                    next.config = report.config;
                    next.candidates = report.candidates;
                    next.remotes = report.remotes;
                    next.drafts = report.drafts;
                    next.guides = report.guides;
                    if (report.walkthrough !== undefined) {
                        next.walkthrough = report.walkthrough;
                    }
                }
            }
            return publish(next);
        }

        let parsed;
        try {
            parsed = parsePorcelain(result.stdout);
        } catch (err) {
            const message =
                err instanceof Error ? err.message : "failed to parse git review status --porcelain";
            return accept({
                situation: "error",
                ...EMPTY_ARRAYS,
                stderr: result.stderr.trim().length > 0 ? result.stderr : message,
            });
        }
        const isolatedClosed = parsed.finishWorkspace !== undefined && parsed.finish === undefined;
        const situation = isolatedClosed ? "finish-pending" : situationFor(result.exitCode, parsed.finish !== undefined, false);
        const next: ReviewState = {
            situation,
            comments,
            state: parsed.state,
            entries: parsed.entries,
            files: parsed.files,
            branches: isolatedClosed ? [{name: parsed.state.branch, current: true, orphan: false, saved: false,
                mode: parsed.state.mode, finish: {state: "pending", onto: false}}] : [],
        };
        if (parsed.finishWorkspace) next.finishWorkspace = parsed.finishWorkspace;
        // Se copian sólo si llegaron: asignar `undefined` explícito daría lo
        // mismo hoy, pero la ausencia es un dato y conviene que se lea como tal.
        if (parsed.subjects) {
            next.subjects = parsed.subjects;
        }
        if (parsed.authors) {
            next.authors = parsed.authors;
        }
        if (parsed.comparison) next.comparison = parsed.comparison;
        if (parsed.base !== undefined) {
            next.base = parsed.base;
        }
        if (parsed.finish !== undefined) {
            next.finish = parsed.finish;
        }
        if (parsed.readonly) {
            next.readonly = true;
        }
        if (parsed.keysOnly) {
            next.keysOnly = true;
        }
        if (parsed.draft) {
            next.draft = true;
        }
        if (parsed.draftPath !== undefined) {
            next.draftPath = parsed.draftPath;
        }
        return publish(next);
    }
}
