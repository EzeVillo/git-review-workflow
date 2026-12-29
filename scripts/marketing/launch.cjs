// Opens the pinned VS Code with this checkout's extension installed in a
// throwaway profile, on the disposable pull request.
const fs = require('node:fs');
const cp = require('node:child_process');
const {createFixture} = require('./fixture.cjs');
const out = process.env.MARKETING_OUT || '/output';
const built = '/work/vscode-extension';
const root = fs.mkdtempSync('/tmp/grv-film-');
fs.mkdirSync(out, {recursive: true});
process.env.PATH = `/work/bin:${process.env.PATH}`;
const repo = createFixture(root, out);
const profile = `${root}/profile`;
const {version} = JSON.parse(fs.readFileSync(`${built}/package.json`, 'utf8'));
const installed = `${root}/extensions/ezevillo.git-review-workflow-${version}`;
fs.mkdirSync(installed, {recursive: true}); fs.mkdirSync(`${profile}/User`, {recursive: true});
for (const part of ['package.json', 'dist', 'media']) fs.cpSync(`${built}/${part}`, `${installed}/${part}`, {recursive: true});
fs.writeFileSync(`${profile}/User/settings.json`, JSON.stringify({
    'workbench.colorTheme': 'Default Dark Modern', 'window.zoomLevel': 1.5,
    'window.title': 'login-service', 'window.commandCenter': false, 'window.menuBarVisibility': 'hidden',
    'workbench.layoutControl.enabled': false, 'workbench.navigationControl.enabled': false,
    'editor.fontSize': 16, 'editor.lineHeight': 25, 'editor.minimap.enabled': false,
    'editor.scrollBeyondLastLine': false, 'editor.renderLineHighlight': 'none', 'editor.occurrencesHighlight': 'off',
    'editor.stickyScroll.enabled': false, 'editor.lightbulb.enabled': 'off', 'editor.hover.enabled': false,
    'editor.quickSuggestions': false, 'editor.suggestOnTriggerCharacters': false,
    'diffEditor.renderSideBySide': false, 'workbench.startupEditor': 'none', 'workbench.tips.enabled': false,
    'workbench.editor.enablePreview': false, 'workbench.editor.empty.hint': 'hidden', 'workbench.secondarySideBar.defaultVisibility': 'hidden',
    'breadcrumbs.enabled': false, 'terminal.integrated.fontSize': 14, 'terminal.integrated.shellIntegration.enabled': false,
    'terminal.integrated.defaultProfile.linux': 'demo', 'terminal.integrated.initialHint': false,
    'terminal.integrated.profiles.linux': {demo: {path: '/bin/bash', args: ['--noprofile', '--norc'], env: {PS1: '$ '}}},
    'git.openRepositoryInParentFolders': 'never', 'git.autofetch': false,
    'security.workspace.trust.enabled': false, 'extensions.ignoreRecommendations': true,
    'telemetry.telemetryLevel': 'off', 'update.mode': 'none', 'chat.disableAIFeatures': true,
}, null, 2));
fs.writeFileSync(`${out}/session.json`, JSON.stringify({repo, version, before: cp.execFileSync('git', ['rev-parse', 'origin/rate-limit'], {cwd: repo, encoding: 'utf8'}).trim()}));
const code = cp.spawn('/work/vscode-extension/.vscode-test/vscode-linux-x64-1.136.1/code', [repo,
    `--user-data-dir=${profile}`, `--extensions-dir=${root}/extensions`, '--remote-debugging-port=9333', '--no-sandbox', '--disable-gpu',
    '--skip-welcome', '--skip-release-notes', '--disable-workspace-trust', '--window-size=1600,900'], {stdio: 'ignore', detached: true});
code.unref();
console.log(repo);
