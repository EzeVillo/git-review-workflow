// Editorial assembly from real IDE footage. Run in the capture container.
import fs from 'node:fs';
import {execFileSync, execFile} from 'node:child_process';
import {promisify} from 'node:util';
import {renderMusic} from './music.mjs';
import {clients} from './clients.mjs';
const source = process.argv[2] || '/output';
const dest = process.argv[3] || '/media';
const clientId = process.argv[4] || 'vscode';
const client = clients[clientId];
if (!client) throw new Error(`Unknown client: ${clientId}`);
fs.mkdirSync(dest, {recursive: true});
// PowerShell 5.1's UTF-8 writer can prepend a BOM to hand-authored cut lists.
const readJson = file => JSON.parse(fs.readFileSync(file, 'utf8').replace(/^\uFEFF/, ''));
const chapters = readJson(`${source}/chapters.json`);
const at = name => {const item = chapters.find(c => c.name === name); if (!item) throw new Error(`Missing chapter ${name}`); return item.time;};
const ffmpegArgs = args => ['-y', '-loglevel', 'error', '-threads', '3', ...args];
// At most two at a time: more of them exhaust the memory of Docker Desktop.
const slots = [Promise.resolve(), Promise.resolve()];
let turn = 0;
function ffmpeg(args) {
    const slot = turn++ % slots.length;
    const job = slots[slot].then(() => promisify(execFile)('ffmpeg', ffmpegArgs(args)));
    slots[slot] = job.catch(() => {});
    return job;
}
const encode = ['-an', '-c:v', 'libx264', '-preset', 'medium', '-crf', '20', '-pix_fmt', 'yuv420p', '-r', '30', '-movflags', '+faststart'];
const font = '/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf';
const bold = '/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf';
const logo = fs.readFileSync('/src/assets/logo.svg').toString('base64');
const shot = fs.readFileSync(`${source}/reason.png`).toString('base64');

// The six scenes. `cuts.json` next to a take replaces their segments, each one
// [start, footage seconds, seconds on screen]; the seconds on screen stay.
const scenes = [
    {name: 'open', en: '14 files changed. Where do you start?', es: '14 archivos cambiados. ¿Por dónde empezás?', seconds: 5},
    {name: 'read', en: 'Follow a reading order, with a reason for each file.', es: 'Seguís un orden de lectura, con el motivo de cada archivo.', seconds: 7.5},
    {name: 'fix', en: 'Catch the bug. Fix it right there.', es: 'Encontrás el error y lo corregís ahí mismo.', seconds: 4.5},
    {name: 'test', en: 'Run the tests. All green.', es: 'Corrés los tests. Todo en verde.', seconds: 4.5},
    {name: 'comment', en: 'Leave a comment for the author.', es: 'Le dejás un comentario al autor.', seconds: 6},
    {name: 'finish', en: 'Take your changes to a separate branch.', es: 'Te llevás tus cambios a una rama aparte.', seconds: 6},
];
const INTRO = 3.5, OUTRO = 3, TOTAL = 40;
// Cuts remove waiting, never substitute fabricated output.
const cuts = fs.existsSync(`${source}/cuts.json`) ? readJson(`${source}/cuts.json`) : {
    open: [[at('before') + .3, at('layout') - at('before') + .5, 5]],
    read: [[at('reading') - .6, 3, 3], [at('reason') - 2.3, 4.5, 4.5]],
    fix: [[at('edit'), 4.5, 4.5]],
    test: [[at('run'), 2.6, 1.8], [at('tests') - .4, 2.7, 2.7]],
    comment: [[at('comment') - 7.6, 9.6, 6]],
    finish: [[at('destination') - .9, 2.6, 2.3], [at('finish') - .7, 1.6, 1.6], [at('result') - .4, 2.1, 2.1]],
};
for (const {name, seconds} of scenes) {
    const total = cuts[name].reduce((sum, cut) => sum + cut[2], 0);
    if (Math.abs(total - seconds) > .01) throw new Error(`Scene ${name} lasts ${total}, expected ${seconds}`);
}

function card(ending) {
    const html = `<!doctype html><meta charset="utf-8"><style>
    *{box-sizing:border-box}body{margin:0;width:1920px;height:1080px;overflow:hidden;background:#0B0E14;color:#DCE2ED;font-family:'DejaVu Sans',sans-serif}
    .rail{position:absolute;left:92px;top:74px;font-size:24px;letter-spacing:5px;color:#7A8699}h1{position:absolute;left:92px;top:190px;margin:0;font-size:${ending ? 100 : 76}px;line-height:1.14;letter-spacing:-4px;font-weight:700}em{font-style:normal;color:#4CC46B}.sub{position:absolute;left:96px;top:640px;font-size:30px;line-height:1.6;color:#AAB6C9}.shot{position:absolute;left:850px;top:150px;width:1390px;border:1px solid #354154;border-radius:12px;box-shadow:0 30px 90px #0008}.right{left:auto;right:-1px;width:1070px;height:780px;object-fit:cover;object-position:right top;border-radius:12px 0 0 12px}.logo{position:absolute;left:96px;bottom:75px;width:84px;height:84px}.brand{position:absolute;left:204px;bottom:96px;font-family:'DejaVu Sans Mono';font-size:32px}.line{position:absolute;left:96px;top:135px;width:85px;height:5px;background:#4CC46B}.cta{position:absolute;left:100px;top:535px;background:#4CC46B;color:#0B0E14;padding:23px 34px;font-size:30px;border-radius:6px}.url{position:absolute;left:102px;top:660px;font-size:24px;color:#AAB6C9}.mark{position:absolute;right:210px;top:310px;width:360px;height:360px;opacity:.95}
    </style><div class="rail">GIT REVIEW  /  ${client.name.toUpperCase()}</div><div class="line"></div>
    ${ending ? `<h1>Review it in the IDE<br>you already use.</h1><div class="cta">${client.cta}</div><div class="url">git-review.ezevillo.com</div><img class="mark" src="data:image/svg+xml;base64,${logo}">` : `<img class="shot${client.panel === 'right' ? ' right' : ''}" src="data:image/png;base64,${shot}"><h1>AI wrote the code.<br><em>Review it with a<br>reading order.</em></h1><div class="sub">Follow the why. Fix the code.<br>Keep your changes.</div>`}
    <img class="logo" src="data:image/svg+xml;base64,${logo}"><div class="brand">git review</div>`;
    const base = `${source}/${ending ? 'end' : 'poster'}-en`;
    fs.writeFileSync(`${base}.html`, html);
    execFileSync('chromium', ['--headless', '--no-sandbox', '--disable-gpu', '--hide-scrollbars', '--window-size=1920,1080', '--force-device-scale-factor=1', `--screenshot=${base}.png`, `file://${base}.html`], {stdio: 'ignore'});
    return `${base}.png`;
}

const segments = name => cuts[name].map(([start, length, seconds]) => ({input: ['-ss', String(start), '-t', String(length), '-i', `${source}/raw.mp4`], pace: seconds / length, seconds}));
const joined = (list, tail) => list.map(({pace, seconds}, i) => `[${i}:v]setpts=${pace}*(PTS-STARTPTS),fps=30,trim=duration=${seconds}[s${i}]`).join(';') + ';' + list.map((_, i) => `[s${i}]`).join('') + `concat=n=${list.length}:v=1,${tail}`;
async function scene(name, lang = 'en') {
    const {seconds, [lang]: caption} = scenes.find(s => s.name === name);
    const list = segments(name), textfile = `${source}/caption-${name}-${lang}.txt`, file = `${source}/scene-${name}-${lang}.mp4`;
    fs.writeFileSync(textfile, caption);
    // A frame of up to 1600x900 sits under the caption, at its recorded size.
    const frame = `pad=1920:1080:(ow-iw)/2:130:color=0x0B0E14,drawbox=x=160:y=112:w=72:h=4:color=0x4CC46B:t=fill,drawtext=fontfile=${bold}:textfile=${textfile}:fontsize=44:fontcolor=0xDCE2ED:x=160:y=42,drawtext=fontfile=${font}:text='git review / ${client.name}':fontsize=18:fontcolor=0x7A8699:x=160:y=1045`;
    await ffmpeg([...list.flatMap(s => s.input), '-filter_complex', joined(list, `${frame},fade=t=in:st=0:d=0.18[v]`), '-map', '[v]', '-t', String(seconds), ...encode, file]);
    return file;
}
async function still(name, image, seconds) {
    const file = `${source}/${name}-en.mp4`;
    await ffmpeg(['-loop', '1', '-i', image, '-t', String(seconds), '-vf', 'fade=t=in:st=0:d=0.25', ...encode, file]);
    return file;
}
const concat = (name, files) => {const list = `${source}/${name}.txt`; fs.writeFileSync(list, files.map(f => `file '${f}'`).join('\n')); return ['-f', 'concat', '-safe', '0', '-i', list];};
async function gif(name, input, duration, from = 0) {
    await ffmpeg([...(from ? ['-ss', String(from)] : []), ...input, '-t', String(duration), '-filter_complex', `fps=10,scale=960:-1:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=3:diff_mode=rectangle`, '-loop', '0', `${dest}/${clientId}-${name}.gif`]);
}

const poster = card(false), end = card(true);
fs.copyFileSync(poster, `${dest}/${clientId}-poster-en.png`);
const music = renderMusic(`${source}/soundtrack.wav`);
const [intro, outro, ...middle] = await Promise.all([still('intro', poster, INTRO), still('outro', end, OUTRO), ...scenes.map(s => scene(s.name))]);
// Without cards or the comment: what the portfolio embeds, in both languages. Its music is
// the film's, cut on the beat where the short skips a scene, with the same final chord.
const SHORT = ['open', 'read', 'fix', 'test', 'finish'];
const shortMusic = '[1]asplit=3[x][y][z];[x]atrim=3.5:25.02,asetpts=N/SR/TB[a];[y]atrim=31:35.02,asetpts=N/SR/TB[b];[z]atrim=37:39,asetpts=N/SR/TB[c];'
    + '[a][b]acrossfade=d=0.02[ab];[ab][c]acrossfade=d=0.02,afade=t=in:d=0.1,loudnorm=I=-18:TP=-1.5:LRA=9,afade=t=out:st=26:d=1.5,apad,atrim=0:27.5[music]';
const short = (lang, files) => ffmpeg([...concat(`concat-short-${lang}`, files), '-i', music, '-filter_complex', shortMusic, '-map', '0:v:0', '-map', '[music]',
    '-c:v', 'copy', '-c:a', 'aac', '-b:a', '160k', '-ar', '48000', '-movflags', '+faststart', `${source}/${clientId}-short-${lang}.mp4`]);
const clip = name => middle[scenes.findIndex(s => s.name === name)];
await Promise.all([
    ffmpeg([...concat('concat-film', [intro, ...middle, outro]), '-i', music, '-map', '0:v:0', '-map', '1:a:0', '-c:v', 'copy', '-c:a', 'aac', '-b:a', '192k', '-ar', '48000',
        '-af', `loudnorm=I=-18:TP=-1.5:LRA=9,afade=t=out:st=${TOTAL - 1.8}:d=1.8`, '-t', String(TOTAL), '-movflags', '+faststart', `${dest}/${clientId}-demo-en.mp4`]),
    gif('reading-order', ['-i', clip('read')], 7.5),
    gif('edit-and-test', concat('concat-edit', [clip('fix'), clip('test')]), 9),
    gif('finish-review', ['-i', clip('finish')], 6),
    // The root README shows a single one: from the file that matters to the green tests.
    ...(clientId === 'vscode' ? [short('en', SHORT.map(clip)), Promise.all(SHORT.map(name => scene(name, 'es'))).then(files => short('es', files)), gif('overview', concat('concat-overview', [clip('read'), clip('fix'), clip('test')]), 13.5, 3)] : []),
]);
console.log(`Rendered the film, the poster and the GIFs for ${client.name}`);
