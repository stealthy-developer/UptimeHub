// Tests the languages of the status page (src/lib/languages.ts and
// translations.ts). Run with `npm test`.

import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';

const { around, autoText, direction, english, fill, languages, localeFor, pickLanguage } = await import(new URL('../src/lib/languages.ts', import.meta.url));
const { translations } = await import(new URL('../src/lib/translations.ts', import.meta.url));

const places = (text) => [...text.matchAll(/\{\w+\}/g)].map(([place]) => place).sort();

test('every language has every text, with the same places in it', () => {
    assert.deepEqual(['en', ...Object.keys(translations)].sort(), Object.keys(languages).sort());
    for (const [code, texts] of Object.entries(translations)) {
        assert.deepEqual(Object.keys(texts).sort(), Object.keys(english).sort(), code);
        for (const [key, text] of Object.entries(texts)) {
            assert.ok(text.trim(), `${code}.${key} is empty`);
            assert.deepEqual(places(text), places(english[key]), `${code}.${key}`);
        }
        for (const key of ['serviceUp', 'serviceDegraded', 'serviceDown', 'serviceUnknown']) assert.ok(texts[key].length <= 12, `${code}.${key} is too long`);
    }
});

test('the server knows the same languages', () => {
    const source = readFileSync(new URL('../../master/internal/services/settings.go', import.meta.url), 'utf8');
    const list = source.match(/var Languages = \[\]string\{(.*)\}/)[1];
    assert.deepEqual([...list.matchAll(/"(\w+)"/g)].map((m) => m[1]).sort(), Object.keys(languages).sort());
});

// The emails and the copy of the page are written by the server
test('the server says the same thing in every language', () => {
    for (const [code, texts] of Object.entries({ en: english, ...translations })) {
        const server = JSON.parse(readFileSync(new URL(`../../master/internal/languages/texts/${code}.json`, import.meta.url), 'utf8'));
        const both = Object.keys(server).filter((key) => key in english);
        assert.ok(both.length > 30, code);
        for (const key of both) assert.equal(server[key], texts[key], `${code}.${key} is another text in master/internal/languages/texts/${code}.json`);
    }
});

test('the language of a visitor', () => {
    assert.equal(pickLanguage(['de-AT', 'en']), 'de');
    assert.equal(pickLanguage(['nl-NL', 'fr', 'en']), 'fr');
    assert.equal(pickLanguage(['nl']), 'en');
    assert.equal(pickLanguage([]), 'en');
    assert.equal(pickLanguage(['zh-CN']), 'zh');
    assert.equal(pickLanguage(['zh-Hans-HK']), 'zh');
    assert.equal(pickLanguage(['zh-Hant-HK']), 'en');
    assert.equal(pickLanguage(['zh-TW', 'ja']), 'ja');
    assert.equal(direction('ur'), 'rtl');
    assert.equal(direction('ja'), 'ltr');
});

test('dates look as they do where the visitor is', () => {
    assert.equal(localeFor('de', ['en-US', 'de-CH']), 'de-CH');
    assert.equal(localeFor('de', ['en-US']), 'de');
    assert.equal(localeFor('en', ['en-GB']), 'en-GB');
    assert.equal(localeFor('en', ['nl-NL']), undefined);
});

test('values in a text', () => {
    assert.equal(fill('{good} of {days}', { days: 90, good: 0 }), '0 of 90');
    assert.equal(fill('{name}', { name: '$& {name}' }), '$& {name}');
    assert.deepEqual(around('before {link} after', 'link'), ['before ', ' after']);
});

test('what UptimeHub writes by itself is translated, what people write is not', () => {
    const { de, ja } = translations;
    assert.equal(autoText('Checkout is experiencing issues', de), 'Checkout ist gestört');
    assert.equal(autoText('Service Checkout was detected as down. Investigating the issue.', de), 'Checkout ist ausgefallen. Wir suchen die Ursache.');
    assert.equal(autoText('Automated incident: Checkout is responding, but does not show the expected content', de), 'Automatische Meldung: Checkout antwortet, zeigt aber nicht den erwarteten Inhalt');
    assert.equal(autoText('Automated incident: the check of Checkout failed', de), 'Automatische Meldung: Die Prüfung von Checkout ist fehlgeschlagen');
    assert.equal(autoText('Automated incident: Backup is late or has failed', ja), '自動検知: Backupが遅れているか、失敗しました');
    assert.equal(autoText('Checkout is experiencing issues', english), 'Checkout is experiencing issues');
    for (const own of ['We are looking into slow search responses.', ' is experiencing issues', '']) assert.equal(autoText(own, de), own);

    // The server's words are the ones that are recognized
    const source = readFileSync(new URL('../../master/internal/services/monitor.go', import.meta.url), 'utf8');
    for (const [key, text] of Object.entries(english)) {
        if (!key.startsWith('auto')) continue;
        const [before, after] = around(text, 'name');
        assert.ok(source.includes(`"${before}%s${after}"`) || source.includes(`service.Name + "${after}"`), `${key} is not in monitor.go`);
    }
});
