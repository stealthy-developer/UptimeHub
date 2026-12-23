import test from 'node:test';
import assert from 'node:assert/strict';
import { crontabLine, lateText, spanText, toSpan } from '../src/lib/jobs.ts';

test('seconds become a number and a unit, and stay the same', () => {
    for (const seconds of [60, 300, 5400, 3600, 21600, 86400, 604800]) {
        const { amount, unit } = toSpan(seconds);
        assert.equal(amount * unit, seconds);
    }
    assert.deepEqual(toSpan(86400), { amount: 1, unit: 86400 });
    assert.deepEqual(toSpan(5400), { amount: 90, unit: 60 });
});

test('how often a job runs, in words', () => {
    assert.equal(spanText(86400), 'day');
    assert.equal(spanText(21600), '6 hours');
    assert.equal(spanText(5400), '90 minutes');
    assert.equal(lateText(3600), '1 hour');
    assert.equal(lateText(7200), '2 hours');
});

test('the crontab line reports the exit code', () => {
    assert.match(crontabLine('https://status.example.com/ping/abc'), /; curl .* https:\/\/status\.example\.com\/ping\/abc\/\$\?$/);
});
