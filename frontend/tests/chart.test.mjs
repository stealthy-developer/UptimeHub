// Tests the response time chart's helpers (src/lib/chart.ts). Run with
// `npm test`; needs no dependencies, Node strips the types.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { axisTicks, formatMs, lineSegments, sparkline } = await import(new URL('../src/lib/chart.ts', import.meta.url));

test('a small line of response times', () => {
    assert.equal(sparkline([100, 200, 0], 100, 20), 'M0 10L50 0L100 20');
    assert.equal(sparkline([null, 100, null, 50, 100], 100, 20), 'M25 0h0M75 10L100 0');
    assert.equal(sparkline([], 100, 20), '');
});

test('axis steps are round and cover the highest value', () => {
    assert.deepEqual(axisTicks(130), [0, 50, 100, 150]);
    assert.deepEqual(axisTicks(1), [0, 1]);
    assert.deepEqual(axisTicks(0), [0, 1]);
    for (const max of [3, 47, 99, 640, 10_000, 28_450]) {
        const ticks = axisTicks(max);
        assert.ok(ticks.at(-1) >= max, `${max}: ${ticks}`);
        assert.ok(ticks.length <= 6, `${max}: ${ticks}`);
    }
});

test('the line breaks where there was no answer', () => {
    const point = (minute, avg_ms) => ({ start: new Date(Date.UTC(2026, 11, 22, 10, minute)).toISOString(), avg_ms, max_ms: avg_ms, checks: 1, failures: avg_ms === null ? 1 : 0 });
    const minutes = (points) => lineSegments(points, 120).map((s) => s.map((p) => new Date(p.start).getUTCMinutes()));

    assert.deepEqual(minutes([point(0, 10), point(2, 12), point(4, 11)]), [[0, 2, 4]]);
    // Every check failed at :04
    assert.deepEqual(minutes([point(0, 10), point(2, 12), point(4, null), point(6, 11)]), [[0, 2], [6]]);
    // One missing step is bridged, a longer gap is not
    assert.deepEqual(minutes([point(0, 10), point(4, 12), point(20, 11)]), [[0, 4], [20]]);
    assert.deepEqual(minutes([]), []);
});

test('response times read well', () => {
    assert.equal(formatMs(84), '84 ms');
    assert.equal(formatMs(1240), '1.2 s');
    assert.equal(formatMs(10000), '10 s');
});
