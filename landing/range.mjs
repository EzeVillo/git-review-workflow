// Cloudflare static assets ignore `Range` and always answer with the whole file.
// A browser cannot seek a video without 206 responses, so the part is cut here.
export async function withRange(request, response) {
    if (response.status !== 200) return response;
    const headers = new Headers(response.headers);
    headers.set('Accept-Ranges', 'bytes');
    const whole = () => new Response(response.body, {status: 200, headers});

    const range = request.headers.get('Range')?.match(/^bytes=(\d*)-(\d*)$/);
    if (request.method !== 'GET' || !range || (!range[1] && !range[2])) return whole();
    // The file changed since the browser got its first part: start over.
    const ifRange = request.headers.get('If-Range');
    if (ifRange && ifRange !== headers.get('ETag')) return whole();

    const body = await response.arrayBuffer();
    const size = body.byteLength;
    const start = range[1] ? Number(range[1]) : Math.max(0, size - Number(range[2]));
    const end = range[1] && range[2] ? Math.min(Number(range[2]), size - 1) : size - 1;
    if (start > end) {
        headers.delete('Content-Length');
        headers.set('Content-Range', `bytes */${size}`);
        return new Response(null, {status: 416, headers});
    }
    headers.set('Content-Range', `bytes ${start}-${end}/${size}`);
    headers.set('Content-Length', String(end - start + 1));
    return new Response(body.slice(start, end + 1), {status: 206, headers});
}
