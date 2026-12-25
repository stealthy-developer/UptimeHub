// Tests what an alert channel hears about (src/lib/scope.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { test } from 'node:test';

const { hears, scopeFrom, scopeText, shortList, unheardText } = await import(new URL('../src/lib/scope.ts', import.meta.url));

const shop = { id: '1', name: 'Shop', group_name: 'Store' };
const cart = { id: '2', name: 'Cart', group_name: 'Store' };
const wiki = { id: '3', name: 'Wiki', group_name: '' };
const services = [shop, cart, wiki];
const channel = (only_groups = [], only_services = [], enabled = true) => ({ only_groups, only_services, enabled });

test('what a channel hears about', () => {
    assert.ok(services.every((s) => hears(channel(), s)));
    assert.deepEqual(services.map((s) => hears(channel(['Store']), s)), [true, true, false]);
    assert.deepEqual(services.map((s) => hears(channel([], ['3']), s)), [false, false, true]);
    assert.deepEqual(services.map((s) => hears(channel(['Store'], ['3']), s)), [true, true, true]);
    assert.ok(!hears(channel(['']), wiki));
});

test('in words', () => {
    assert.equal(scopeText(channel(), services).text, 'Hears about everything');
    assert.equal(scopeText(channel(['Store']), services).text, 'Only hears about the group Store');
    assert.equal(scopeText(channel(['Store', 'Office'], ['3']), services).text, 'Only hears about the groups Store and Office, and Wiki');
    assert.deepEqual(scopeText(channel(['Office']), services), { text: 'Only hears about the group Office, where nothing is right now', nothing: true });
    assert.deepEqual(scopeText(channel([], ['gone']), services), { text: 'Hears about nothing: its services are gone', nothing: true });
    assert.equal(shortList(['a', 'b', 'c', 'd']), 'a, b, c and d');
    assert.equal(shortList(['a', 'b', 'c', 'd', 'e']), 'a, b, c and 2 more');
});

test('an outage that nobody would hear about', () => {
    assert.equal(unheardText([], []), null);
    assert.equal(unheardText(services, [channel(['Store']), channel()]), null);
    assert.equal(unheardText(services, [channel(['Store']), channel([], ['3'])]), null);
    assert.match(unheardText(services, []), /no alert channel yet/);
    assert.match(unheardText(services, [channel([], [], false)]), /every alert channel is turned off/);
    assert.equal(unheardText(services, [channel(['Store']), channel([], [], false)]), 'No alert channel hears about Wiki. Nobody is told when it goes down.');
    assert.equal(unheardText(services, [channel([], ['3'])]), 'No alert channel hears about Shop and Cart. Nobody is told when one of them goes down.');
});

test('the form', () => {
    const form = (values) => ({ get: (name) => values[name]?.[0] ?? null, getAll: (name) => values[name] ?? [] });
    assert.deepEqual(scopeFrom(form({ scope: ['all'], only_groups: ['Store'] })), { only_groups: [], only_services: [] });
    assert.deepEqual(scopeFrom(form({ scope: ['some'], only_groups: ['Store'], only_services: ['3'] })), { only_groups: ['Store'], only_services: ['3'] });
    assert.equal(scopeFrom(form({ scope: ['some'] })), null);
});
