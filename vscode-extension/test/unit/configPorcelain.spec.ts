import * as assert from "node:assert";
import {compareRevisionItems, branchPickerItems, CandidateBranch, deltaForSource, parseConfigPorcelain} from "../../src/cli/configPorcelain";

describe("parseConfigPorcelain", () => {
    it("config remote sin base configurada", () => {
        const out = "config\tremote\torigin\n";
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.config, {remote: "origin"});
        assert.deepStrictEqual(result.candidates, []);
        assert.deepStrictEqual(result.remotes, []);
        assert.strictEqual(result.deltas, undefined);
    });

    it("config base y remote, los dos presentes", () => {
        const out = ["config\tbase\tmain", "config\tremote\torigin", ""].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.config, {base: "main", remote: "origin"});
    });

    it("parsea remote-candidate a CandidateRemote[]", () => {
        const out = [
            "config\tremote\torigin",
            "remote-candidate\torigin\t1",
            "remote-candidate\tupstream\t0",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.remotes, [
            {name: "origin", current: true},
            {name: "upstream", current: false},
        ]);
    });

    it("parsea candidate a CandidateBranch[]", () => {
        const out = [
            "config\tremote\torigin",
            "candidate\tfeature/checkout\tremote\t0",
            "candidate\tfeature/checkout\tlocal\t1",
            "candidate\tmain\tremote\t0",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.candidates, [
            {name: "feature/checkout", origin: "remote", current: false},
            {name: "feature/checkout", origin: "local", current: true},
            {name: "main", origin: "remote", current: false},
        ]);
    });

    it("un candidate duplicado (misma rama, dos origenes) produce dos entradas, no una fusionada", () => {
        const out = [
            "config\tremote\torigin",
            "candidate\tfeature/x\tremote\t0",
            "candidate\tfeature/x\tlocal\t0",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.strictEqual(result.candidates.length, 2);
        assert.notStrictEqual(result.candidates[0], result.candidates[1]);
        assert.strictEqual(result.candidates[0].name, "feature/x");
        assert.strictEqual(result.candidates[1].name, "feature/x");
        assert.notStrictEqual(result.candidates[0].origin, result.candidates[1].origin);
    });

    it("parsea delta con origin y admite hasta dos filas", () => {
        const out = [
            "config\tremote\torigin",
            "delta\tfeature/checkout\tabc123def456\tremote",
            "delta\tfeature/checkout\tfedcba654321\tlocal",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.deltas, [
            {name: "feature/checkout", tip: "abc123def456", origin: "remote"},
            {name: "feature/checkout", tip: "fedcba654321", origin: "local"},
        ]);
    });

    it("sin registro delta el campo queda ausente, no undefined a medias", () => {
        const out = "config\tremote\torigin\n";
        const result = parseConfigPorcelain(out);
        assert.strictEqual("deltas" in result, false);
    });

    it("descarta un delta sin origin o con origin desconocido", () => {
        const out = [
            "config\tremote\torigin",
            "delta\tfeature/checkout\tabc123def456",
            "delta\tfeature/checkout\tabc123def456\tupstream",
            "delta\tfeature/checkout\tabc123def456\tremote",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.deltas, [
            {name: "feature/checkout", tip: "abc123def456", origin: "remote"},
        ]);
    });

    it("ignora etiquetas desconocidas", () => {
        const out = [
            "config\tremote\torigin",
            "future-tag\tsome\tfields",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.config, {remote: "origin"});
        assert.deepStrictEqual(result.candidates, []);
    });

    it("ignora campos extra al final de un registro conocido", () => {
        const out = [
            "config\tremote\torigin\textra1\textra2",
            "candidate\tfeature/x\tlocal\t1\textra",
            "delta\tfeature/x\tabc\tremote\textra",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.config, {remote: "origin"});
        assert.deepStrictEqual(result.candidates, [{
            name: "feature/x",
            origin: "local",
            current: true
        }]);
        assert.deepStrictEqual(result.deltas, [{name: "feature/x", tip: "abc", origin: "remote"}]);
    });

    it("una entrada de salida vacia no produce config ni candidatos", () => {
        const result = parseConfigPorcelain("");
        assert.deepStrictEqual(result.config, {remote: "origin"});
        assert.deepStrictEqual(result.candidates, []);
        assert.deepStrictEqual(result.remotes, []);
    });

    it("un candidate con origin desconocido se descarta entero", () => {
        const out = [
            "config\tremote\torigin",
            "candidate\tfeature/x\tupstream\t0",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.candidates, []);
    });

    // â”€â”€ offer (008 reading layouts) â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€

    it("parsea offer walk recommended y keys available", () => {
        const out = [
            "config\tremote\torigin",
            "offer\twalk\trecommended",
            "offer\tkeys\tavailable",
            "offer\tstep\tavailable",
            "offer\twhole\tavailable",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.offers, [
            {id: "walk", rank: "recommended"},
            {id: "keys", rank: "available"},
            {id: "step", rank: "available"},
            {id: "whole", rank: "available"},
        ]);
    });

    it("lee la cobertura de walk y la ignora si viene rota o en otra oferta", () => {
        const out = [
            "config\tremote\torigin",
            "offer\twalk\tavailable\t5\t300",
            "offer\tkeys\tavailable\t1\t2",
            "",
        ].join("\n");
        assert.deepStrictEqual(parseConfigPorcelain(out).offers, [
            {id: "walk", rank: "available", coverage: {covered: 5, total: 300}},
            {id: "keys", rank: "available"},
        ]);
        for (const tail of ["\t5", "\tx\t3", "\t4\t3", "\t-1\t3", "\t+1\t3"]) {
            const offers = parseConfigPorcelain(`offer\twalk\tavailable${tail}\n`).offers;
            assert.deepStrictEqual(offers, [{id: "walk", rank: "available"}], tail);
        }
    });

    it("sin registro offer el campo queda ausente", () => {
        const result = parseConfigPorcelain("config\tremote\torigin\n");
        assert.strictEqual("offers" in result, false);
    });

    it("descarta offer con id o rank desconocido", () => {
        const out = [
            "config\tremote\torigin",
            "offer\tauto\tavailable",
            "offer\twalk\tbest",
            "offer\tstep\tavailable",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.offers, [{id: "step", rank: "available"}]);
    });

    // â”€â”€ offer draft / draft-resume (011) â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€â”€

    it("parsea draft en un PR sin walkthrough ni borrador", () => {
        const out = [
            "config\tremote\torigin",
            "offer\tdraft\tavailable",
            "offer\tstep\tavailable",
            "offer\twhole\tavailable",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.offers, [
            {id: "draft", rank: "available"},
            {id: "step", rank: "available"},
            {id: "whole", rank: "available"},
        ]);
    });

    it("parsea draft-resume junto a walk cuando el borrador ya existe", () => {
        const out = [
            "config\tremote\torigin",
            "offer\twalk\trecommended",
            "offer\tdraft-resume\tavailable",
            "offer\tstep\tavailable",
            "offer\twhole\tavailable",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.offers, [
            {id: "walk", rank: "recommended"},
            {id: "draft-resume", rank: "available"},
            {id: "step", rank: "available"},
            {id: "whole", rank: "available"},
        ]);
    });

    it("un id parecido pero inexistente se sigue descartando", () => {
        const out = [
            "config\tremote\torigin",
            "offer\tdrafts\tavailable",
            "offer\tdraft_resume\tavailable",
            "offer\tdraft\tavailable",
            "",
        ].join("\n");
        const result = parseConfigPorcelain(out);
        assert.deepStrictEqual(result.offers, [{id: "draft", rank: "available"}]);
    });
});

describe("deltaForSource", () => {
    const deltas = [
        {name: "feature/x", tip: "aaa", origin: "remote" as const},
        {name: "feature/x", tip: "bbb", origin: "local" as const},
    ];

    it("remote source picks the remote row", () => {
        assert.deepStrictEqual(deltaForSource(deltas, "remote"), deltas[0]);
    });

    it("local and offline both pick the local row", () => {
        assert.deepStrictEqual(deltaForSource(deltas, "local"), deltas[1]);
        assert.deepStrictEqual(deltaForSource(deltas, "offline"), deltas[1]);
    });

    it("absent when that origin has no marker", () => {
        assert.strictEqual(deltaForSource([deltas[0]], "local"), undefined);
        assert.strictEqual(deltaForSource([deltas[1]], "remote"), undefined);
        assert.strictEqual(deltaForSource(undefined, "remote"), undefined);
        assert.strictEqual(deltaForSource([], "offline"), undefined);
    });
});

describe("branchPickerItems", () => {
    it("colapsa una rama local y remota del mismo nombre a una sola entrada", () => {
        const candidates: CandidateBranch[] = [
            {name: "develop", origin: "remote", current: false},
            {name: "develop", origin: "local", current: true},
            {name: "feature/discount", origin: "remote", current: false},
            {name: "feature/discount", origin: "local", current: false},
        ];
        const items = branchPickerItems(candidates);
        assert.strictEqual(items.length, 2);
        assert.deepStrictEqual(
            items.map((c) => c.name).sort(),
            ["develop", "feature/discount"]
        );
    });

    it("prefiere la fila marcada current cuando hay una para el mismo nombre", () => {
        const candidates: CandidateBranch[] = [
            {name: "develop", origin: "remote", current: false},
            {name: "develop", origin: "local", current: true},
        ];
        const items = branchPickerItems(candidates);
        assert.strictEqual(items.length, 1);
        assert.deepStrictEqual(items[0], {name: "develop", origin: "local", current: true});
    });

    it("una rama que sólo existe de un lado no se pierde", () => {
        const candidates: CandidateBranch[] = [
            {name: "main", origin: "remote", current: false},
        ];
        assert.deepStrictEqual(branchPickerItems(candidates), candidates);
    });

    it("lista vacía produce lista vacía", () => {
        assert.deepStrictEqual(branchPickerItems([]), []);
    });
});

describe("Compare exact revisions", () => {
    it("keeps local and remote candidates distinct regardless of record order", () => {
        const r = parseConfigPorcelain([
            "candidate-ref\tfeature\tremote\trefs/remotes/upstream/feature",
            "candidate\tfeature\tlocal\t1",
            "candidate\tfeature\tremote\t0",
            "candidate-ref\tfeature\tlocal\trefs/heads/feature",
        ].join("\n"));
        assert.deepStrictEqual(compareRevisionItems(r.candidates).map(c => [c.label, c.value]), [
            ["feature", "refs/heads/feature"], ["upstream/feature", "refs/remotes/upstream/feature"],
        ]);
        assert.deepStrictEqual(branchPickerItems(r.candidates).map(c => c.name), ["feature"]);
        assert.deepStrictEqual(compareRevisionItems(parseConfigPorcelain("candidate\tfeature\tremote\t0").candidates), []);
    });
});
