// The images of a comment. The CLI stores each one next to the document, in
// assets/<sha256>.<ext>, and the Markdown names it with that relative path.
// The client checks what it sends the same way the CLI will, so that a refusal
// shows in the form instead of after the save.

export const MAX_IMAGE_BYTES = 5 * 1024 * 1024;

export type ImageKind = "png" | "jpg" | "gif" | "webp";

/** The format by its signature; SVG stays out because it can carry scripts. */
export function imageKind(bytes: Uint8Array): ImageKind | undefined {
    const starts = (sig: number[], at = 0) => sig.every((b, i) => bytes[at + i] === b);
    const ascii = (text: string, at = 0) => starts([...text].map(c => c.charCodeAt(0)), at);
    if (starts([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) return "png";
    if (starts([0xff, 0xd8, 0xff])) return "jpg";
    if (ascii("GIF87a") || ascii("GIF89a")) return "gif";
    if (bytes.length >= 12 && ascii("RIFF") && ascii("WEBP", 8)) return "webp";
    return undefined;
}

export interface CommentImageRef {alt: string; name: string}

const REF = /!\[([^\]\n]*)\]\(assets\/([0-9a-f]{64}\.(?:png|jpg|gif|webp))\)/g;

/** The images that a comment shows, in order and each once. */
export function commentImageRefs(body: string): CommentImageRef[] {
    const seen = new Set<string>(), out: CommentImageRef[] = [];
    for (const m of body.matchAll(REF)) {
        if (seen.has(m[2])) continue;
        seen.add(m[2]);
        out.push({alt: m[1], name: m[2]});
    }
    return out;
}
