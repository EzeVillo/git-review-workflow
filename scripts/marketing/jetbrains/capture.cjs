// Reviews the pull request in the real IntelliJ IDEA window: real pointer, real
// keyboard, the shipped plugin and CLI. CaptureActivity only says where things are.
const fs = require('node:fs');
const cp = require('node:child_process');
const assert = require('node:assert/strict');
const {delay, xdo, moveTo, click, drag, type, key, recorder} = require('../screen.cjs');
const {LIMIT, FIXED} = require('../fixture.cjs');
process.env.PATH = `/work/bin:${process.env.PATH}`;
const out = process.env.MARKETING_OUT || '/output';
const {repo, version, before} = JSON.parse(fs.readFileSync(`${out}/session.json`, 'utf8'));
const git = (...args) => cp.execFileSync('git', args, {cwd: repo, encoding: 'utf8'}).trim();
const COMMENT = 'A successful sign-in also uses up an attempt. Is that intended?';

async function until(what, test, ms = 20000) {
    for (const end = Date.now() + ms; Date.now() < end; await delay(120)) if (await test()) return;
    throw new Error(`Timed out: ${what}`);
}
let sequence = Date.now();
async function ask(kind, wanted = '-') {
    const id = String(++sequence);
    fs.writeFileSync('/tmp/jb-query.part', `${id} ${kind} ${wanted}`); fs.renameSync('/tmp/jb-query.part', '/tmp/jb-query');
    let answer;
    await until(`answer to ${kind} ${wanted}`, () => {
        try {answer = fs.readFileSync('/tmp/jb-answer', 'utf8');} catch {return false;}
        return answer.startsWith(`${id} `);
    });
    answer = answer.slice(id.length + 1);
    if (answer.startsWith('error')) throw new Error(answer);
    return answer === 'none' ? undefined : answer;
}
const place = async (kind, wanted) => {
    let answer;
    await until(`${kind} ${wanted}`, async () => answer = await ask(kind, wanted));
    const [x, y, w, h] = answer.split(' ').map(Number);
    return {x, y, w, h, left: x, right: x + w, middle: y + h / 2};
};
const press = async (name, ms) => {const b = await place('control', name); await click(b.x + b.w / 2, b.middle, ms);};
const dialog = title => until(`dialog ${title}`, async () => (await ask('dialog'))?.includes(title));
const closed = () => until('dialog closed', async () => !(await ask('dialog')));
const tab = name => until(`tab ${name}`, async () => (await ask('tab'))?.includes(name));
const entry = () => /\[(\d+)\/14\]/.exec(cp.spawnSync('git', ['review', 'status'], {cwd: repo, encoding: 'utf8'}).stdout)?.[1];

(async () => {
    if (process.argv[2] === 'names') return console.log(await ask('dialog'), await ask('tab'), await ask('names'));
    if (await ask('control', 'Skip')) {await press('Skip'); await delay(700);}
    // The IDE opens the project's README by itself.
    for (let quiet = 0; quiet < 6;) {
        if (await ask('tab')) {quiet = 0; key('ctrl+F4');} else quiet++;
        await delay(500);
    }
    await ask('hide', 'Project'); assert.equal(await ask('window', 'gitReview.walkthrough'), 'shown');
    const start = await place('control', 'Start a review');
    // Room for the reason and the code: the panel takes a third of the window.
    await drag([start.x - 14, 600], [1130, 600]); await delay(700);
    await moveTo(620, 560);
    assert.equal(await ask('tab'), undefined, 'The film starts without open files');
    const film = recorder(out);
    await film.start();
    try {
        film.mark('before'); await delay(500);
        await press('Start a review');
        await dialog('branch'); await delay(700); type('rate', 70); await delay(600); key('Return');
        await dialog('origin'); await delay(900); key('Return');
        await dialog('rate-limit'); await delay(1100); film.mark('layout'); key('Return');
        await until('review', () => git('branch', '--show-current') === 'review/rate-limit' && entry() === '1');
        await closed(); await delay(500);
        await press('File', 700);
        await tab('policy.js'); await delay(500); film.mark('reading'); await delay(3300);

        await press('Next entry');
        await until('entry 2', () => entry() === '2'); await delay(900);
        await press('File');
        await tab('rate-limit.js'); await delay(500); film.mark('reason'); await delay(3600);

        const limit = await place('code', LIMIT), sign = await place('code', 'attempts >');
        await moveTo(limit.right + 60, limit.middle + 40, 500); film.mark('edit');
        await click(sign.right, limit.middle, 600); await delay(500); type('=');
        await delay(400); key('ctrl+s'); await moveTo(limit.right + 90, limit.middle + 90, 400);
        await until('saved fix', () => git('diff').includes(`+  if (${FIXED}) {`)); await delay(1100);

        key('alt+F12'); await delay(2300);
        // Room for the five results: the terminal opens at a third of the window.
        await drag([600, 566], [600, 350]); await moveTo(1000, 290, 300); await delay(600);
        film.mark('run'); type('npm test'); await delay(250); key('Return');
        await delay(2600); film.mark('tests'); await delay(3000);
        const tests = cp.spawnSync('node', ['--test'], {cwd: repo, encoding: 'utf8'});
        assert.equal(tests.status, 0, tests.stdout + tests.stderr);
        await ask('hide', 'Terminal'); await delay(500);

        await press('Next entry');
        await until('entry 3', () => entry() === '3'); await delay(900);
        await press('File');
        await tab('login.js'); await delay(500); film.mark('route'); await delay(1500);
        const used = await place('code', 'attempts.add(email);');
        await click(used.left + 4, used.middle, 600); key('Home', 'shift+End'); await delay(600);
        await press('Add comment', 700);
        await dialog('Add comment'); await delay(500);
        await press('Choose a destination'); await delay(700);
        key('Down', 'Down'); await delay(500); key('Return'); await delay(400);
        const body = await place('control', 'Comment'); await click(body.x + 60, body.y + 90, 400); type(COMMENT, 28); await delay(500);
        film.mark('comment'); await delay(700);
        await press('Save'); await closed();
        await delay(700); film.mark('commented'); await delay(2300);

        // The IDE shows the panel's title actions under the pointer.
        const panel = await place('control', 'Diff'); await moveTo(panel.x, panel.y - 60, 700); await delay(400);
        await press('Finish', 500);
        await dialog('Finish the review'); film.mark('destination'); await delay(1100);
        type('separate', 50); await delay(500); key('Return');
        await until('fixes', () => git('branch', '--show-current') === 'review-fixes/rate-limit');
        await until('staged', () => git('diff', '--cached', '--name-only') !== '');
        await closed(); await delay(1200); film.mark('finish'); await delay(2600);
        assert.deepEqual(git('diff', '--cached', '--name-only').split('\n'), ['.review/comments.md', 'src/rate-limit.js']);
        const patch = git('diff', '--cached');
        assert.ok(patch.includes(`+  if (${FIXED}) {`) && patch.includes(COMMENT));
        assert.equal(git('diff'), '');
        assert.equal(git('rev-parse', 'origin/rate-limit'), before, 'The pull request branch stays as it was');
        fs.writeFileSync(`${out}/verification.json`, JSON.stringify({client: `JetBrains plugin ${version}`, branch: git('branch', '--show-current'), tests: tests.stdout, patch}, null, 2));

        // The native Commit view shows what is left to commit.
        await ask('window', 'Commit'); await delay(1800); film.mark('result'); await delay(3200);
    } finally {
        film.still('last'); await film.stop();
    }
})().then(() => process.exit(0), error => {console.error(error); process.exit(1);});
