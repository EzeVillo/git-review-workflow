import * as assert from "node:assert";
import {ReadingOffer} from "../../src/cli/configPorcelain";
import {
    buildLayoutItems,
    effectiveOffers,
    FALLBACK_OFFERS,
    layoutSummary,
    offerConfigFlags,
} from "../../src/review/layoutOffers";

describe("effectiveOffers", () => {
    it("sin offers (CLI vieja) cae a whole+step available", () => {
        assert.deepStrictEqual(effectiveOffers(undefined), [...FALLBACK_OFFERS]);
        assert.deepStrictEqual(effectiveOffers([]), [...FALLBACK_OFFERS]);
        assert.ok(effectiveOffers(undefined).every((o) => o.rank === "available"));
        assert.ok(!effectiveOffers(undefined).some((o) => o.id === "walk" || o.id === "keys"));
    });

    it("con offers de la CLI las usa tal cual", () => {
        const offers: ReadingOffer[] = [
            {id: "walk", rank: "recommended"},
            {id: "step", rank: "available"},
        ];
        assert.deepStrictEqual(effectiveOffers(offers), offers);
    });
});

describe("buildLayoutItems", () => {
    it("solo construye items de los ids reportados", () => {
        const items = buildLayoutItems([
            {id: "walk", rank: "recommended"},
            {id: "keys", rank: "available"},
            {id: "step", rank: "available"},
            {id: "whole", rank: "available"},
        ]);
        assert.deepStrictEqual(
            items.map((i) => i.layout),
            ["walk", "keys", "step", "whole"]
        );
        assert.ok(items[0].label.includes("recommended"));
        assert.ok(items[0].description.includes("recommended"));
        assert.ok(!items[1].label.includes("recommended"), "keys no es recommended");
    });

    it("walk recommended va primero aunque el array CLI venga desordenado", () => {
        const items = buildLayoutItems([
            {id: "whole", rank: "available"},
            {id: "walk", rank: "recommended"},
            {id: "step", rank: "available"},
        ]);
        assert.strictEqual(items[0].layout, "walk");
        assert.strictEqual(items[1].layout, "step");
        assert.strictEqual(items[2].layout, "whole");
    });

    it("draft entra entre keys y step, y marca el desvio por el armado", () => {
        const items = buildLayoutItems([
            {id: "whole", rank: "available"},
            {id: "step", rank: "available"},
            {id: "draft", rank: "available"},
        ]);
        assert.deepStrictEqual(
            items.map((i) => i.layout),
            ["walk", "step", "whole"]
        );
        assert.strictEqual(items[0].draft, "create");
        assert.strictEqual(items[0].label, "Build a reading order first");
        assert.strictEqual(items[0].description, "nobody wrote one for this PR; otherwise you read the whole diff");
        // Los demas no llevan la marca: elegirlos va derecho a start.
        assert.strictEqual(items[1].draft, undefined);
        assert.strictEqual(items[2].draft, undefined);
    });

    it("un walk que no se recomienda dice cuanto cubre, y el borrador deja de decir que nadie escribio uno", () => {
        const items = buildLayoutItems([
            {id: "walk", rank: "available", coverage: {covered: 5, total: 300}},
            {id: "draft", rank: "available"},
            {id: "whole", rank: "available"},
        ]);
        assert.strictEqual(items[0].label, "Walkthrough");
        assert.strictEqual(items[0].description, "guided reading order from the PR; covers 5 of 300 files");
        assert.strictEqual(items[1].label, "Build a reading order first");
        assert.strictEqual(items[1].description, "the one this PR carries covers only 5 of 300 files");
    });

    it("un walk recomendado no repite su cobertura, ni una CLI sin cuenta inventa una", () => {
        const recommended = buildLayoutItems([
            {id: "walk", rank: "recommended", coverage: {covered: 9, total: 10}},
        ]);
        assert.strictEqual(recommended[0].description, "guided reading order from the PR (recommended)");
        const old = buildLayoutItems([
            {id: "walk", rank: "available"},
            {id: "draft", rank: "available"},
        ]);
        assert.strictEqual(old[0].description, "guided reading order from the PR");
        assert.strictEqual(old[1].description, "nobody wrote one for this PR; otherwise you read the whole diff");
    });

    it("cada camino del borrador trae su copy y su paso, sin derivar nada", () => {
        // Las dos filas son excluyentes y la CLI elige cual mandar: resume habla
        // de terminar lo empezado, update de reconciliar con lo que el PR movio.
        // Antes esto se decidia aca, mirando el `state` del registro draft -- que
        // contesta "ya se leyo?" y no "sigue cubriendo el rango?", asi que una
        // rama que avanzo y una que no llegaban identicas.
        const resume = buildLayoutItems([{id: "draft-resume", rank: "available"} as const]);
        assert.strictEqual(resume[0].label, "Finish the reading order you started");
        assert.strictEqual(resume[0].description, "pick up the one you left half-written");
        assert.strictEqual(resume[0].draft, "resume");
        assert.strictEqual(resume[0].layout, "walk");

        const update = buildLayoutItems([{id: "draft-update", rank: "available"} as const]);
        assert.strictEqual(update[0].label, "Update the reading order you wrote");
        assert.strictEqual(
            update[0].description,
            "the PR moved on; keeps the whys whose files are still in range"
        );
        assert.strictEqual(update[0].draft, "update");
        assert.strictEqual(update[0].layout, "walk");
    });

    it("draft-update convive con walk recommended, que va primero", () => {
        // El caso real: el orden que escribiste sigue leyendose (walk), y ademas
        // se le puede sumar lo que el PR cambio desde entonces.
        const items = buildLayoutItems([
            {id: "draft-update", rank: "available"},
            {id: "walk", rank: "recommended"},
            {id: "whole", rank: "available"},
        ]);
        assert.deepStrictEqual(
            items.map((i) => i.draft),
            [undefined, "update", undefined]
        );
        assert.strictEqual(items[0].label, "Walkthrough (recommended)");
    });

    it("draft-resume convive con walk recommended, que va primero", () => {
        const items = buildLayoutItems([
            {id: "draft-resume", rank: "available"},
            {id: "walk", rank: "recommended"},
            {id: "step", rank: "available"},
        ]);
        assert.deepStrictEqual(
            items.map((i) => i.label),
            ["Walkthrough (recommended)", "Finish the reading order you started", "Commit by commit"]
        );
        assert.strictEqual(items[0].draft, undefined, "walk se lee, no se arma");
        assert.strictEqual(items[1].draft, "resume");
        assert.strictEqual(items[1].layout, "walk");
    });

    it("fallback sin recommended ni Automatic", () => {
        const items = buildLayoutItems(undefined);
        assert.deepStrictEqual(
            items.map((i) => i.layout),
            ["step", "whole"]
        );
        for (const item of items) {
            assert.ok(!item.label.toLowerCase().includes("automatic"));
            assert.ok(!item.description.toLowerCase().includes("automatic"));
            assert.ok(!item.label.includes("recommended"));
        }
    });
});

describe("layoutSummary", () => {
    it("nombra la forma real sin automatic", () => {
        assert.strictEqual(layoutSummary("walk"), "as a walkthrough");
        assert.strictEqual(layoutSummary("keys"), "keys only");
        assert.strictEqual(layoutSummary("step"), "commit by commit");
        assert.strictEqual(layoutSummary("whole"), "as the whole diff");
        for (const layout of ["walk", "keys", "step", "whole"] as const) {
            assert.ok(!layoutSummary(layout).toLowerCase().includes("automatic"));
        }
    });
});

describe("offerConfigFlags", () => {
    it("remote full: sin flags", () => {
        assert.deepStrictEqual(offerConfigFlags("remote", "full"), []);
    });

    it("local delta: --local --delta", () => {
        assert.deepStrictEqual(offerConfigFlags("local", "delta"), ["--local", "--delta"]);
    });

    it("offline full: --offline", () => {
        assert.deepStrictEqual(offerConfigFlags("offline", "full"), ["--offline"]);
    });
});
