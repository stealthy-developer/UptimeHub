// Tests the helpers for the status page's look (src/lib/site.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { badgeMarkdown, overall, siteName, ssoProblem, textOn } = await import(new URL('../src/lib/site.ts', import.meta.url));

test('text is readable on any color', () => {
    assert.equal(textOn('#ffffff'), '#000000');
    assert.equal(textOn('#ffcc00'), '#000000');
    assert.equal(textOn('#000000'), '#ffffff');
    assert.equal(textOn('#1d4ed8'), '#ffffff');
});

test('the top of the status page', () => {
    assert.equal(overall([]), 'empty');
    assert.equal(overall(['up', 'up']), 'operational');
    assert.equal(overall(['up', 'unknown']), 'operational'); // one new service says nothing about the rest
    assert.equal(overall(['unknown']), 'unknown');
    assert.equal(overall(['up', 'degraded']), 'degraded');
    assert.equal(overall(['degraded', 'down']), 'outage');
    // An open incident is news unless the services already look bad
    for (const statuses of [[], ['up'], ['up', 'unknown'], ['unknown']]) assert.equal(overall(statuses, 1), 'incident');
    assert.equal(overall(['degraded'], 1), 'degraded');
    assert.equal(overall(['down'], 1), 'outage');
});

test('a badge for a README', () => {
    assert.equal(
        badgeMarkdown('https://status.example.com', 'all', 'status', 'Acme [test]'),
        '[![Acme test status](https://status.example.com/api/badges/all/status.svg)](https://status.example.com/)',
    );
});

test('names and problems have a fallback', () => {
    assert.equal(siteName(undefined), 'UptimeHub');
    assert.equal(siteName({ title: 'Acme' }), 'Acme');
    assert.notEqual(ssoProblem('no_account'), ssoProblem('something new'));
    assert.ok(ssoProblem('something new'));
});
