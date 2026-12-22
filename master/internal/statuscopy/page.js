(function () {
    'use strict';
    // How far this device's clock is ahead of the real time
    var ahead = 0;

    function ago(seconds) {
        if (seconds < 90) return 'less than 2 minutes ago';
        var units = [['day', 86400], ['hour', 3600], ['minute', 60]];
        for (var i = 0; i < units.length; i++) {
            var n = Math.floor(seconds / units[i][1]);
            if (n > 0) return n + ' ' + units[i][0] + (n > 1 ? 's' : '') + ' ago';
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
        page.classList.toggle('old', old);
        page.classList.add('sure'); // where scripts don't run, readers judge the time themselves
        document.getElementById('old').hidden = !old;
        document.getElementById('age').textContent = '(' + ago(age()) + ')';
        page.querySelectorAll('time').forEach(function (t) {
            t.textContent = new Date(t.dateTime).toLocaleString([], { dateStyle: 'medium', timeStyle: 'short' });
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
