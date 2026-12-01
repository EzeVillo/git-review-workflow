import type {ChildProcess} from "node:child_process";
import * as path from "node:path";
import spawn from "cross-spawn";
import {logCliEnd, logCliStart} from "./cliLog";
import {STALE} from "../review/userCopy";

export interface InvokeOptions {
    /** CLI-authored guard of the state which originated a mutation. */
    expectedState?: string;
    onStateMismatch?: () => Promise<unknown>;
    /** UTF-8 body, never included in argv or CLI logs. */
    stdin?: string;
    cwd: string;
    /** Valor crudo del ajuste `gitReview.path`; vacío = invocar `git review`. */
    gitReviewPath?: string;
    timeoutMs?: number;
    signal?: AbortSignal;
    /**
     * `true` sólo para `start`: agrega `GIT_TERMINAL_PROMPT=0` y apunta
     * `GIT_ASKPASS`/`SSH_ASKPASS` al no-op de `scripts/askpass-noop.js`, para que
     * un `fetch` que necesita credenciales falle rápido con el diagnóstico de
     * git en vez de colgarse esperando un TTY que no existe (research.md
     * Decisión 5 de `005`).
     */
    network?: boolean;
}

export interface InvokeResult {
    stdout: string;
    stderr: string;
    /** null cuando el proceso nunca llegó a correr (p. ej. ENOENT). */
    exitCode: number | null;
    /** Código de error de Node cuando el spawn falló (p. ej. "ENOENT"). */
    errorCode?: string;
    /**
     * La invocación se cortó por timeout: llega con `exitCode: null` sin
     * `errorCode`, indistinguible de un proceso muerto por su cuenta — pero el
     * diagnóstico es el opuesto (CLI viva pero lenta, no rota).
     */
    timedOut?: true;
}

const READ_TIMEOUT_MS = 15000;
const LOCAL_MUTATION_TIMEOUT_MS = 120000;
const NETWORK_MUTATION_TIMEOUT_MS = 300000;

// Mutación local: replica ediciones o mueve refs sin tocar la red, pero puede
// recorrer un PR grande commit por commit — un timeout de lectura la mataría
// a mitad (research.md Decisión 6 de `005`).
const LOCAL_MUTATION_VERBS = new Set([
    "finish",
    "save",
    "abort",
    "continue",
    "next",
    "prev",
    "clean",
    "forget",
    "compare",
    "walkthrough",
    // preview walks the full edit set (step replay can be large); same budget as finish.
    "preview",
]);
// `start` hace fetch del tip; `forget --delta --stale` hace fetch --prune.
// El resto de forget es local — ver timeoutForClass + args.
const NETWORK_MUTATION_VERBS = new Set(["start"]);

export function isContextMutation(verb: string, args: string[]): boolean {
    if (verb === "comments" || verb === "preview" || args.includes("--check") || args.includes("--stdout")) return false;
    if (verb === "workspace") return args[0] === "checkout";
    if (verb === "config") return args.includes("--unset") || (args.length >= 2 && !args.includes("--porcelain"));
    return LOCAL_MUTATION_VERBS.has(verb) || NETWORK_MUTATION_VERBS.has(verb);
}

/**
 * Timeout según la clase de la invocación (research.md Decisión 6 de `005`,
 * enmienda `006` para clean/forget/compare/walkthrough y forget --stale).
 * Un verbo desconocido se trata como lectura, el default más conservador.
 */
export function timeoutForClass(verb: string, args: string[]): number {
    if (verb === "comments" && ["init", "add", "delete", "renumber", "save", "prepare"].includes(args[0]) && !args.includes("--check")) return LOCAL_MUTATION_TIMEOUT_MS;
    if (NETWORK_MUTATION_VERBS.has(verb)) {
        return NETWORK_MUTATION_TIMEOUT_MS;
    }
    // forget --delta --stale: fetch; el único caso donde args cambian la clase.
    if (verb === "forget" && args.includes("--stale")) {
        return NETWORK_MUTATION_TIMEOUT_MS;
    }
    if (LOCAL_MUTATION_VERBS.has(verb)) {
        return LOCAL_MUTATION_TIMEOUT_MS;
    }
    return READ_TIMEOUT_MS;
}

/**
 * Comando que git/ssh invocan como `GIT_ASKPASS`/`SSH_ASKPASS`. Nunca el
 * script solo: Windows no sabe ejecutar un `.js`, y git invoca askpass a
 * través de una shell (`use_shell`), así que la cadena con espacio se parte
 * ahí, no acá — mismo motivo por el que el nombre de rama de `resolveCommand`
 * no puede llevar este atajo. `__dirname` resuelve a `dist/` una vez
 * empaquetado (esbuild bundlea todo a un único archivo ahí; T008 copia el
 * script al lado).
 */
function askpassCommand(): string {
    const scriptPath = path.join(__dirname, "askpass-noop.js");
    return `"${process.execPath}" "${scriptPath}"`;
}

/**
 * El entorno de TODA invocación: `process.env` completo (perder `PATH` rompería
 * la resolución de `git`) más `GIT_REVIEW_ADVICE=0`, apagado en este único lugar
 * porque filtrar del lado del panel exigiría parsear salida humana (ver
 * "Advice" en AGENTS.md y `advice_enabled` en `bin/git-review-lib.sh`). Una CLI
 * vieja ignora la variable y sigue imprimiendo todo: la degradación es más
 * ruido, nunca un fallo.
 */
function baseEnv(): NodeJS.ProcessEnv {
    return {
        ...process.env,
        GIT_REVIEW_ADVICE: "0",
    };
}

/**
 * El de arriba más las tres variables de la Decisión 5, para `options.network`.
 */
function networkEnv(): NodeJS.ProcessEnv {
    const askpass = askpassCommand();
    return {
        ...baseEnv(),
        GIT_TERMINAL_PROMPT: "0",
        GIT_ASKPASS: askpass,
        SSH_ASKPASS: askpass,
    };
}

/**
 * Extensiones que Windows sabe ejecutar como proceso nativo, incluidos los
 * shims `.cmd`/`.bat` de una instalación por npm — cross-spawn ya resuelve
 * esos de forma segura (delega en cmd.exe con el escaping correcto, el mismo
 * problema detrás de CVE-2024-27980). Lo que cross-spawn NO resuelve es un
 * script POSIX sin extensión (`#!/usr/bin/env sh`): ahí sólo `git.exe` sabe
 * correrlo, vía su propia capa MSYS (research.md Decisión 3).
 */
const WINDOWS_NATIVE_EXECUTABLE = /\.(exe|cmd|bat)$/i;

export interface ResolvedCommand {
    command: string;
    args: string[];
}

/**
 * Resuelve el ejecutable y los args de la invocación (contracts/cli-invocation.md
 * § "Forma de toda invocación"). Con `git` de por medio, "review" lo consume el
 * propio git y el dispatcher recibe igual [<verbo>, ...args]; invocar el
 * dispatcher directamente (gitReview.path) salta ese paso, así que el verbo va
 * primero — `bin/git-review` espera $1=<verbo>, nunca "review".
 *
 * Exportada para que un consumidor que necesite mostrar o reproducir la
 * invocación exacta (el escape *Run in Terminal* de `startReview.ts`, research.md
 * Decisión 5) resuelva el mismo comando que correría `invokeGitReview`, en vez
 * de hardcodear `git review <verbo>` e ignorar `gitReview.path`.
 */
export function resolveCommand(verb: string, args: string[], gitReviewPath: string | undefined): ResolvedCommand {
    if (gitReviewPath === undefined || gitReviewPath.trim() === "") {
        return {command: "git", args: ["review", verb, ...args]};
    }
    if (process.platform === "win32" && !WINDOWS_NATIVE_EXECUTABLE.test(gitReviewPath)) {
        return {command: "sh", args: [gitReviewPath, verb, ...args]};
    }
    return {command: gitReviewPath, args: [verb, ...args]};
}

/**
 * Mata lo que se pueda del árbol de procesos de una invocación vencida.
 *
 * Best-effort por diseño: en Windows `taskkill /T` sólo llega a los procesos cuya
 * paternidad Windows registra, y la capa MSYS de los verbos POSIX no la registra
 * — medido: matar el `sh` con `/T /F` deja vivo un nieto `sleep` 3s después. En
 * POSIX sí alcanza al árbol entero, porque el hijo se spawnea líder de su propio
 * grupo (`detached`) y la señal va al grupo (`-pid`).
 *
 * Por eso quien llama no espera a que surta efecto: desconecta los pipes y
 * resuelve igual, que un nieto sobreviviente termina solo.
 */
function killTree(child: ChildProcess): void {
    const pid = child.pid;
    if (pid === undefined) {
        return;
    }
    if (process.platform === "win32") {
        try {
            spawn("taskkill", ["/pid", String(pid), "/T", "/F"], {
                stdio: "ignore",
                windowsHide: true,
            });
        } catch {
            // taskkill ausente o el proceso ya murió: nada que hacer.
        }
        return;
    }
    try {
        // Negativo = el grupo entero, que es lo que `detached` nos dio.
        process.kill(-pid, "SIGKILL");
    } catch {
        try {
            child.kill("SIGKILL");
        } catch {
            // Ya terminó.
        }
    }
}

/**
 * Invoca `git review <verbo> [...args]` según contracts/cli-invocation.md: sin
 * shell propio (cross-spawn resuelve `.cmd`/`.bat` de Windows sin reintroducir el
 * problema de citado que `shell: true` traería para los paths que viajan como
 * argv), cwd en la raíz del repo objetivo, cancelable y con timeout.
 *
 * El timeout es propio y no la opción `timeout` de `spawn`: ésa manda SIGTERM
 * pero espera el evento `close`, que no llega hasta que se cierran los pipes, y
 * los sostienen los nietos a quienes la señal no alcanza. Medido en Windows: un
 * hijo con timeout de 2000ms resolvía recién a los 8117ms. Acá el temporizador
 * mata lo que puede y resuelve en el acto, así que el techo de `timeoutForClass`
 * se cumple de verdad.
 */
export function invokeGitReview(
    verb: string,
    args: string[],
    options: InvokeOptions
): Promise<InvokeResult> {
    const guarded = options.expectedState !== undefined && isContextMutation(verb, args);
    const {command, args: commandArgs} = guarded
        ? resolveCommand("--expect-state", [options.expectedState!, verb, ...args], options.gitReviewPath)
        : resolveCommand(verb, args, options.gitReviewPath);
    const timeoutMs = options.timeoutMs ?? timeoutForClass(verb, args);
    const started = Date.now();
    logCliStart(command, commandArgs, options.cwd);

    return new Promise((resolve) => {
        let stdout = "";
        let stderr = "";
        let settled = false;

        // Declarado antes de `settle` y asignado después: si `settle` lo lee antes
        // de que exista, un `const` en su zona muerta temporal tiraría
        // ReferenceError en vez de rechazar limpio. `clearTimeout(undefined)` es
        // un no-op.
        let timer: ReturnType<typeof setTimeout> | undefined;

        // Único punto de salida: `close` puede llegar después de que el
        // temporizador ya resolvió (y al revés); resolver dos veces dejaría el
        // timer vivo o pisaría el resultado ya entregado.
        const settle = (result: InvokeResult): void => {
            if (settled) {
                return;
            }
            settled = true;
            clearTimeout(timer);
            logCliEnd({
                exitCode: result.exitCode,
                errorCode: result.errorCode,
                durationMs: Date.now() - started,
                stderr: options.stdin === undefined ? result.stderr : "",
                timedOut: result.timedOut,
            });
            if (guarded && result.exitCode === 4) {
                const stale = {...result, stderr: STALE};
                Promise.resolve().then(() => options.onStateMismatch?.()).then(
                    () => resolve(stale), () => resolve(stale),
                );
            } else resolve(result);
        };

        let child: ChildProcess;
        try {
            child = spawn(command, commandArgs, {
                cwd: options.cwd,
                windowsHide: true,
                signal: options.signal,
                // Sólo POSIX: en Windows `detached` abriría una consola nueva.
                ...(process.platform === "win32" ? {} : {detached: true}),
                env: options.network ? networkEnv() : baseEnv(),
            });
        } catch (error) {
            // Node rejects invalid argv synchronously. cross-spawn does the
            // same for arguments a Windows batch shim cannot represent.
            const failure = error as NodeJS.ErrnoException;
            settle({stdout, stderr: failure.message, exitCode: null, errorCode: failure.code ?? "EINVAL"});
            return;
        }

        child.stdout?.setEncoding("utf8").on("data", (chunk: string) => (stdout += chunk));
        child.stderr?.setEncoding("utf8").on("data", (chunk: string) => (stderr += chunk));

        timer = setTimeout(() => {
            killTree(child);
            // Soltar los pipes: son ellos los que mantenían viva la espera.
            child.stdout?.destroy();
            child.stderr?.destroy();
            settle({stdout, stderr, exitCode: null, timedOut: true});
        }, timeoutMs);

        child.on("error", (error: NodeJS.ErrnoException) => {
            // Windows + gitReview.path POSIX (sin .cmd/.exe): se spawnea `sh`.
            // ENOENT suele ser "sh no está en PATH", no "falta el dispatcher".
            let errorStderr = stderr;
            if (
                error.code === "ENOENT" &&
                command === "sh" &&
                options.gitReviewPath &&
                options.gitReviewPath.trim() !== ""
            ) {
                const hint =
                    "Could not run git-review via sh (ENOENT). On Windows, put Git Bash sh on PATH, or set gitReview.path to a .cmd/.bat/.exe shim (or leave it empty and use `git review`).";
                errorStderr = errorStderr.length > 0 ? `${errorStderr}\n${hint}` : hint;
            }
            settle({
                stdout,
                stderr: errorStderr,
                exitCode: null,
                errorCode: error.code,
            });
        });

        child.on("close", (code) => {
            settle({stdout, stderr, exitCode: code});
        });
        child.stdin?.on("error", () => { /* Process exit supplies the diagnostic. */ });
        child.stdin?.end(options.stdin ?? "", "utf8");
    });
}
