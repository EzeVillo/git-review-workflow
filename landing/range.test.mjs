import test from 'node:test';
import assert from 'node:assert/strict';
import { withRange } from './range.mjs';

const ask = (headers = {}, method = 'GET') => withRange(
    new Request('https://git-review.ezevillo.com/media/video.mp4', { method, headers }),
    new Response(method === 'HEAD' ? null : '0123456789', { headers: { 'Content-Type': 'video/mp4', 'Content-Length': '10', ETag: '"a"' } }),
);

for (const [range, body, contentRange] of [
    ['bytes=0-', '0123456789', 'bytes 0-9/10'],
    ['bytes=4-', '456789', 'bytes 4-9/10'],
    ['bytes=2-5', '2345', 'bytes 2-5/10'],
    ['bytes=8-99', '89', 'bytes 8-9/10'],
    ['bytes=-3', '789', 'bytes 7-9/10'],
]) {
    test(`${range} returns that part`, async () => {
        const response = await ask({ Range: range });
        assert.equal(response.status, 206);
        assert.equal(response.headers.get('Content-Range'), contentRange);
        assert.equal(response.headers.get('Content-Length'), String(body.length));
        assert.equal(response.headers.get('Content-Type'), 'video/mp4');
        assert.equal(await response.text(), body);
    });
}
test('a part outside the file is a 416', async () => {
    for (const range of ['bytes=10-', 'bytes=-0']) {
        const response = await ask({ Range: range });
        assert.equal(response.status, 416);
        assert.equal(response.headers.get('Content-Range'), 'bytes */10');
    }
});
test('no Range, an unreadable one or another version returns the whole file', async () => {
    for (const headers of [{}, { Range: 'bytes=-' }, { Range: 'bytes=0-1,3-4' }, { Range: 'bytes=4-', 'If-Range': '"b"' }]) {
        const response = await ask(headers);
        assert.equal(response.status, 200);
        assert.equal(response.headers.get('Accept-Ranges'), 'bytes');
        assert.equal(await response.text(), '0123456789');
    }
    assert.equal((await ask({ Range: 'bytes=4-', 'If-Range': '"a"' })).status, 206);
    assert.equal((await ask({ Range: 'bytes=4-' }, 'HEAD')).status, 200);
});
test('a response other than 200 goes through untouched', async () => {
    const response = new Response(null, { status: 304 });
    assert.equal(await withRange(new Request('https://git-review.ezevillo.com/media/a.mp4'), response), response);
});
