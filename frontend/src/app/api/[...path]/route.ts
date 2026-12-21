// Forwards /api/* requests from the browser to the UptimeHub master.
//
// The master's address is read from API_URL when the server runs, not when
// the image is built, so one published frontend image works with any master.
// The browser only ever talks to the frontend's own origin.

import type { NextRequest } from 'next/server';

export const dynamic = 'force-dynamic';
export const runtime = 'nodejs';

// Headers that describe a single connection and must not be forwarded.
// content-length and content-encoding are dropped because fetch() may
// decompress the body, so the original values would no longer match.
// origin is dropped because this request comes from the server: with the
// browser's Origin the master would refuse every address that isn't listed in
// CORS_ORIGINS, such as this server's IP address.
const SKIP_HEADERS = new Set([
    'connection',
    'keep-alive',
    'proxy-authenticate',
    'proxy-authorization',
    'te',
    'trailer',
    'transfer-encoding',
    'upgrade',
    'host',
    'origin',
    'content-length',
    'content-encoding',
]);

function masterURL(): string {
    return (process.env.API_URL || 'http://localhost:8080').replace(/\/+$/, '');
}

function copyHeaders(from: Headers): Headers {
    const out = new Headers();
    from.forEach((value, key) => {
        if (!SKIP_HEADERS.has(key.toLowerCase())) {
            out.set(key, value);
        }
    });
    return out;
}

async function proxy(req: NextRequest, ctx: { params: Promise<{ path: string[] }> }) {
    const { path } = await ctx.params;

    // Only forward plain path segments, so requests can't escape /api
    if (path.some((segment) => segment === '' || segment === '.' || segment === '..')) {
        return Response.json({ error: 'Invalid path' }, { status: 400 });
    }

    const target = `${masterURL()}/api/${path.map(encodeURIComponent).join('/')}${req.nextUrl.search}`;

    const init: RequestInit = {
        method: req.method,
        headers: copyHeaders(req.headers),
        redirect: 'manual',
        cache: 'no-store',
    };
    if (req.method !== 'GET' && req.method !== 'HEAD') {
        init.body = await req.arrayBuffer();
    }

    try {
        const res = await fetch(target, init);
        return new Response(res.body, { status: res.status, headers: copyHeaders(res.headers) });
    } catch {
        return Response.json({ error: 'UptimeHub API is unavailable' }, { status: 502 });
    }
}

export { proxy as GET, proxy as POST, proxy as PUT, proxy as PATCH, proxy as DELETE };
