// Reviews the pull request in the real VS Code window: real pointer, real
// keyboard, the shipped extension and CLI. DevTools only says where things are.
const fs = require('node:fs');
const cp = require('node:child_process');
const assert = require('node:assert/strict');
const {chromium} = require('/opt/marketing/node_modules/playwright-core');
const {delay, xdo, moveTo, click, drag, type, key, recorder} = require('./screen.cjs');
const {LIMIT, FIXED} = require('./fixture.cjs');
const out = process.env.MARKETING_OUT || '/output';
const {repo, version, before} = JSON.parse(fs.readFileSync(`${out}/session.json`, 'utf8'));
const git = (...args) => cp.execFileSync('git', args, {cwd: repo, encoding: 'utf8'}).trim();
const COMMENT = 'A successful sign-in also uses up an attempt. Is that intended?';

async function until(what, test, ms = 20000) {
    for (const end = Date.now() + ms; Date.now() < end; await delay(120)) if (await test()) return;
    throw new Error(`Timed out: ${what}`);
}

(async () => {
    const browser = await chromium.connectOverCDP('http://127.0.0.1:9333');
    const page = browser.contexts()[0].pages()[0];
    // Without a window manager VS Code opens at its own size; fill the screen.
    const [window] = xdo('search', '--onlyvisible', '--name', '^login-service$').split('\n');
    xdo('windowmove', window, 0, 0); xdo('windowsize', window, 1600, 900); xdo('windowfocus', window);
    const scale = await page.evaluate(() => devicePixelRatio);
    await until('window size', () => page.evaluate(() => Math.round(innerWidth * devicePixelRatio) >= 1598 && screenX === 0));
    await delay(800);
    const shown = async build => {
        for (const frame of page.frames()) {
            const found = build(frame);
            for (let i = 0; i < await found.count().catch(() => 0); i++) if (await found.nth(i).isVisible().catch(() => false)) return found.nth(i);
        }
    };
    const box = async (what, build) => {
        let target;
        await until(what, async () => target = await shown(build));
        const b = await target.boundingBox();
        return {x: b.x * scale, y: b.y * scale, w: b.width * scale, h: b.height * scale};
    };
    const press = async (what, build, ms) => {const b = await box(what, build); await click(b.x + b.w / 2, b.y + b.h / 2, ms);};
    const button = name => frame => frame.getByRole('button', {name, exact: true});
    /** Screen position of `text` in the active editor: its left edge, right edge and middle. */
    const inEditor = async text => {
        const r = await page.evaluate(wanted => {
            for (const line of document.querySelectorAll('.editor-group-container.active .view-line')) {
                const walker = document.createTreeWalker(line, NodeFilter.SHOW_TEXT), nodes = [];
                while (walker.nextNode()) nodes.push(walker.currentNode);
                const whole = nodes.map(n => n.data).join('').replaceAll('\u00a0', ' '), from = whole.indexOf(wanted);
                if (from < 0) continue;
                const point = at => {for (const n of nodes) {if (at <= n.length) return [n, at]; at -= n.length;}};
                const range = document.createRange();
                range.setStart(...point(from)); range.setEnd(...point(from + wanted.length));
                const b = range.getBoundingClientRect();
                return {left: b.left, right: b.right, y: b.top + b.height / 2};
            }
        }, text);
        assert.ok(r, `Not on screen: ${text}`);
        return {left: r.left * scale, right: r.right * scale, y: r.y * scale};
    };
    const picker = title => until(`picker ${title}`, () => page.evaluate(t => document.querySelector('.quick-input-widget:not([style*="display: none"]) .quick-input-title')?.textContent.includes(t) && !!document.querySelector('.quick-input-list .monaco-list-row'), title));
    const entry = () => /\[(\d+)\/14\]/.exec(cp.spawnSync('git', ['review', 'status'], {cwd: repo, encoding: 'utf8'}).stdout)?.[1];
    const tab = name => until(`tab ${name}`, () => page.evaluate(n => document.querySelector('.editor-group-container.active .tab.active')?.textContent.includes(n), name));

    const start = frame => frame.getByRole('button', {name: 'Start a review'});
    if (!await shown(start)) await press('panel', frame => frame.locator('.activitybar a.action-label[aria-label*="git review" i]'));
    await box('Start a review', start);
    await moveTo(900, 560);
    const film = recorder(out);
    await film.start();
    try {
        film.mark('before'); await delay(500);
        await press('Start a review', start);
        await picker('branch'); await delay(700); type('rate', 70); await delay(600); key('Return');
        await picker('origin'); await delay(900); key('Return');
        await picker('rate-limit'); await delay(1100); film.mark('layout'); key('Return');
        await until('review', () => git('branch', '--show-current') === 'review/rate-limit' && entry() === '1');
        await press('policy', button('File'), 700);
        await tab('policy.js'); await delay(500); film.mark('reading'); await delay(3300);

        await press('next', button('Next entry'));
        await until('entry 2', () => entry() === '2'); await tab('rate-limit.js'); await delay(900);
        await press('file', button('File'));
        await tab('rate-limit.js'); await delay(500); film.mark('reason'); await delay(3600);

        const limit = await inEditor(LIMIT), sign = await inEditor('attempts >');
        await moveTo(limit.right + 60, limit.y + 40, 500); film.mark('edit');
        await click(sign.right, limit.y, 600); await delay(500); type('=');
        await delay(400); key('ctrl+s'); await moveTo(limit.right + 90, limit.y + 90, 400);
        await until('saved fix', () => git('diff').includes(`+  if (${FIXED}) {`)); await delay(1100);

        key('ctrl+grave'); await until('terminal', () => page.evaluate(() => !!document.querySelector('.terminal .xterm-screen')));
        await delay(900);
        const panel = await page.evaluate(() => document.querySelector('.part.panel').getBoundingClientRect().top) * scale;
        await drag([1000, panel], [1000, 400]); await moveTo(1240, 300, 300); await delay(600);
        film.mark('run'); type('npm test'); await delay(250); key('Return');
        await delay(2600); film.mark('tests'); await delay(3000);
        const tests = cp.spawnSync('node', ['--test'], {cwd: repo, encoding: 'utf8'});
        assert.equal(tests.status, 0, tests.stdout + tests.stderr);
        key('ctrl+grave'); await delay(500);

        await press('next', button('Next entry'));
        await until('entry 3', () => entry() === '3'); await tab('login.js (Review)'); await delay(900);
        await press('file', button('File'));
        await tab('login.js'); await delay(500); film.mark('route'); await delay(1500);
        const used = await inEditor('attempts.add(email);');
        await click(used.left + 4, used.y, 600); key('Home', 'shift+End'); await delay(600);
        await press('add comment', button('Add comment'), 700);
        const text = frame => frame.locator('textarea#text');
        await box('comment form', text); await delay(500);
        await press('destination', frame => frame.locator('select#destination')); await delay(700);
        type('S'); await delay(500); key('Return'); await delay(400);
        await press('comment', text, 400); type(COMMENT, 28); await delay(500);
        film.mark('comment'); await delay(700);
        await press('save', frame => frame.locator('button#save'));
        await until('comment saved', () => page.evaluate(() => ![...document.querySelectorAll('.tab')].some(t => t.textContent.includes('Add comment'))));
        await delay(700); film.mark('commented'); await delay(2300);

        await press('finish', frame => frame.locator('.pane-header a[aria-label="Finish Review"], .title-actions a[aria-label="Finish Review"], a.action-label[aria-label="Finish Review"]'), 700);
        await picker('Finish the review'); film.mark('destination'); await delay(1100);
        await press('separate', frame => frame.locator('.quick-input-list .monaco-list-row').filter({hasText: 'A separate branch'}));
        await until('fixes', () => git('branch', '--show-current') === 'review-fixes/rate-limit');
        await until('staged', () => git('diff', '--cached', '--name-only') !== '');
        await delay(1200); film.mark('finish'); await delay(2600);
        assert.deepEqual(git('diff', '--cached', '--name-only').split('\n'), ['.review/comments.md', 'src/rate-limit.js']);
        const patch = git('diff', '--cached');
        assert.ok(patch.includes(`+  if (${FIXED}) {`) && patch.includes(COMMENT));
        assert.equal(git('diff'), '');
        assert.equal(git('rev-parse', 'origin/rate-limit'), before, 'The pull request branch stays as it was');
        fs.writeFileSync(`${out}/verification.json`, JSON.stringify({client: `VS Code extension ${version}`, branch: git('branch', '--show-current'), tests: tests.stdout, patch}, null, 2));

        // The native Source Control view shows what is left to commit.
        await press('scm', frame => frame.locator('.activitybar a.action-label[aria-label*="Source Control"]'), 700);
        await press('staged fix', frame => frame.locator('.scm-view .monaco-list-row').filter({hasText: 'rate-limit.js'}));
        await delay(1200); film.mark('result'); await delay(3200);
    } finally {
        film.still('last'); await film.stop();
    }
    await browser.close();
})().then(() => process.exit(0), error => {console.error(error); process.exit(1);});
