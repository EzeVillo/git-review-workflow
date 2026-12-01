import * as assert from "node:assert";
import * as vscode from "vscode";
import {closeAllEditors, waitForActiveTab} from "./helpers/editors";
import {getTestApi} from "./helpers/extensionApi";
import {
    cleanLegacyFinishConflict,
    FixtureRepo,
    git,
    sharedFixtureRepo,
    startLegacyFinishConflict,
} from "./helpers/fixture";

/**
 * I1 (revisión de la Fase 5, fix round 1): con `situation === "finish-conflict"`
 * la review sigue legible (mode/branch/entrada; Diff y demás controles de
 * entrada en el webview) y Cancel/Finish viven como iconos de view/title, pero
 * antes de este fix los comandos (`gitReview.abortReview`,
 * `gitReview.openChange`) se negaban en silencio por un guard que sólo
 * aceptaba `"review"` — un control visible y clickeable que no hacía nada.
 * Estos tests reconstruyen el fixture de conflicto de
 * `tests/finish-state.bats`/`tests/status-porcelain.bats` (el mismo mecanismo,
 * `bin/git-review-verbs/finish:395-426`) y confirman que los dos comandos
 * ahora actúan de verdad en ese estado.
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

    it("'Cancel review' (gitReview.abortReview) tira la review entera, uno de los tres caminos del contrato", async () => {
        const branch = "i1-fix-abort";
        try {
            startLegacyFinishConflict(repo, branch);
            const api = await getTestApi();
            const state = await api.refresh();
            assert.strictEqual(state.situation, "finish-conflict", "precondicion del fixture");

            const model = await api.getPanelModel();
            assert.strictEqual(model.navigationLocked, true, "precondicion: la navegacion sigue bloqueada");

            await withScriptedConfirm("Cancel Review", () =>
                vscode.commands.executeCommand("gitReview.abortReview")
            );

            // Antes del fix esto no invocaba nada: el guard rechazaba
            // finish-conflict y la rama sobrevivia intacta.
            assert.strictEqual(
                reviewBranchExists(repo, branch),
                false,
                "abortReview tiene que borrar review/<branch> de verdad, no quedarse mudo"
            );
            assert.strictEqual(
                git(["symbolic-ref", "--quiet", "--short", "HEAD"], repo.dir).trim(),
                "main"
            );

            const after = await api.refresh();
            assert.strictEqual(after.situation, "no-review");
        } finally {
            cleanLegacyFinishConflict(repo, branch);
        }
    });

    it("'Diff' (gitReview.openChange) abre el cambio del commit actual, no se queda mudo", async () => {
        const branch = "i1-fix-openchange";
        try {
            startLegacyFinishConflict(repo, branch);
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
            cleanLegacyFinishConflict(repo, branch);
        }
    });
});
