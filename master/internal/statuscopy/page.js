(function () {
    'use strict';
    // How far this device's clock is ahead of the real time
    var ahead = 0;

    // The texts in every language, or in one when the page has one for
    // everybody. The page itself arrives in that one, or in English.
    var texts = JSON.parse(document.getElementById('texts').textContent);
    var codes = Object.keys(texts);

    // People who read traditional Chinese are not sent to the simplified one
    function languageOf(code) {
        var lower = String(code).toLowerCase();
        if (/^zh-(hant|tw|hk|mo)\b/.test(lower)) return undefined;
        var short = lower.split('-')[0];
        return codes.indexOf(short) < 0 ? undefined : short;
    }

    var wanted = Array.prototype.slice.call(navigator.languages || [navigator.language]);
    var language = codes.length === 1 ? codes[0] : wanted.map(languageOf).filter(Boolean)[0] || 'en';
    // Dates look as they do where the reader is, such as de-AT
    var locale = wanted.filter(function (code) { return languageOf(code) === language; })[0] || (language === 'en' ? undefined : language);

    // Puts a text into an element. Its values, such as a name, are elements
    // that are there already.
    function write(element, text) {
        var values = {};
        element.querySelectorAll('[data-v]').forEach(function (value) { values[value.getAttribute('data-v')] = value; });
        element.textContent = '';
        text.split(/\{(\w+)\}/).forEach(function (part, i) {
            var value = i % 2 ? values[part] : document.createTextNode(part);
            if (value) element.appendChild(value);
        });
    }

    function translate(page) {
        if (codes.length === 1 || language === 'en') return;
        var own = texts[language];
        document.documentElement.lang = language === 'zh' ? 'zh-Hans' : language;
        document.documentElement.dir = language === 'ar' || language === 'ur' ? 'rtl' : 'ltr';
        document.title = page.getAttribute('data-title') + ' — ' + own.status;
        page.querySelectorAll('[data-t]').forEach(function (element) { write(element, own[element.getAttribute('data-t')]); });
        page.querySelectorAll('[data-label]').forEach(function (element) {
            element.setAttribute('aria-label', own[element.getAttribute('data-label')].replace(/\{(\w+)\}/g, function (_, name) {
                return element.getAttribute('data-' + name);
            }));
        });
    }

    function ago(seconds) {
        if (seconds < 90) return texts[language].copyJustNow;
        var units = [['day', 86400], ['hour', 3600], ['minute', 60]];
        for (var i = 0; i < units.length; i++) {
            var n = Math.floor(seconds / units[i][1]);
            if (n === 0) continue;
            if (window.Intl && Intl.RelativeTimeFormat) return new Intl.RelativeTimeFormat(locale || language).format(-n, units[i][0]);
            return language === 'en' ? n + ' ' + units[i][0] + (n > 1 ? 's' : '') + ' ago' : '';
        }
    }

    function age() {
        return (Date.now() - ahead - Date.parse(document.getElementById('page').dataset.copied)) / 1000;
    }

    // Shows how old the page is. Nobody else can: the server that would know
    // is the one that may be down.
    function show() {
        var page = document.getElementById('page');
        var old = age() > Number(page.dataset.oldAfter);
        var since = ago(age());
        translate(page);
        page.classList.toggle('old', old);
        page.classList.add('sure'); // where scripts don't run, readers judge the time themselves
        document.getElementById('old').hidden = !old;
        document.getElementById('age').textContent = since && '(' + since + ')';
        page.querySelectorAll('time').forEach(function (t) {
            t.textContent = new Date(t.dateTime).toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' });
        });
    }

    // Gets the newest copy. When that fails, the one on the screen stays and
    // grows old.
    function renew() {
        return fetch(location.href, { cache: 'no-store' }).then(function (res) {
            if (!res.ok) return;
            // The storage service knows the time, also when this device
            // doesn't. A page out of a cache can have an old date.
            var date = Date.parse(res.headers.get('Date'));
            if (date && (!res.headers.get('Age') || date > Date.now())) ahead = Date.now() - date;
            return res.text().then(function (text) {
                var next = new DOMParser().parseFromString(text, 'text/html').getElementById('page');
                if (next) document.getElementById('page').replaceWith(next);
            });
        }).catch(function () {}).then(show);
    }

    show();
    if (age() < -60 || document.getElementById('page').classList.contains('old')) renew();
    setInterval(renew, 60000);
    document.addEventListener('visibilitychange', function () {
        if (!document.hidden) renew();
    });
})();
