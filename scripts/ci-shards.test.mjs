import assert from "node:assert/strict";
import {chmodSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync} from "node:fs";
import {spawnSync} from "node:child_process";
import {tmpdir} from "node:os";
import path from "node:path";
import {test} from "node:test";
import sharding from "./ci-shards.cjs";

const {planShards, selectShard, readShardSettings, listSuiteFiles, readProfile, validateWorkflow,
    unitsFor, platformName} = sharding;
const config = {shards: 3, fixedMilliseconds: 10, defaultMilliseconds: 40,
    files: {a: 100, b: 90, c: 80, d: 30, e: 20, f: 10}, splitFiles: [], cases: {}};
const profile = {suites: {vscode: {windows: config}}};
const plan = (files, count, p = profile) => planShards("vscode", files, count, p, "windows");

test("balances measured durations instead of positions in the file list", () => {
    const shards = plan(["a", "b", "c", "d", "e", "f"], 3);
    assert.deepEqual(shards.map(shard => shard.estimatedMilliseconds), [120, 120, 120]);
    assert.deepEqual(shards.map(shard => shard.files), [["a", "f"], ["b", "e"], ["c", "d"]]);
});

test("whole files belong to exactly one nonempty shard and new files stay covered", () => {
    const files = ["a", "b", "c", "d", "e", "f", "new-file"];
    for (let count = 1; count <= files.length; count++) {
        const shards = plan(files, count);
        assert.ok(shards.every(shard => shard.units.length > 0));
        assert.deepEqual(shards.flatMap(shard => shard.files).sort(), files.toSorted());
    }
    assert.equal(plan(["new-file"], 1)[0].estimatedMilliseconds, 50);
});

test("audited files split by independent case and retain new cases exactly once", () => {
    const measured = {fixedMilliseconds: 0, defaultMilliseconds: 20, files: {a: 90, b: 10},
        splitFiles: ["a"], cases: {a: {slow: 60, quick: 30}}};
    const inventory = {a: ["quick", "new", "slow"]};
    const shards = planShards("vscode", ["a", "b"], 3, {suites: {vscode: {windows: measured}}}, "windows", inventory);
    assert.deepEqual(shards.flatMap(s => s.units.map(u => [u.file, u.name ?? null])).sort(),
        [["a", "new"], ["a", "quick"], ["a", "slow"], ["b", null]].sort());
    assert.deepEqual(shards.map(s => s.estimatedMilliseconds), [60, 45, 40]);
    assert.deepEqual(unitsFor(["a"], measured).map(u => u.name).sort(), ["quick", "slow"]);
    assert.throws(() => unitsFor(["a"], measured, {a: ["same", "same"]}));
    assert.throws(() => unitsFor(["a"], {...measured, cases: {}}));
});

test("zero-cost skips produce nonempty partitions and enumeration order is irrelevant", () => {
    const zero = {suites: {vscode: {windows: {...config, fixedMilliseconds: 0, defaultMilliseconds: 0, files: {}}}}};
    assert.deepEqual(plan(["a", "b", "c"], 3, zero).map(s => s.files), [["a"], ["b"], ["c"]]);
    assert.deepEqual(plan(["a", "b", "c", "d"], 3), plan(["d", "c", "b", "a"], 3));
    assert.deepEqual(plan(["c", "a", "b"], 1)[0].files, ["a", "b", "c"]);
});

test("partial-file preprocessing is charged once and affects case placement", () => {
    const config = {fixedMilliseconds: 0, partialFileMilliseconds: 20, defaultMilliseconds: 10,
        files: {a: 60, b: 35}, splitFiles: ["a"], cases: {a: {slow: 30, medium: 20, quick: 10}}};
    const shards = planShards("vscode", ["a", "b"], 2, {suites: {vscode: {windows: config}}}, "windows");
    assert.deepEqual(shards.map(shard => shard.estimatedMilliseconds), [65, 70]);
    assert.equal(shards[1].units.filter(unit => unit.file === "a").length, 2);
    assert.throws(() => planShards("vscode", ["a"], 1,
        {suites: {vscode: {windows: {...config, partialFileMilliseconds: -1}}}}, "windows"));
});

test("rejects invalid settings, platforms, costs, and empty or duplicate inputs", () => {
    assert.deepEqual(readShardSettings(undefined, undefined), {index: 1, count: 1});
    assert.deepEqual(readShardSettings("2", "3"), {index: 2, count: 3});
    for (const args of [["2", undefined], [undefined, "3"], ["0", "3"], ["4", "3"], ["1.5", "3"], ["1", "bad"]]) assert.throws(() => readShardSettings(...args));
    assert.throws(() => selectShard("vscode", ["a"], 2, 1, profile, "windows"));
    assert.throws(() => plan(["a"], 2));
    assert.throws(() => plan([], 1));
    assert.throws(() => plan(["a", "a"], 1));
    assert.throws(() => planShards("missing", ["a"], 1, profile, "windows"));
    assert.throws(() => plan(["a"], 1, {suites: {vscode: {windows: {...config, files: {a: -1}}}}}));
    assert.throws(() => platformName("unknown"));
    assert.equal(platformName("darwin"), "macos");
    assert.equal(platformName("Windows"), "windows");
});

test("the actual partitions cover each case once in nonempty groups", () => {
    const actual = readProfile();
    const yaml = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8");
    assert.deepEqual(validateWorkflow(yaml, actual), []);
    for (const suite of ["vscode"]) for (const platform of ["linux", "macos", "windows"]) {
        const files = listSuiteFiles(suite), config = actual.suites[suite][platform];
        const shards = planShards(suite, files, config.shards, actual, platform);
        const key = u => `${u.file}\0${u.name ?? ""}`;
        assert.deepEqual(shards.flatMap(s => s.units).map(key).sort(), unitsFor(files, config).map(key).sort());
        assert.ok(shards.every(s => s.units.length > 0));
    }
});

test("workflow drift cannot drop or duplicate shards", () => {
    const actual = readProfile();
    const yaml = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8");
    const rejects = (from, to, start) => {
        const changed = yaml.slice(0, start) + yaml.slice(start).replace(from, to);
        assert.notEqual(changed, yaml);
        assert.ok(validateWorkflow(changed, actual).length > 0, `${from} -> ${to}`);
    };
    const job = name => {
        const start = yaml.search(new RegExp(`^  ${name}:`, "m"));
        assert.ok(start > 0);
        return start;
    };
    for (const name of ["suite", "vscode-extension"]) {
        const start = job(name);
        for (const os of ["ubuntu-latest", "windows-latest"]) {
            const row = yaml.slice(start).match(new RegExp(`^.*- \\{ os: ${os}, shard: 1, shards: \\d+ \\}.*$`, "m"))?.[0];
            assert.ok(row);
            rejects(row, "", start);
            rejects(row, row.replace("shard: 1", "shard: 2"), start);
        }
    }
    rejects("TEST_SHARD: ${{ matrix.shard }}", "TEST_SHARD: 1", job("suite"));
    rejects("run: npm run test:integration", "run: true", job("macos"));
    rejects("VSCODE_TEST_SHARDS: 1", "VSCODE_TEST_SHARDS: 2", job("macos"));
});

test("the Bats runner isolates stdin, runs files at once, and preserves failures while checking every file", {skip: process.platform === "win32"}, () => {
    const temporary = mkdtempSync(path.join(tmpdir(), "ci-bats-runner-"));
    try {
        const stub = path.join(temporary, "bats"), calls = path.join(temporary, "calls");
        // Every call appends one short line, which concurrent processes do not mix.
        writeFileSync(stub, `#!/bin/sh
set -eu
cat >/dev/null
for file; do :; done
printf '%s\\n' "$file" >>"$CI_BATS_CALLS"
printf '1..1\\n'
if [ "$file" = "$CI_BATS_FAILING" ]; then exit 1; fi
`);
        chmodSync(stub, 0o755);
        const files = readdirSync(new URL("../tests", import.meta.url)).filter(name => name.endsWith(".bats")).map(name => `tests/${name}`).sort();
        assert.ok(files.length > 1);
        for (const jobs of ["1", "4"]) for (const failing of ["", files[0]]) {
            writeFileSync(calls, "");
            const result = spawnSync("sh", ["scripts/ci-bats.sh"], {
                cwd: new URL("..", import.meta.url), encoding: "utf8", input: "this is not for the tests\n", env: {...process.env,
                    PATH: `${temporary}${path.delimiter}${process.env.PATH}`, CI_BATS_CALLS: calls, CI_BATS_FAILING: failing, TEST_JOBS: jobs}
            });
            assert.deepEqual(readFileSync(calls, "utf8").trim().split("\n").sort(), files);
            assert.equal(result.status, failing ? 1 : 0, result.stdout + result.stderr);
            // The failed logs close the output, where a reader starts.
            const logs = result.stdout.match(/^CI file: .+/gm);
            assert.equal(logs.length, files.length);
            if (failing) assert.equal(logs.at(-1), `CI file: ${failing}`);
        }
    } finally { rmSync(temporary, {recursive: true, force: true}); }
});
