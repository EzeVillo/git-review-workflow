// User-facing copy that is shared with the other clients, byte for byte.
export const SUPPORT_COPY = {
    title: "Support",
    star: "Star on GitHub",
    bug: "Report a bug",
    sponsor: "Sponsor",
    contact: "Contact",
} as const;

export const COMMENTS_COPY = {
    reading: "Reading comments…",
    originalUnversioned: "The captured lines included unsaved changes; this view shows the recorded Git version.",
    details: "Details", close: "Close",
    body: "Comment", openDiff: "Open diff", originalChanges: "Original changes",
    locationUnavailable: "Location unavailable", rangeUnavailable: "The recorded lines are not available in this version.",
    noBody: "This comment has no text.",
    scope: "Scope",
    selection: "Selected code",
    file: "File",
    saving: "Saving…",
    delete: "Delete",
    deleteEntryTitle: "Delete this comment?",
    deleteEntryDetail: "This permanently deletes the selected comment. An already delivered copy is kept.",
    deleteTitle: "Delete comments?",
    deleteDetail: "This deletes the chosen comment document from this review. It does not remove an already delivered copy.",
    tooltipDelete: "Delete this comment document",
    baseSide: "Previous version",
    headSide: "New version",
    selectionHint: "Select code to comment on that exact fragment.",
    unreadable: "The comment document cannot be read.", missingContext: "The comment context is no longer available.",
    compareDelivery: "Compare documents", retryDelivery: "Prepare", deliveryTitle: "Shared delivery",
    title: "Comments", local: "Local", shared: "Shared", add: "Add comment",
    emptyLocal: "No local comments.", emptyShared: "No shared comments.",
    create: "Create", open: "Open", copyPath: "Copy path", pathCopied: "Path copied", renumber: "Renumber", diff: "View changes", prepare: "Prepare",
    destination: "Choose a destination", submit: "Save", cancel: "Cancel", general: "General comment",
    chooseContext: "Continue a previous review?", newContext: "Start a new review",
    contextHint: "Shared comments come from this branch in either case.",
    localContextHint: "Choose whether to restore previous Local notes.",
    newContextDetail: "Keep previous Local notes separate.",
    continueContext: "Continue", continueContextDetail: "Restore previous Local notes.",
    localDestination: "Local (only for you)", sharedDestination: "Shared (to share with the PR)",
    entries: "Choose a comment", empty: "No comments are available.",
    failed: "Could not update the comments.", saveFailed: "Could not save the comment document. Your comment is still open.",
    historyFailed: "Could not open the historical changes.",
    unversioned: "The buffer has unsaved changes; its contents cannot be reproduced from Git.",
    opaque: "This viewer does not identify its original side. You can add a general comment.",
    tooltipOpen: "Open this comment document", tooltipCreate: "Create this comment document",
    tooltipCopyPath: "Copy this document's path",
    tooltipRenumber: "Number this document's entries in their current order",
    tooltipDiff: "Choose an entry and open its original changes", tooltipPrepare: "Prepare this shared document for delivery",
    images: "Images", attach: "Attach image", removeImage: "Remove image",
    imageFormats: "PNG, JPEG, GIF or WebP, up to 5 MiB each.",
    imageUnsupported: "This file is not a PNG, JPEG, GIF or WebP image.",
    imageTooLarge: "This image is larger than 5 MiB.",
    imageMissing: "Image unavailable",
} as const;
//
// The JetBrains plugin and the Visual Studio extension have carried a UserCopy
// module for a while; this one is the extension's, and it exists for the same
// reason theirs do: scripts/check-client-product-surface.mjs compares the three
// against one canonical, and a string embedded in a command module would force
// that check to match against code rather than against a constant — which is
// fragile precisely when the text changes, the one thing the check exists to
// catch.

/**
 * Lo que se dice cuando el testigo de estado (staleGuard.ts) rechaza una
 * mutación porque el repositorio cambió entre la confirmación y la invocación.
 * **Uno solo para los ocho comandos**, y antes eran catorce literales.
 *
 * Las catorce variantes decían la misma cosa con el verbo cambiado — "nothing
 * was finished", "nothing was saved", "nothing was undone" —, y ese verbo no es
 * información: es el botón que el revisor acaba de apretar, que todavía tiene
 * bajo el cursor. Lo único que no puede deducir es POR QUÉ no pasó nada, y eso
 * es idéntico en los catorce casos.
 *
 * No lleva "try again": el panel ya se refrescó solo, así que el estado que se
 * ve al leer el mensaje es el nuevo. Decir que reintente sería pedirle que
 * repita una decisión que quizá el estado nuevo ya volvió innecesaria.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs.
 */
export const STALE = "The repository changed while you were deciding, so nothing happened.";

/**
 * What "Copy for agent" puts on the clipboard for one draft row.
 *
 * A pointer, not a prompt: the brief lives inside the file, in the instruction
 * block at the top, and repeating it here would give an agent two sources for
 * the same rules. `path` is the absolute path the CLI reported for that row —
 * never one the client built — so the text is enough on its own for an agent to
 * find the file.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs. Nothing here names a
 * model, a service or an assistant: copying is copying.
 */
export function draftAgentPrompt(path: string): string {
	return (
		`Fill in the reading order at ${path}. The instructions are inside the file, ` +
		"in the comment at the top. Do not change the file list or the numbering rules."
	);
}

/**
 * What "Copy for agent" puts on the clipboard for the author's own walkthrough.
 *
 * A pointer, like the draft one, and for the same reason. Two sentences differ,
 * and both are about the situation rather than the format: the file usually
 * already holds finished prose (a walkthrough is written when the PR is done,
 * and then the PR keeps moving), so the one damaging thing an agent can do here
 * is rewrite it whole. Saying "fill in the reading order" over a full file is
 * an instruction to start over, and it would undo exactly what updating in
 * place exists to preserve.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs.
 */
export function walkthroughAgentPrompt(path: string): string {
	return (
		`Update the reading order at ${path}. The instructions are inside the file, ` +
		"in the comment at the top. Entries that already have a number and a why are " +
		"finished: leave them as they are, and fill in only the ones marked \"## ?.\"."
	);
}

/**
 * The choice between reconciling a walkthrough and starting it over, asked
 * BEFORE the verb runs.
 *
 * It used to hang off the CLI FAILING: init ran, and when it died because the
 * file was already there, that is where the three clients offered to overwrite.
 * Since init updates instead of refusing, that path stopped existing — and with
 * it the only way to reach --force from a panel. So the question goes in front.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs.
 */
export const WALKTHROUGH_EXISTS_TITLE = "This branch already has a walkthrough.";
export const WALKTHROUGH_EXISTS_DETAIL =
	"Update keeps everything you already wrote for files that are still in the PR, and adds the ones that are new.\n\n" +
	"Start over replaces it with a blank list. The file is committed to the PR, so git checkout -- .review/walkthrough.md brings the old one back.";
/**
 * Del lado del REVISOR no hay par equivalente, y la asimetría es deliberada.
 *
 * Hubo uno: un modal que, sobre cualquier borrador cuya review ya había
 * cerrado, preguntaba si reconciliar o empezar de cero. Preguntaba porque el
 * asistente no podía saber cuál de las dos cosas hacía falta —el `state` del
 * registro `draft` dice si el orden ya se leyó, no si sigue cubriendo el
 * rango—, así que le pasaba la duda al revisor. Ahora la contesta la CLI, que
 * es la que tiene los dos tips, ofreciendo `draft-update` sólo cuando hay algo
 * que reconciliar; sin pregunta, no hay modal.
 *
 * Y empezar de cero no se repone acá: del lado del autor el archivo está
 * trackeado y `git checkout --` lo devuelve, del lado del revisor vive fuera de
 * git y no hay vuelta atrás. Un botón para eso no va en un paso por el que se
 * pasa de largo; va en Discard, que confirma y cuyo sujeto es el archivo.
 */
/**
 * El ÚLTIMO paso del asistente de inicio, y por eso lleva la rama: elegir una
 * forma de lectura ahí ya arranca la review.
 *
 * La frase es la que decía la pantalla de confirmación que este paso reemplaza
 * ("Start reviewing feature/x, as a walkthrough?"). Esa pantalla repetía las
 * cuatro respuestas que el asistente ya tenía y agregaba el comando, sobre un
 * verbo que no destruye nada — `start` se niega solo con el árbol sucio, y una
 * review empezada se cancela con un botón del panel. Un cartel que aparece
 * siempre deja de leerse, y entonces tampoco se lee el que importa.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs.
 */
/**
 * La cobertura de un walkthrough que no guía la review: la descripción de su
 * opción, y la de armar un orden propio al lado (donde «nobody wrote one» ya no
 * es cierto).
 */
export function walkCoverageDetail(covered: number, total: number): string {
    return `covers ${covered} of ${total} files`;
}

export function draftNextToThinWalk(covered: number, total: number): string {
    return `the one this PR carries covers only ${covered} of ${total} files`;
}

export function startLayoutTitle(branch: string): string {
	return `Start reviewing ${branch} — how do you want to read it?`;
}

/**
 * Lo único que un `update` de borrador dice y ninguna fila contesta: qué se
 * conservó, qué entró y qué se cayó. La fila muestra el par annotated/total
 * NUEVO, nunca lo que se movió para llegar ahí.
 *
 * Se escribe acá y no se reenvía el stdout de la CLI, que dice lo mismo con
 * una ruta absoluta y el comando del paso siguiente — el comando es el botón
 * *Validate and start* de esa misma fila. Los tres números llegan por el
 * registro `merged` de `walkthrough draft --porcelain`: leerlos de la frase
 * humana sería parsear salida humana, que el contrato prohíbe.
 *
 * Los ceros no se dicen. Un update que no agrega ni tira nada es un resultado
 * real —el rango se movió sin cambiar qué archivos toca— y merece su frase,
 * pero enumerar "0 added, 0 dropped" es hacer leer dos cifras para descubrir
 * que no pasó ninguna de las dos cosas.
 *
 * Byte for byte identical to UserCopy.kt and UserCopy.cs.
 */
export function draftUpdated(kept: number, added: number, dropped: number): string {
	if (added === 0 && dropped === 0) {
		return `Reading order updated: nothing moved, ${kept} kept.`;
	}
	let text = `Reading order updated: ${kept} kept`;
	if (added > 0) {
		text += `, ${added} added`;
	}
	if (dropped > 0) {
		text += `, ${dropped} no longer in the PR`;
	}
	return `${text}.`;
}

export const WALKTHROUGH_UPDATE_BUTTON = "Update";
export const WALKTHROUGH_START_OVER_BUTTON = "Start over";

/** El filtro de la lista de archivos del panel. */
export const FILE_FILTER_COPY = {
    placeholder: "Filter files",
    count: "{shown} of {total} files",
    noMatch: "No files match.",
} as const;

/** Con un solo archivo no hay nada que buscar. */
export const FILE_FILTER_MIN_FILES = 2;

export const COMPARISON_COPY = {
    base: "Base: {revision} ({oid})",
    target: "Inspect: {revision} ({oid})",
} as const;

export const FINISH_DESTINATIONS = {
    workspace: {label: "A new checkout", detail: "Stages your edits in a new folder. This one stays on the review."},
    separate: {label: "A separate branch", detail: "Stages your edits on a new local branch. The PR branch stays as it is."},
    source: {label: "Onto the PR branch itself", detail: "Stages your edits on your local PR branch, to push them to the PR."},
    missing: {label: "Onto the PR branch itself", detail: "Creates the PR branch locally. Only useful if you can push to the PR."},
    "update-source": {label: "Onto the PR branch itself", detail: "Updates your local PR branch to the reviewed commit and stages your edits."},
    prompt: "Choose a destination for your review changes",
    failed: "Could not read the available finish destinations.",
} as const;
export const FINISH_WORKSPACE_READY = "The finish output is in ";
export const FINISH_WORKSPACE_OPEN = "This folder still shows the whole PR as uncommitted changes. Switching branches here would take them along.";
export const FINISH_WORKSPACE_CONFLICT = "Resolve and stage the conflicts in ";
export const ACCEPT_FINISH_WORKSPACE = "Your edits stay in the finish checkout. You will lose the option to undo this finish.";

export const FETCHING_REVIEW_REVISIONS = "Fetching review revisions…";
export const START_LOCAL_DETAIL = "Review the local branch and fetch the remote base.";
export const START_REMOTE_DETAIL = "Fetch the PR branch and base for this review.";

export const COMPARE_COPY = {
    walkLabel: "Walkthrough",
    keysLabel: "Walkthrough — keys only",
    stepLabel: "Commit by commit",
    wholeLabel: "Whole diff",
    "targetTitle": "What do you want to review?",
    "baseTitle": "Compare against what?",
    "basePrompt": "Reviewing {target}.",
    "revisionPrompt": "Branch, tag or commit",
    "sourceTitle": "Which version of {branch}?",
    "sourceLocal": "Local branch",
    "sourceRemote": "Fetch from {remote}",
    "sourceCached": "{remote} from last fetch",
    "sourceFetched": "{revision} (fetched)",
    "tagLabel": "{tag} (tag)",
    "prepareProgress": "Fetching comparison revisions…",
    "useAsTyped": "Use as typed",
    "summary": "Review {target} against {base}",
    "layoutTitle": "How to read the comparison",
    "walkDetail": "Your draft or the author's order; whole diff if neither applies.",
    "keysDetail": "Entries marked key, then any file not covered; requires a draft or walkthrough with keys.",
    "stepDetail": "Commits unique to the destination; skips merges and side branches.",
    "wholeDetail": "Changes from the base's content to the revision to inspect.",
    "confirmDetail": "Opens a separate review for reading. Your working tree must be clean.",
    "draftDetail": "Write your own reading order for this comparison.",
    "draftUpdateDetail": "The comparison changed; keeps the whys whose files are still in range.",
    "readonlyNote": "Read-only comparison. Local comments are kept when you close it.",
    "setupNote": "Compare any two revisions without configuring a base.",
    "button": "Compare",
    "failed": "Could not compare those two revisions."
} as const;

export function revisionLabel(value: string): string {
    return value.replace(/^refs\/(heads|remotes|tags)\//, "").replace(/^fetch:([^:]+):(.+)$/, (_, remote, branch) =>
        COMPARE_COPY.sourceFetched.replace("{revision}", () => `${remote}/${branch}`));
}
export function comparisonSummary(base: string, target: string): string {
    return COMPARE_COPY.summary.replace(/\{(base|target)\}/g, (_, role) => revisionLabel(role === "base" ? base : target));
}
export function compareBasePrompt(target: string): string {
    return COMPARE_COPY.basePrompt.replace("{target}", () => revisionLabel(target));
}

export function compareConfirmTitle(base: string, target: string, layout: string): string {
    return `${comparisonSummary(base, target)} ${layout}?`;
}
export function comparingProgress(base: string, target: string): string {
    return `Comparing ${revisionLabel(base)} → ${revisionLabel(target)}…`;
}
export const OPEN_FINISH_RESULT = "Open result";
export const FULL_PR_CHECKOUT_DETAIL = "Edit and test the full PR in your checkout.";
