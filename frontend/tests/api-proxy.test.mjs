// Tests the /api proxy (src/app/api/[...path]/route.ts) against a fake
// master. Run with `npm test`; needs no dependencies, Node strips the types.

import assert from 'node:assert/strict';
import { once } from 'node:events';
import { createServer } from 'node:http';
import { after, before, test } from 'node:test';

const { GET, POST } = await import(new URL('../src/app/api/%5B...path%5D/route.ts', import.meta.url));

let master;
let seen;

before(async () => {
    // Like the real master: refuses a foreign Origin, and answers in JSON
    master = createServer(async (req, res) => {
        let body = '';
        for await (const chunk of req) body += chunk;
        seen = { method: req.method, url: req.url, headers: req.headers, body };
        res.writeHead(req.headers.origin ? 403 : 200, { 'Content-Type': 'application/json' });
        res.end('{"token":"t"}');
    });
    master.listen(0, '127.0.0.1');
    await once(master, 'listening');
    process.env.API_URL = `http://127.0.0.1:${master.address().port}`;
});

after(() => {
    master.close();
    master.closeAllConnections();
});

// call runs a proxy handler the way Next.js would
function call(handler, url, init) {
    const request = new Request(url, init);
    request.nextUrl = new URL(url);
    const path = request.nextUrl.pathname.replace(/^\/api\//, '').split('/');
    return handler(request, { params: Promise.resolve({ path }) });
}

test('signing in works at an address the master does not know', async () => {
    const res = await call(POST, 'http://192.168.1.20:3000/api/admin/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Origin: 'http://192.168.1.20:3000', Authorization: 'Bearer x' },
        body: '{"email":"a@example.com"}',
    });
    assert.equal(res.status, 200);
    assert.deepEqual(await res.json(), { token: 't' });
    assert.equal(seen.headers.origin, undefined);
    assert.equal(seen.headers.authorization, 'Bearer x');
    assert.equal(seen.url, '/api/admin/login');
    assert.equal(seen.body, '{"email":"a@example.com"}');
});

test('query strings are forwarded', async () => {
    await call(GET, 'http://status.example.com/api/status?group=shop');
    assert.equal(seen.method, 'GET');
    assert.equal(seen.url, '/api/status?group=shop');
});

test('paths that try to leave /api are refused', async () => {
    const res = await GET(Object.assign(new Request('http://x/api/a'), { nextUrl: new URL('http://x/api/a') }), {
        params: Promise.resolve({ path: ['..', 'metrics'] }),
    });
    assert.equal(res.status, 400);
});

test('an unreachable master gives a 502 with a message', async () => {
    const previous = process.env.API_URL;
    process.env.API_URL = 'http://127.0.0.1:1';
    try {
        const res = await call(GET, 'http://x/api/status');
        assert.equal(res.status, 502);
        assert.match((await res.json()).error, /unavailable/);
    } finally {
        process.env.API_URL = previous;
    }
});
