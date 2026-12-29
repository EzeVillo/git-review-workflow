// Xvfb helpers shared by the captures: real pointer and keyboard, one recorder.
const fs = require('node:fs');
const cp = require('node:child_process');
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
const xdo = (...args) => cp.execFileSync('xdotool', args.map(String), {encoding: 'utf8'}).trim();
const SIZE = '1600x900';

let at = {x: 1100, y: 640};
/** Moves the pointer like a hand does: quick start, soft landing. */
async function moveTo(x, y, ms = 550) {
    const from = at, steps = Math.max(2, Math.round(ms / 16));
    for (let i = 1; i <= steps; i++) {
        const t = 1 - Math.pow(1 - i / steps, 3);
        xdo('mousemove', Math.round(from.x + (x - from.x) * t), Math.round(from.y + (y - from.y) * t));
        await delay(12);
    }
    at = {x, y};
}
async function click(x, y, ms) {
    await moveTo(x, y, ms);
    await delay(180);
    xdo('click', 1);
}
async function drag(from, to) {
    await moveTo(...from);
    xdo('mousedown', 1); await moveTo(...to, 300); xdo('mouseup', 1);
}
const type = (text, pause = 45) => xdo('type', '--delay', pause, text);
const key = (...names) => xdo('key', '--delay', 60, ...names);

function recorder(out) {
    const chapters = [];
    let process_, started;
    const still = name => cp.execFileSync('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'x11grab', '-video_size', SIZE, '-i', process.env.DISPLAY, '-frames:v', '1', `${out}/${name}.png`]);
    return {
        still,
        async start() {
            process_ = cp.spawn('ffmpeg', ['-y', '-loglevel', 'error', '-f', 'x11grab', '-framerate', '30', '-video_size', SIZE, '-i', process.env.DISPLAY, '-c:v', 'libx264', '-preset', 'ultrafast', '-crf', '16', '-pix_fmt', 'yuv420p', `${out}/raw.mp4`], {stdio: ['pipe', 'ignore', 'inherit']});
            started = Date.now();
            await delay(800);
        },
        mark(name) {
            chapters.push({name, time: (Date.now() - started) / 1000});
            fs.writeFileSync(`${out}/chapters.json`, JSON.stringify(chapters, null, 2));
            still(name);
            console.log(`CAPTURE ${name} ${chapters.at(-1).time.toFixed(1)}s`);
        },
        async stop() {
            process_.stdin.write('q');
            await new Promise(resolve => process_.on('exit', resolve));
        },
    };
}
module.exports = {delay, xdo, moveTo, click, drag, type, key, recorder};
