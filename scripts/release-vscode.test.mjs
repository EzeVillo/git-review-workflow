import assert from "node:assert/strict";
import {spawnSync} from "node:child_process";
import {createHash} from "node:crypto";
import {copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from "node:fs";
import {tmpdir} from "node:os";
import {basename, delimiter, join} from "node:path";
import test from "node:test";

const workflow = readFileSync(new URL("../.github/workflows/release-vscode.yml", import.meta.url), "utf8");
const steps = workflow.replace(/\r\n/g, "\n").split(/^      - name: /m).slice(1);
const version = "1.2.3";
const tag = "vscode-v" + version;
const filename = "git-review-workflow-" + version + ".vsix";
const built = "vscode-extension/" + filename;
const repository = "example/git-review-workflow";

function runStep(name, cwd, env) {
    const step = steps.find(block => block.startsWith(name + "\n"));
    assert.ok(step, "missing workflow step " + name);
    const script = step.split(/^        run: \|\n/m)[1];
    assert.ok(script, "missing run block in " + name);
    const result = spawnSync("bash", ["-e", "-c", script.replace(/^ {10}/gm, "")], {cwd, env, encoding: "utf8"});
    assert.ifError(result.error);
    assert.equal(result.signal, null);
    return result;
}

const mock = `#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const tool = path.basename(process.argv[1]);
const args = process.argv.slice(2);
const asset = tool === "vsce" && args[0] === "publish" ? fs.readFileSync(args[2], "utf8")
    : tool === "npx" && args[2] === "publish" ? fs.readFileSync(args[3], "utf8") : undefined;
const token = tool === "npx" ? process.env.OVSX_PAT : undefined;
fs.appendFileSync(process.env.AUDIT_LOG, JSON.stringify({tool, args, asset, token}) + "\\n");
if (tool === "gh") {
    switch (args[1]) {
    case "view": process.exit(process.env.AUDIT_RECOVER === "yes" ? 0 : 1);
    case "download":
        fs.writeFileSync(path.join(args[8], args[6]), "original tagged bytes");
        break;
    case "create":
        if (fs.readFileSync(args[3], "utf8") !== "new build bytes") process.exit(92);
        break;
    case "edit": break;
    default: process.exit(93);
    }
} else if (tool === "vsce" && args[0] === "show") {
    if (process.env.AUDIT_METADATA === "unavailable") process.exit(1);
    console.log(process.env.AUDIT_METADATA);
} else if (tool === "vsce" && args[0] === "publish") {
    process.exit(Number(process.env.AUDIT_PUBLISH_EXIT));
} else if (tool === "curl" && args.includes("-w")) {
    const listing = process.env.AUDIT_OPENVSX;
    fs.writeFileSync(args[args.indexOf("-o") + 1], listing === "absent" ? '{"error":"Extension not found"}' : listing);
    process.stdout.write(listing === "absent" ? "404" : listing === "unavailable" ? "503" : "200");
} else if (tool === "curl") {
    console.log(process.env.AUDIT_OPENVSX_SHA256 + "  git-review-workflow.vsix");
} else if (tool === "npx" && args[2] === "publish") {
    process.exit(Number(process.env.AUDIT_OVSX_EXIT));
} else {
    process.exit(94);
}
`;

const sha256 = bytes => createHash("sha256").update(bytes).digest("hex");
const listing = bytes => JSON.stringify({versions: [{version, properties: [{
    key: "Microsoft.VisualStudio.Services.VsixSha256",
    value: sha256(bytes),
}]}]});
const openVsxApi = "https://open-vsx.org/api/EzeVillo/git-review-workflow/" + version;
const openVsxSha = openVsxApi + "/file/EzeVillo.git-review-workflow-" + version + ".sha256";
const openVsxVersion = JSON.stringify({namespace: "EzeVillo", name: "git-review-workflow", version, files: {sha256: openVsxSha}});

// `status` is the Marketplace step's exit code and `openVsxStatus` the Open
// VSX step's; the GitHub release is only finalized when both succeed.
for (const scenario of [
    {name: "first release uploads the artifact it just attached", metadata: "unavailable", publishes: true, status: 0, uploads: true, openVsxStatus: 0},
    {name: "retry uploads the recovered archive when its version is absent", recover: true, metadata: "undefined", publishes: true, status: 0, uploads: true, openVsxStatus: 0},
    {name: "retry skips an upload only if the recovered archive matches", recover: true, metadata: listing("original tagged bytes"), status: 0, uploads: true, openVsxStatus: 0},
    {name: "different Marketplace bytes block finalization", recover: true, metadata: listing("other bytes"), status: 2},
    {name: "upload failure blocks finalization and preserves its exit code", recover: true, metadata: "undefined", publishes: true, status: 19},
    {name: "retry skips the Open VSX upload only if the recovered archive matches", recover: true, metadata: listing("original tagged bytes"), status: 0,
        openVsx: openVsxVersion, openVsxSha256: sha256("original tagged bytes"), openVsxStatus: 0},
    {name: "different Open VSX bytes block finalization", recover: true, metadata: listing("original tagged bytes"), status: 0,
        openVsx: openVsxVersion, openVsxSha256: sha256("other bytes"), openVsxStatus: 2},
    {name: "Open VSX upload failure blocks finalization and preserves its exit code", recover: true, metadata: listing("original tagged bytes"), status: 0,
        uploads: true, ovsxExit: 17, openVsxStatus: 17},
    {name: "an unexpected Open VSX answer blocks finalization", recover: true, metadata: listing("original tagged bytes"), status: 0,
        openVsx: "unavailable", openVsxStatus: 1},
]) {
    test(scenario.name, t => {
        const cwd = mkdtempSync(join(tmpdir(), "release-vscode-test-"));
        t.after(() => rmSync(cwd, {recursive: true, force: true}));
        const tools = join(cwd, "tools");
        const output = join(cwd, "output");
        const trace = join(cwd, "trace");
        mkdirSync(tools);
        const npmBin = join(cwd, "vscode-extension", "node_modules", ".bin");
        mkdirSync(npmBin, {recursive: true});
        mkdirSync(join(cwd, "vscode-extension", "scripts"), {recursive: true});
        writeFileSync(join(cwd, built), "new build bytes");
        writeFileSync(join(cwd, "vscode-extension", "CHANGELOG.md"), "## [1.2.3]\n\nRelease notes.\n");
        copyFileSync(new URL("../vscode-extension/scripts/marketplace-vsix-status.mjs", import.meta.url),
            join(cwd, "vscode-extension", "scripts", "marketplace-vsix-status.mjs"));
        for (const tool of ["npx", "gh", "curl"]) writeFileSync(join(tools, tool), mock, {mode: 0o755});
        writeFileSync(join(npmBin, "vsce"), mock, {mode: 0o755});
        const env = {
            ...process.env, PATH: tools + delimiter + process.env.PATH, TMPDIR: cwd,
            GITHUB_OUTPUT: output, GITHUB_REF_NAME: tag, GITHUB_REPOSITORY: repository,
            VERSION: version, PUBLISH_TOKEN: "fake-test-token",
            AUDIT_LOG: trace, AUDIT_RECOVER: scenario.recover ? "yes" : "no",
            AUDIT_METADATA: scenario.metadata, AUDIT_PUBLISH_EXIT: scenario.status === 19 ? "19" : "0",
            AUDIT_OPENVSX: scenario.openVsx ?? "absent", AUDIT_OPENVSX_SHA256: scenario.openVsxSha256 ?? "",
            AUDIT_OVSX_EXIT: String(scenario.ovsxExit ?? 0),
        };

        const recovered = runStep("Create or recover the GitHub release artifact", cwd, env);
        assert.equal(recovered.status, 0, recovered.stderr);
        const asset = readFileSync(output, "utf8").match(/^vsix=(.+)\n$/)?.[1];
        assert.ok(asset, "no VSIX output");
        assert.equal(basename(asset), filename);
        const published = runStep("Publish the release VSIX to the VS Code Marketplace", cwd, {...env, VSIX: asset});
        assert.equal(published.status, scenario.status, published.stderr);
        let finalizes = false;
        if (published.status === 0) {
            const mirrored = runStep("Publish the release VSIX to Open VSX", cwd,
                {...env, VSIX: asset, OVSX_PAT: "fake-ovsx-token"});
            assert.equal(mirrored.status, scenario.openVsxStatus, mirrored.stderr);
            if (mirrored.status === 0) {
                finalizes = true;
                const finalized = runStep("Publish the GitHub release", cwd, env);
                assert.equal(finalized.status, 0, finalized.stderr);
            }
        }

        const calls = readFileSync(trace, "utf8").trimEnd().split("\n").map(line => JSON.parse(line));
        const summary = ({tool, args}) => tool === "gh" ? [tool, ...args.slice(0, 2)]
            : tool === "curl" ? [tool, args.at(-1)]
            : tool === "npx" ? [tool, args[0], args[2], args[3]]
            : [tool, args[0]];
        assert.deepEqual(calls.map(summary), [
            ["gh", "release", "view"],
            ["gh", "release", scenario.recover ? "download" : "create"],
            ["vsce", "show"],
            ...(scenario.publishes ? [["vsce", "publish"]] : []),
            ...(scenario.status === 0 ? [["curl", openVsxApi]] : []),
            ...(scenario.openVsxSha256 ? [["curl", openVsxSha]] : []),
            ...(scenario.uploads ? [["npx", "--yes", "publish", asset]] : []),
            ...(finalizes ? [["gh", "release", "edit"]] : []),
        ]);
        assert.deepEqual(calls[2].args, ["show", "EzeVillo.git-review-workflow", "--json"]);
        if (scenario.recover) {
            assert.deepEqual(calls[1].args.slice(0, 8),
                ["release", "download", tag, "--repo", repository, "--pattern", filename, "--dir"]);
            assert.equal(asset, join(calls[1].args[8], filename));
        } else {
            assert.equal(asset, built);
            assert.deepEqual(calls[1].args.slice(0, 6), ["release", "create", tag, asset, "--repo", repository]);
            assert.ok(calls[1].args.includes("--draft"));
        }
        if (scenario.publishes) {
            assert.deepEqual(calls[3], {
                tool: "vsce", args: ["publish", "--packagePath", asset, "--pat", "fake-test-token"],
                asset: scenario.recover ? "original tagged bytes" : "new build bytes",
            });
        }
        const upload = calls.find(call => call.tool === "npx");
        if (scenario.uploads) {
            // Pinned like the other release tools, and the token travels in
            // OVSX_PAT rather than on the command line.
            assert.match(upload.args[1], /^ovsx@\d+\.\d+\.\d+$/);
            assert.equal(upload.args.length, 4);
            assert.equal(upload.token, "fake-ovsx-token");
            assert.equal(upload.asset, scenario.recover ? "original tagged bytes" : "new build bytes");
        } else {
            assert.equal(upload, undefined);
        }
        if (finalizes) assert.ok(calls.at(-1).args.includes("--draft=false"));
    });
}
