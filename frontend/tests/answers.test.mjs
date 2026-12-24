import test from 'node:test';
import assert from 'node:assert/strict';
import { headersFrom, repeatText } from '../src/lib/answers.ts';

test('rows become headers', () => {
    assert.deepEqual(headersFrom(['Authorization ', '', 'Accept'], ['Bearer x', '', 'text/html']).headers, { Authorization: 'Bearer x', Accept: 'text/html' });
    assert.deepEqual(headersFrom([], []).headers, {});
});

test('a stored value that was left empty is kept, a new one is asked for', () => {
    assert.deepEqual(headersFrom(['X-Key', 'X-New'], ['', 'n'], ['X-Key']), { headers: { 'X-Key': null, 'X-New': 'n' } });
    assert.match(headersFrom(['X-Other'], [''], ['X-Key']).missing, /X-Other/);
    assert.match(headersFrom([''], ['secret']).missing, /no name/);
    assert.doesNotMatch(headersFrom([''], ['secret']).missing, /secret/);
});

test('how often maintenance comes back', () => {
    assert.equal(repeatText('weekly'), 'every week');
    assert.equal(repeatText(''), '');
    assert.equal(repeatText(undefined), '');
});
