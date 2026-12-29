// Disposable login service and the pull request that adds rate limiting to it.
// VS Code and JetBrains record the same repository. The reviewer works on a
// clone, so the review starts from the remote like it does in a real project.
const fs = require('node:fs');
const cp = require('node:child_process');
const path = require('node:path');

const base = {
    'package.json': `{
  "name": "login-service",
  "version": "1.4.0",
  "type": "module",
  "scripts": { "test": "node --test" }
}
`,
    'README.md': '# Login service\n\nSigns people in.\n',
    'docs/api.md': `# Login API

## POST /login

| Status | When                   |
| ------ | ---------------------- |
| 200    | The password is right  |
| 401    | The password is wrong  |
`,
    'src/config.js': `export const config = {
  port: Number(process.env.PORT ?? 3000),
};
`,
    'src/errors.js': `export class InvalidCredentials extends Error {
  status = 401;
}
`,
    'src/routes/login.js': `import { InvalidCredentials } from '../errors.js';

export async function login({ email, password }, { users }) {
  const user = await users.verify(email, password);
  if (!user) throw new InvalidCredentials();

  return { userId: user.id };
}
`,
    'test/login.test.js': `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { login } from '../src/routes/login.js';

const users = { verify: async (_, password) => password === 'right' ? { id: 7 } : null };

test('signs in with the right password', async () => {
  const session = await login({ email: 'a@example.com', password: 'right' }, { users });
  assert.equal(session.userId, 7);
});
`,
};

const pullRequest = {
    '.env.example': 'PORT=3000\nLOGIN_WINDOW_SECONDS=60\n',
    'docs/api.md': base['docs/api.md'] + '| 429    | Too many attempts      |\n',
    'docs/runbook.md': `# Login runbook

A spike in \`login_blocked\` means that somebody is guessing passwords.
`,
    'package.json': base['package.json'].replace('1.4.0', '1.5.0'),
    'src/config.js': `export const config = {
  port: Number(process.env.PORT ?? 3000),
  loginWindowSeconds: Number(process.env.LOGIN_WINDOW_SECONDS ?? 60),
};
`,
    'src/errors.js': base['src/errors.js'] + `
export class TooManyAttempts extends Error {
  status = 429;

  constructor(retryAfter) {
    super('Too many attempts');
    this.retryAfter = retryAfter;
  }
}
`,
    'src/metrics.js': `const counters = new Map();

export function count(name) {
  counters.set(name, (counters.get(name) ?? 0) + 1);
}
`,
    'src/policy.js': `import { config } from './config.js';

// Five attempts per window. The sixth has to wait.
export const MAX_ATTEMPTS = 5;
export const WINDOW_SECONDS = config.loginWindowSeconds;
`,
    'src/rate-limit.js': `import { MAX_ATTEMPTS, WINDOW_SECONDS } from './policy.js';

// \`attempts\` are the ones already used in this window.
export function checkRateLimit(attempts) {
  if (attempts > MAX_ATTEMPTS) {
    return { allowed: false, retryAfter: WINDOW_SECONDS };
  }

  return { allowed: true, retryAfter: 0 };
}
`,
    'src/routes/login.js': `import { InvalidCredentials, TooManyAttempts } from '../errors.js';
import { count } from '../metrics.js';
import { checkRateLimit } from '../rate-limit.js';

export async function login({ email, password }, { users, attempts }) {
  const limit = checkRateLimit(attempts.used(email));
  if (!limit.allowed) {
    count('login_blocked');
    throw new TooManyAttempts(limit.retryAfter);
  }

  attempts.add(email);
  const user = await users.verify(email, password);
  if (!user) throw new InvalidCredentials();

  return { userId: user.id };
}
`,
    'src/store.js': `import { WINDOW_SECONDS } from './policy.js';

export function createAttempts(now = Date.now) {
  const seen = new Map();
  const recent = (email) =>
    (seen.get(email) ?? []).filter((at) => now() - at < WINDOW_SECONDS * 1000);

  return {
    used: (email) => recent(email).length,
    add: (email) => seen.set(email, [...recent(email), now()]),
  };
}
`,
    'test/login.test.js': `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { login } from '../src/routes/login.js';
import { createAttempts } from '../src/store.js';

const users = { verify: async (_, password) => password === 'right' ? { id: 7 } : null };
const attempt = (password, attempts) =>
  login({ email: 'a@example.com', password }, { users, attempts });

test('signs in with the right password', async () => {
  assert.equal((await attempt('right', createAttempts())).userId, 7);
});

test('blocks the sixth attempt', async () => {
  const attempts = createAttempts();
  for (let i = 0; i < 5; i++) await assert.rejects(attempt('wrong', attempts), { status: 401 });
  await assert.rejects(attempt('right', attempts), { status: 429 });
});
`,
    'test/rate-limit.test.js': `import { test } from 'node:test';
import assert from 'node:assert/strict';
import { checkRateLimit } from '../src/rate-limit.js';

test('allows the fifth attempt', () => {
  assert.equal(checkRateLimit(4).allowed, true);
});

test('blocks once five are used', () => {
  assert.equal(checkRateLimit(5).allowed, false);
});

test('says when to retry', () => {
  assert.equal(checkRateLimit(6).retryAfter, 60);
});
`,
};

// The author's order: the rule, the two files that carry the risk, the rest.
const order = [
    ['src/policy.js', false, 'Start here: five attempts per minute. Everything else has to match this rule.'],
    ['src/rate-limit.js', true, 'Check the boundary. With five attempts already used, the next one must be blocked.'],
    ['src/routes/login.js', true, 'The limit runs before the password check, so a blocked login never reaches the user store.'],
    ['src/store.js', false, 'Counts the attempts of each email and forgets the ones outside the window.'],
    ['src/errors.js', false, 'The 429 that the route throws, with the seconds left to retry.'],
    ['src/config.js', false, 'The window can be changed without a deploy.'],
    ['src/metrics.js', false, 'One counter, to notice an attack.'],
    ['test/rate-limit.test.js', false, 'Both sides of the boundary. Run these before you finish.'],
    ['test/login.test.js', false, 'The same rule through the route: the sixth attempt gets a 429.'],
    ['docs/api.md', false, 'Documents the new status.'],
    ['docs/runbook.md', false, 'What to look at when logins get blocked.'],
    ['.env.example', false, 'The new variable, with its default.'],
    ['package.json', false, 'Version only.'],
];

const LIMIT = 'attempts > MAX_ATTEMPTS';
const FIXED = 'attempts >= MAX_ATTEMPTS';

/** Creates `<root>/origin.git` and the reviewer's clone; returns the clone. */
function createFixture(root, out) {
    const author = path.join(root, 'author'), origin = path.join(root, 'origin.git'), repo = path.join(root, 'login-service');
    fs.mkdirSync(author, {recursive: true});
    const run = (cwd, ...args) => cp.execFileSync('git', args, {cwd, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe']});
    const write = files => {
        for (const [name, content] of Object.entries(files)) {
            fs.mkdirSync(path.dirname(path.join(author, name)), {recursive: true});
            fs.writeFileSync(path.join(author, name), content);
        }
    };
    run(author, 'init', '-b', 'main');
    run(author, 'config', 'user.name', 'Demo Author'); run(author, 'config', 'user.email', 'author@example.com');
    write(base); run(author, 'add', '.'); run(author, 'commit', '-m', 'Sign people in');
    run(author, 'switch', '-c', 'rate-limit');
    write(pullRequest); run(author, 'add', '.'); run(author, 'commit', '-m', 'Limit login attempts');
    write({'.review/walkthrough.md': '# Walkthrough\n\n## Heads-up\nFive attempts, then a one-minute wait. The limiter and the login route carry the risk.\n\n'
        + order.map(([file, key, why], i) => `## ${i + 1}. ${file}\n${key ? '> key\n' : ''}${why}\n`).join('\n')});
    run(author, 'add', '.review'); run(author, 'commit', '-m', 'Explain the reading order');
    run(root, 'clone', '--bare', author, origin);
    run(root, '--git-dir', origin, 'symbolic-ref', 'HEAD', 'refs/heads/main');
    run(root, 'clone', origin, repo);
    run(repo, 'config', 'user.name', 'Demo Reviewer'); run(repo, 'config', 'user.email', 'reviewer@example.com');
    run(repo, 'config', 'reviewworkflow.base', 'main');
    // The film needs a bug that the tests catch and that one character fixes.
    const before = cp.spawnSync('node', ['--test'], {cwd: author, encoding: 'utf8'});
    if (before.status !== 1 || !/blocks once five are used/.test(before.stdout) || !/# fail 2|ℹ fail 2/.test(before.stdout)) throw new Error(`The demo must begin with two failing tests\n${before.stdout}`);
    fs.writeFileSync(path.join(out, 'before-tests.txt'), before.stdout);
    return repo;
}

module.exports = {createFixture, LIMIT, FIXED, entries: order.length, files: Object.keys(pullRequest).length + 1};
