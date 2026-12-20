import * as assert from "node:assert";
import {commentImageRefs, imageKind} from "../../src/review/commentImages";
import {parseComments, supportsCommentsAttach} from "../../src/cli/commentsPorcelain";

const bytes = (...parts: (string | number[])[]) => Uint8Array.from(parts.flatMap(p => typeof p === "string" ? [...p].map(c => c.charCodeAt(0)) : p));

describe("comment images", () => {
    it("recognizes the four formats by their signature, and nothing else", () => {
        assert.strictEqual(imageKind(bytes([0x89], "PNG\r\n\x1a\nrest")), "png");
        assert.strictEqual(imageKind(bytes([0xff, 0xd8, 0xff, 0xe0])), "jpg");
        assert.strictEqual(imageKind(bytes("GIF89a")), "gif");
        assert.strictEqual(imageKind(bytes("GIF87a")), "gif");
        assert.strictEqual(imageKind(bytes("RIFF", [0, 0, 0, 0], "WEBPVP8 ")), "webp");
        assert.strictEqual(imageKind(bytes("RIFF", [0, 0, 0, 0], "WAVE")), undefined);
        assert.strictEqual(imageKind(bytes("<svg xmlns='http://www.w3.org/2000/svg'/>")), undefined);
        assert.strictEqual(imageKind(bytes("")), undefined);
    });
    it("reads only the images that the CLI could have written, each once", () => {
        const name = "a".repeat(64) + ".png", other = "b".repeat(64) + ".webp";
        const body = `Look.\n\n![red](assets/${name})\n\n![again](assets/${name})\n![x](https://example.invalid/x.png)\n![y](assets/short.png)\n![blue](assets/${other})`;
        assert.deepStrictEqual(commentImageRefs(body), [{alt: "red", name}, {alt: "blue", name: other}]);
    });
    it("offers images only when the CLI announces --attach", () => {
        assert.strictEqual(supportsCommentsAttach(parseComments("comments-add-reply\t1\ncomments-add-attach\t1\n")), true);
        assert.strictEqual(supportsCommentsAttach(parseComments("comments-add-reply\t1\n")), false);
    });
});
