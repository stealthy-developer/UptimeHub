// Tests the helpers for incidents (src/lib/outages.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { byOutage, certificateText, changeBefore, domainText, secondsRange } = await import(new URL('../src/lib/outages.ts', import.meta.url));

test('incidents of one outage are together', () => {
    const got = byOutage([
        { id: 'a', outage_id: '1' },
        { id: 'b', outage_id: null }, // opened by hand
        { id: 'c', outage_id: '1' },
        { id: 'd' },
    ]).map((o) => o.incidents.map((i) => i.id).join(''));
    assert.deepEqual(got, ['ac', 'b', 'd']);
});

test('a change says how long before the outage it was', () => {
    const start = '2026-12-22T10:00:00Z';
    const change = (happened_at, times = 1) => ({ summary: 'Restarted', times, happened_at });
    assert.equal(changeBefore(change('2026-12-22T09:56:00Z', 3), start), 'Restarted (3 times), 4 min before');
    assert.equal(changeBefore(change('2026-12-22T10:01:00Z'), start), 'Restarted, at the same time');
});

test('certificates warn in time', () => {
    const now = Date.parse('2026-12-22T10:00:00Z');
    assert.deepEqual(certificateText('2027-03-01T10:00:00Z', now), { text: 'Certificate runs out in 69 days', soon: false });
    assert.deepEqual(certificateText('2026-12-23T12:00:00Z', now), { text: 'Certificate runs out in 1 day', soon: true });
    assert.deepEqual(certificateText('2026-12-22T12:00:00Z', now), { text: 'Certificate runs out in less than a day', soon: true });
    assert.deepEqual(certificateText('2026-12-22T09:00:00Z', now), { text: 'Certificate has run out', soon: true });
});

test('when a domain runs out', () => {
    const now = Date.parse('2026-12-22T10:00:00Z');
    assert.deepEqual(domainText('example.com', '2027-12-22T10:00:00Z', now), { text: 'Domain example.com runs out in 365 days', soon: false });
    assert.deepEqual(domainText('example.com', '2027-01-10T10:00:00Z', now), { text: 'Domain example.com runs out in 19 days', soon: true });
    assert.deepEqual(domainText('example.com', '2026-12-21T10:00:00Z', now), { text: 'Domain example.com has run out', soon: true });
});

test('ranges read well', () => {
    assert.equal(secondsRange(20, 50), '20 to 50 s');
    assert.equal(secondsRange(20, 320), '0.3 to 5.3 min');
});
