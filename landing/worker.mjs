import {withRange} from './range.mjs';

// Gets the videos only (`run_worker_first` in wrangler.jsonc). Cloudflare serves
// everything else straight from docs/.
export default {
    async fetch(request, env) {
        return withRange(request, await env.ASSETS.fetch(request));
    },
};
