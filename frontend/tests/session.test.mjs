// Tests the helpers for signing in and for agents (src/lib/session.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { clockText, isOlder, loginUrl, nextPage } = await import(new URL('../src/lib/session.ts', import.meta.url));

test('signing in leads back to the page', () => {
    assert.equal(loginUrl('/admin'), '/admin/login');
    for (const [path, search] of [['/admin/services/detail', '?id=3f0c-1&x=a%20b'], ['/admin/users', '']]) {
        const url = loginUrl(path, search);
        assert.equal(nextPage(url.slice(url.indexOf('?'))), path + search);
    }
});

test('and never to another site', () => {
    for (const next of ['', 'https://evil.example', '//evil.example', '/\\evil.example', '/admin/login', '/admin/login?next=/admin',
        '/administrator', '/', 'javascript:alert(1)', '/admin?x=<script>', '/admin/..%2f..', '/admin/\n']) {
        assert.equal(nextPage(`?next=${encodeURIComponent(next)}`), '/admin', next);
    }
});

test('agents older than the server', () => {
    assert.equal(isOlder('v0.7.0', 'v0.8.0'), true);
    assert.equal(isOlder('0.7.9', '1.0.0'), true);
    assert.equal(isOlder('v0.10.0', 'v0.9.1'), false);
    assert.equal(isOlder('v0.8.0', 'v0.8.0'), false);
    assert.equal(isOlder('v0.9.0', 'v0.8.0'), false);
    assert.equal(isOlder('dev', 'v0.8.0'), false);
    assert.equal(isOlder(undefined, 'v0.8.0'), false);
});

test('an agent with a wrong clock', () => {
    assert.equal(clockText(undefined), null);
    assert.match(clockText(-90), /2 minutes behind/);
    assert.match(clockText(7200), /2 hours ahead/);
});
