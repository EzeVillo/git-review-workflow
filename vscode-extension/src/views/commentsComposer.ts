import * as vscode from "vscode";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import {CommentDocumentKind} from "../cli/commentsPorcelain";
import {CommentLocation, CommentScope} from "../review/commentsFlow";
import {COMMENTS_COPY as copy} from "../review/userCopy";
import {commentsComposerHtml} from "./commentsComposerHtml";
import {imageKind, MAX_IMAGE_BYTES} from "../review/commentImages";

interface ComposerMessage {type?: string; kind?: string; text?: string; scope?: string; name?: string; data?: string; id?: number}
export interface CommentComposerState {active: boolean; destination?: CommentDocumentKind; text: string; scope?: CommentScope; error?: string; images: string[]}
interface ComposerImage {id: number; name: string; path: string; thumbnail: string}

/** The bytes are checked here as the CLI will check them, so a refusal shows in the form. */
function checkImage(bytes: Uint8Array): string | undefined {
    if (bytes.length > MAX_IMAGE_BYTES) return copy.imageTooLarge;
    if (!imageKind(bytes)) return copy.imageUnsupported;
    return undefined;
}
function thumbnail(bytes: Uint8Array): string {
    const mime = {png: "image/png", jpg: "image/jpeg", gif: "image/gif", webp: "image/webp"}[imageKind(bytes)!];
    return "data:" + mime + ";base64," + Buffer.from(bytes).toString("base64");
}
let current: {send(message: ComposerMessage): Promise<void>; state: CommentComposerState} | undefined;
export async function sendCommentComposerMessage(message: ComposerMessage): Promise<void> {await current?.send(message);}
export function commentComposerState(): CommentComposerState | undefined {return current ? {...current.state} : undefined;}

/** Code context is frozen before opening; changing scope preserves text and selection. */
export function commentsComposer(capture: CommentLocation | undefined, destinations: readonly CommentDocumentKind[], submit: (kind: CommentDocumentKind, text: string, scope: CommentScope, images: string[]) => Promise<string | undefined>, warning?: string, attach = false): void {
    if (!destinations.length) return;
    const panel = vscode.window.createWebviewPanel("gitReview.commentsComposer", copy.add, vscode.ViewColumn.Active, {enableScripts: true, retainContextWhenHidden: true});
    const scopes: CommentScope[] = capture ? [...(capture.hasSelection ? ["selection" as const] : []), "file", "general"] : ["general"];
    const nonce = String(Date.now()) + String(Math.random()).slice(2);
    let busy = false, nextImage = 1, scratch: string | undefined;
    const images: ComposerImage[] = [];
    const state: CommentComposerState = {active: true, destination: destinations.length === 1 ? destinations[0] : undefined, text: "", scope: scopes[0], images: []};
    const publishImages = async (error?: string) => {
        state.images = images.map(i => i.path);
        await panel.webview.postMessage({type: "images", images: images.map(({id, name, thumbnail}) => ({id, name, thumbnail})), error});
    };
    const addImage = (name: string, file: string, bytes: Uint8Array): string | undefined => {
        const refused = checkImage(bytes);
        if (refused) return refused;
        images.push({id: nextImage++, name, path: file, thumbnail: thumbnail(bytes)});
        return undefined;
    };
    // A pasted image has no file of its own: it gets one in a folder of this form.
    const pasted = async (name: string, bytes: Uint8Array): Promise<string | undefined> => {
        const refused = checkImage(bytes);
        if (refused) return refused;
        scratch ??= await fs.promises.mkdtemp(path.join(os.tmpdir(), "git-review-image-"));
        const safe = (path.basename(name).replace(/[^\w.\- ]+/g, " ").trim() || "image").slice(0, 80);
        // One folder per image keeps its name, which the CLI uses as the alt text.
        const folder = path.join(scratch, String(nextImage));
        await fs.promises.mkdir(folder);
        const file = path.join(folder, safe);
        await fs.promises.writeFile(file, bytes);
        return addImage(safe, file, bytes);
    };
    const handleImages = async (msg: ComposerMessage): Promise<boolean> => {
        if (!attach || busy) return msg.type === "pick" || msg.type === "image" || msg.type === "remove";
        if (msg.type === "remove") {
            const at = images.findIndex(i => i.id === msg.id);
            if (at >= 0) images.splice(at, 1);
            await publishImages();
            return true;
        }
        if (msg.type === "image") {
            if (typeof msg.data !== "string") return true;
            const bytes = Buffer.from(msg.data, "base64");
            await publishImages(await pasted(typeof msg.name === "string" ? msg.name : "image", bytes));
            return true;
        }
        if (msg.type === "pick") {
            const picked = await vscode.window.showOpenDialog({canSelectMany: true, openLabel: copy.attach, filters: {[copy.images]: ["png", "jpg", "jpeg", "gif", "webp"]}});
            let error: string | undefined;
            for (const uri of picked ?? []) {
                try {
                    const stat = await fs.promises.stat(uri.fsPath);
                    error = stat.size > MAX_IMAGE_BYTES ? copy.imageTooLarge : addImage(path.basename(uri.fsPath), uri.fsPath, await fs.promises.readFile(uri.fsPath)) ?? error;
                } catch {error = copy.imageUnsupported;}
            }
            await publishImages(error);
            return true;
        }
        return false;
    };
    const handleMessage = async (msg: ComposerMessage): Promise<void> => {
        if (msg.type === "ready") {await panel.webview.postMessage({type: "capture", capture, scopes, destinations, copy, warning, attach}); return;}
        if (msg.type === "cancel") {if (!busy) panel.dispose(); return;}
        if (await handleImages(msg)) return;
        const kind = msg.kind ?? (destinations.length === 1 ? destinations[0] : undefined);
        if (busy || msg.type !== "save" || ((kind !== "local" && kind !== "shared") || !destinations.includes(kind)) || typeof msg.text !== "string" || (!msg.text.trim() && !images.length)) return;
        const scope = msg.scope ?? scopes[0];
        if (!scopes.includes(scope as CommentScope)) return;
        busy = true;
        state.destination = kind as CommentDocumentKind; state.text = msg.text; state.scope = scope as CommentScope;
        try {
            const error = await submit(kind as CommentDocumentKind, msg.text, state.scope, images.map(i => i.path));
            if (!error) panel.dispose();
            else {state.error = error; await panel.webview.postMessage({type: "error", text: error});}
        } catch (error) {state.error = error instanceof Error ? error.message : copy.failed; await panel.webview.postMessage({type: "error", text: state.error});}
        finally {busy = false;}
    };
    const session = {send: handleMessage, state}; current = session;
    const listener = panel.webview.onDidReceiveMessage(handleMessage);
    panel.onDidDispose(() => {
        listener.dispose(); state.active = false; state.text = ""; if (current === session) current = undefined;
        if (scratch) void fs.promises.rm(scratch, {recursive: true, force: true});
    });
    panel.webview.html = commentsComposerHtml(nonce);
}
