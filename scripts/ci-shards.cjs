"use strict";

const {appendFileSync, readFileSync, readdirSync} = require("node:fs");
const path = require("node:path");
const root = path.resolve(__dirname, "..");

function readProfile() {
    return JSON.parse(readFileSync(path.join(root, ".github/ci/test-timings.json"), "utf8"));
}

function readShardSettings(index, count) {
    if (index === undefined && count === undefined) return {index: 1, count: 1};
    if (!/^[1-9][0-9]*$/.test(index ?? "") || !/^[1-9][0-9]*$/.test(count ?? "")) {
        throw new Error("Shard index and count must both be positive integers.");
    }
    const parsed = {index: Number(index), count: Number(count)};
    if (!Number.isSafeInteger(parsed.index) || !Number.isSafeInteger(parsed.count) || parsed.index > parsed.count) {
        throw new Error("Shard index must be within the configured count.");
    }
    return parsed;
}

function platformName(value = process.platform) {
    const names = {linux: "linux", Linux: "linux", "ubuntu-latest": "linux", darwin: "macos", macOS: "macos", macos: "macos", "macos-latest": "macos", win32: "windows", Windows: "windows", windows: "windows", "windows-latest": "windows"};
    if (!names[value]) throw new Error(`Unknown runner platform: ${value}`);
    return names[value];
}

// Only explicitly audited files split into cases: their fixtures reset before
// each test. Everything else retains its complete file lifecycle. Names come
// from the loaded Mocha suite, so new cases stay covered.
function unitsFor(files, config, inventory = {}) {
    return files.flatMap(file => {
        const milliseconds = config.files[file] ?? config.defaultMilliseconds;
        if (!Number.isFinite(milliseconds) || milliseconds < 0) throw new Error(`Invalid duration for ${file}`);
        if (!config.splitFiles?.includes(file)) return [{file, milliseconds}];
        const measured = config.cases[file];
        if (!measured || !Object.keys(measured).length) throw new Error(`Missing case timings for ${file}`);
        const names = inventory[file] ?? Object.keys(measured);
        if (!names.length || new Set(names).size !== names.length) throw new Error(`Duplicate or missing case names in ${file}`);
        return names.map(name => {
            const weight = measured[name] ?? milliseconds / Object.keys(measured).length;
            if (!Number.isFinite(weight) || weight < 0) throw new Error(`Invalid case duration: ${file}: ${name}`);
            return {file, name, milliseconds: weight};
        });
    });
}

function planShards(suite, files, count, profile = readProfile(), platform = platformName(), inventory = {}) {
    const config = profile.suites[suite]?.[platform];
    if (!config) throw new Error(`Unknown test suite/platform: ${suite}/${platform}`);
    if (!Number.isFinite(config.fixedMilliseconds) || config.fixedMilliseconds < 0) throw new Error("Invalid fixed runner duration.");
    const partialFileMilliseconds = config.partialFileMilliseconds ?? 0;
    if (!Number.isFinite(partialFileMilliseconds) || partialFileMilliseconds < 0) throw new Error("Invalid partial-file preparation duration.");
    if (!files.length || new Set(files).size !== files.length) throw new Error("Test files must be nonempty and unique.");
    const key = unit => `${unit.file}\0${unit.name ?? ""}`;
    const units = unitsFor(files, config, inventory).sort((a, b) => b.milliseconds - a.milliseconds || (key(a) < key(b) ? -1 : key(a) > key(b) ? 1 : 0));
    if (!Number.isSafeInteger(count) || count < 1 || count > units.length) throw new Error("Invalid shard count.");
    const shards = Array.from({length: count}, () => ({units: [], work: 0}));
    for (const unit of units) {
        const preparation = shard => unit.name !== undefined && !shard.units.some(other => other.file === unit.file) ? partialFileMilliseconds : 0;
        const cost = shard => shard.work + preparation(shard);
        const shard = shards.reduce((best, candidate) => cost(candidate) < cost(best) ||
            (cost(candidate) === cost(best) && candidate.units.length < best.units.length) ? candidate : best);
        shard.work += preparation(shard) + unit.milliseconds;
        shard.units.push(unit);
    }
    return shards.map(({units: selected, work}) => ({
        files: [...new Set(selected.map(unit => unit.file))].sort(),
        units: selected,
        estimatedMilliseconds: config.fixedMilliseconds + work,
    }));
}

function selectShard(suite, files, index, count, profile = readProfile(), platform = platformName(), inventory = {}) {
    if (!Number.isSafeInteger(index) || index < 1 || index > count) throw new Error("Invalid shard index.");
    return planShards(suite, files, count, profile, platform, inventory)[index - 1];
}

function listSuiteFiles(suite) {
    if (suite === "vscode") {
        const directory = path.join(root, "vscode-extension/test/integration");
        const visit = relative => readdirSync(path.join(directory, relative), {withFileTypes: true}).flatMap(entry => {
            const name = relative ? `${relative}/${entry.name}` : entry.name;
            if (entry.isDirectory()) return visit(name);
            return entry.isFile() && name.endsWith(".spec.ts") ? [name.replace(/\.ts$/, ".js")] : [];
        });
        return visit("").sort();
    }
    throw new Error(`Unknown test suite: ${suite}`);
}

function validateWorkflow(yaml, profile = readProfile()) {
    const errors = [];
    const jobBlock = job => yaml.split(new RegExp(`^  ${job}:\\s*$`, "m"))[1]?.split(/^  [\w-]+:/m)[0] ?? "";
    const macosSteps = jobBlock("macos").split(/^      - /m);
    const step = macosSteps.find(text => /^\s+run: npm run test:integration\s*$/m.test(text)) ?? "";
    const setting = name => step.match(new RegExp(`^\\s+VSCODE_TEST_${name}: (\\d+)\\s*$`, "m"))?.[1];
    if (profile.suites.vscode.macos.shards !== 1 || setting("SHARD") !== "1" || setting("SHARDS") !== "1") {
        errors.push("macos: expected vscode whole, as shard 1 of 1");
    }
    // tests/suite splits itself by the name of each test, so it needs no timings.
    for (const [job, suite] of [["suite", "go"], ["vscode-extension", "vscode"]]) {
        const rows = [...jobBlock(job).matchAll(/^\s*-\s*\{\s*os:\s*([\w-]+),\s*shard:\s*(\d+),\s*shards:\s*(\d+)\s*\}/gm)];
        for (const platform of ["linux", "windows"]) {
            const selected = rows.filter(row => platformName(row[1]) === platform);
            const count = profile.suites[suite][platform].shards;
            const indices = selected.map(row => Number(row[2])).sort((a, b) => a - b);
            if (JSON.stringify(indices) !== JSON.stringify(Array.from({length: count}, (_, i) => i + 1)) || selected.some(row => Number(row[3]) !== count)) {
                errors.push(`${job}: expected exactly ${platform} shards 1..${count}, each with shards=${count}`);
            }
        }
    }
    if (!/^\s+TEST_SHARD: \$\{\{ matrix\.shard \}\}\s*\n\s+TEST_SHARDS: \$\{\{ matrix\.shards \}\}\s*$/m.test(jobBlock("suite"))) {
        errors.push("suite: each job must run the shard that the matrix gives it");
    }
    return errors;
}

function check() {
    const profile = readProfile();
    const errors = validateWorkflow(readFileSync(path.join(root, ".github/workflows/ci.yml"), "utf8"), profile);
    const lines = ["## CI test distribution", "", "| Suite | Runner | Shards | Maximum estimated minutes |", "|---|---|---:|---:|"];
    for (const suite of ["vscode"]) for (const platform of ["linux", "macos", "windows"]) {
        const files = listSuiteFiles(suite);
        const config = profile.suites[suite][platform];
        const plan = planShards(suite, files, config.shards, profile, platform);
        const key = unit => `${unit.file}\0${unit.name ?? ""}`;
        const expected = unitsFor(files, config).map(key).sort();
        const selected = plan.flatMap(shard => shard.units).map(key).sort();
        if (JSON.stringify(expected) !== JSON.stringify(selected)) errors.push(`${suite}/${platform}: incomplete or duplicate case coverage`);
        const maximum = Math.max(...plan.map(shard => shard.estimatedMilliseconds));
        lines.push(`| ${suite} | ${platform} | ${config.shards} | ${(maximum / 60000).toFixed(2)} |`);
    }
    console.log(lines.join("\n"));
    if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, lines.join("\n") + "\n");
    if (errors.length) throw new Error(errors.join("\n"));
}

module.exports = {readProfile, readShardSettings, platformName, planShards, selectShard, listSuiteFiles, unitsFor, validateWorkflow};
if (require.main === module) {
    try {
        const [suite, index, count, platform] = process.argv.slice(2);
        if (suite === "check") check();
        else {
            const settings = readShardSettings(index, count);
            const shard = selectShard(suite, listSuiteFiles(suite), settings.index, settings.count, readProfile(), platformName(platform));
            console.log(JSON.stringify(shard));
        }
    } catch (error) {
        console.error(error.message);
        process.exitCode = 1;
    }
}
