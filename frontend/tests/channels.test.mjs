import test from 'node:test';
import assert from 'node:assert/strict';
import { channelConfig, channelKinds, channelTarget, channelTypes } from '../src/lib/channels.ts';

const form = (values) => ({ get: (name) => values[name] ?? null });

test('email config has a number and a list', () => {
    assert.deepEqual(
        channelConfig('email', form({ host: ' smtp.example.com ', port: '587', from: 'a@example.com', to: 'b@example.com, c@example.com,' })),
        { host: 'smtp.example.com', port: 587, user: '', password: '', from: 'a@example.com', to: ['b@example.com', 'c@example.com'] },
    );
});

test('a chat ID stays text, because it can be a name', () => {
    assert.deepEqual(channelConfig('telegram', form({ bot_token: '1:a', chat_id: '-100123' })), { bot_token: '1:a', chat_id: '-100123', thread_id: '' });
});

test('every type has a label, fields and a target', () => {
    for (const type of channelTypes) {
        assert.ok(channelKinds[type].label);
        assert.ok(channelKinds[type].fields.length > 0);
        assert.equal(typeof channelTarget(type, {}), 'string');
    }
});

test('a target never shows a secret', () => {
    for (const type of channelTypes) {
        const config = Object.fromEntries(channelKinds[type].fields.filter((f) => f.secret && type !== 'webhook').map((f) => [f.name, 'secret']));
        assert.ok(!channelTarget(type, config).includes('secret'), type);
    }
});
