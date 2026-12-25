// Tests the helpers for services with several places (src/lib/places.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { agentCommand, listText, placeName, placesText } = await import(new URL('../src/lib/places.ts', import.meta.url));

const place = (name, up) => ({ name, built_in: name === 'Built-in', check: up === undefined ? null : { is_up: up } });

test('names of places', () => {
    assert.equal(placeName(place('Built-in')), 'This server');
    assert.equal(placeName(place('eu')), 'eu');
    assert.equal(listText(['eu']), 'eu');
    assert.equal(listText(['eu', 'us', 'asia']), 'eu, us and asia');
});

test('what they see together', () => {
    assert.equal(placesText([]), null);
    assert.equal(placesText([place('eu', true)]), null);
    assert.deepEqual(placesText([place('eu', true), place('us', true)]), { text: 'It can be reached from all of them.', failing: false });
    assert.equal(placesText([place('eu', true), place('us')]).text, 'It can be reached from all that report.');
    assert.equal(placesText([place('eu'), place('us')]).text, 'None of the places reports right now.');
    assert.equal(placesText([place('eu', false), place('us', false), place('asia')]).text, 'It can’t be reached from any of them.');
    const some = placesText([place('Built-in', false), place('us', true), place('eu', true)]);
    assert.ok(some.failing && some.text.startsWith('It can’t be reached from this server. '));
});

test('the command for another place', () => {
    const command = agentCommand('https://status.example.com', 'abc123');
    assert.match(command, /-e MASTER_URL=https:\/\/status\.example\.com -e ENROLLMENT_TOKEN=abc123 /);
    assert.match(command, /uptimehub-agent:latest$/);
});
