import * as assert from "node:assert";
import * as vscode from "vscode";
import {closeAllEditors, waitForActiveTab} from "./helpers/editors";
import {getTestApi} from "./helpers/extensionApi";
import {
    cleanStuckFinish,
    FixtureRepo,
    git,
    sharedFixtureRepo,
    startStuckFinish,
} from "./helpers/fixture";

/**
 * I1 (revisión de la Fase 5, fix round 1): con `situation === "finish-conflict"`
 * la review sigue legible (mode/branch/entrada; Diff y demás controles de
 * entrada en el webview) y Cancel/Finish viven como iconos de view/title, pero
 * antes de este fix los comandos (`gitReview.abortReview`,
 * `gitReview.openChange`) se negaban en silencio por un guard que sólo
 * aceptaba `"review"` — un control visible y clickeable que no hacía nada.
 * Estos tests arman un cierre que quedó trabado y confirman que los dos comandos
 * no se quedan mudos en ese estado.
 */
async function withScriptedConfirm<T>(answer: string | undefined, fn: () => Thenable<T>): Promise<T> {
    const original = vscode.window.showWarningMessage;
    (vscode.window as unknown as { showWarningMessage: unknown }).showWarningMessage = async () => answer;
    try {
        return await fn();
    } finally {
        (vscode.window as unknown as { showWarningMessage: unknown }).showWarningMessage = original;
    }
}

function reviewBranchExists(repo: FixtureRepo, branch: string): boolean {
    return git(["branch", "--list", `review/${branch}`], repo.dir).trim().length > 0;
}

describe("I1 (fix round 1, 005 US3): finish-conflict deja de dejar controles mudos", function () {
    this.timeout(60000);
    const repo = sharedFixtureRepo();

    afterEach(async () => {
        await closeAllEditors();
    });

    it("'Cancel review' (gitReview.abortReview) muestra el motivo de la CLI y no toca la review", async () => {
        const branch = "i1-fix-abort";
        const errors: string[] = [];
        const original = vscode.window.showErrorMessage;
        try {
            startStuckFinish(repo, branch);
            const api = await getTestApi();
            const state = await api.refresh();
            assert.strictEqual(state.situation, "finish-conflict", "precondicion del fixture");

            const model = await api.getPanelModel();
            assert.strictEqual(model.navigationLocked, true, "precondicion: la navegacion sigue bloqueada");

            (vscode.window as unknown as { showErrorMessage: unknown }).showErrorMessage = async (text: string) => {
                errors.push(text);
            };
            await withScriptedConfirm("Cancel Review", () =>
                vscode.commands.executeCommand("gitReview.abortReview")
            );

            // La salida ya está en otro checkout: la CLI no tira la review sin
            // que antes se complete o se deshaga el cierre, y dice cómo.
            assert.strictEqual(errors.length, 1, "un control visible no puede quedarse mudo");
            assert.match(errors[0], /git review finish --resume .*git review finish --abort/);
            assert.strictEqual(reviewBranchExists(repo, branch), true);
            assert.strictEqual((await api.refresh()).situation, "finish-conflict");
        } finally {
            (vscode.window as unknown as { showErrorMessage: unknown }).showErrorMessage = original;
            cleanStuckFinish(repo, branch);
        }
    });

    it("'Diff' (gitReview.openChange) abre el cambio del commit actual, no se queda mudo", async () => {
        const branch = "i1-fix-openchange";
        try {
            startStuckFinish(repo, branch);
            const api = await getTestApi();
            const state = await api.refresh();
            assert.strictEqual(state.situation, "finish-conflict", "precondicion del fixture");

            await closeAllEditors();
            // Forma exacta con la que el panel lo dispara: sin argumento
            // (resolveEntryArg cae en la entrada de state.position).
            await vscode.commands.executeCommand("gitReview.openChange");
            const tab = await waitForActiveTab();
            assert.ok(
                tab,
                "gitReview.openChange tiene que abrir un tab en finish-conflict, no quedarse sin hacer nada"
            );
        } finally {
            cleanStuckFinish(repo, branch);
        }
    });
});
