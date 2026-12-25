import test from 'node:test';
import assert from 'node:assert/strict';
import { bulkChange, countText } from '../src/lib/bulk.ts';

test('one setting for several services', () => {
    assert.deepEqual(bulkChange('group_name', ' Shop '), { group_name: 'Shop' });
    assert.deepEqual(bulkChange('group_name', ''), { group_name: '' });
    assert.deepEqual(bulkChange('is_public', 'show'), { is_public: true });
    assert.deepEqual(bulkChange('is_public', 'hide'), { is_public: false });
    assert.deepEqual(bulkChange('check_interval', '60'), { check_interval: 60 });
    assert.deepEqual(bulkChange('agent_id', 'a-b'), { agent_id: 'a-b' });
    assert.deepEqual(bulkChange('also_from', '', ['a', 'b']), { also_from: ['a', 'b'] });
    assert.deepEqual(bulkChange('also_from', ''), { also_from: [] });
});

test('nothing is sent while something is missing or wrong', () => {
    for (const [field, value] of [['check_interval', ''], ['check_interval', '2'], ['timeout', '301'], ['retries', '1.5'], ['timeout', 'x'], ['agent_id', '']]) {
        assert.equal(bulkChange(field, value), null, `${field} ${value}`);
    }
});

test('how many', () => {
    assert.equal(countText(1), '1 service');
    assert.equal(countText(12), '12 services');
});
