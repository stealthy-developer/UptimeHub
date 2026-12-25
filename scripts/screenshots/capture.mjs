// Captures the README screenshots from a running UptimeHub that has demo
// data (see `make demo`). Usage:
//
//   cd scripts/screenshots && npm ci && npx playwright install chromium
//   BASE_URL=http://localhost:8080 npm run capture
//
// Set GRAFANA_URL as well to capture the Grafana dashboard (`make demo-grafana`
// serves it on http://localhost:3001).
//
// Set COPY_URL to where the copy of the status page is (STATUS_COPY_URL) to
// check it in a browser, and to capture it.
//
// Set MAIL_URL to a Mailpit server that UptimeHub sends its emails to
// (SMTP_HOST) to check signing up for news in a browser, and to capture it.
//
// Images are written to docs/images (override with OUT_DIR). The CI workflow
// .github/workflows/screenshots.yml runs the same script.

import { chromium } from 'playwright';
import { copyFile, mkdir, rm, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const BASE_URL = (process.env.BASE_URL || 'http://localhost:8080').replace(/\/$/, '');
const GRAFANA_URL = (process.env.GRAFANA_URL || '').replace(/\/$/, '');
const COPY_URL = process.env.COPY_URL || '';
const MAIL_URL = (process.env.MAIL_URL || '').replace(/\/$/, '');
const OUT_DIR = path.resolve(process.env.OUT_DIR || path.join(here, '../../docs/images'));
const EMAIL = process.env.ADMIN_EMAIL || 'admin@uptimehub.local';
const PASSWORD = process.env.ADMIN_PASSWORD || 'admin123';

// Turn off animations so every capture shows the finished page
const NO_MOTION = '*, *::before, *::after { animation: none !important; transition: none !important; }';

async function settle(page, text) {
    await page.getByText(text, { exact: false }).first().waitFor({ timeout: 30_000 });
    await page.waitForLoadState('networkidle');
    await page.addStyleTag({ content: NO_MOTION });
    await page.waitForTimeout(300);
}

// Fails when a page tries something that its Content-Security-Policy forbids:
// a script or a picture would be missing for everybody
function watchPolicy(page) {
    page.on('console', (m) => {
        if (/Content Security Policy/i.test(m.text())) throw new Error(`${page.url()}: ${m.text()}`);
    });
}

async function shot(page, file, options = {}) {
    const target = path.join(OUT_DIR, file);
    await page.screenshot({ path: target, ...options });
    console.log(`📸 ${path.relative(process.cwd(), target)}`);
}

let browser;
let page;

async function main() {
    await mkdir(OUT_DIR, { recursive: true });
    browser = await chromium.launch();
    const context = await browser.newContext({
        viewport: { width: 1280, height: 900 },
        deviceScaleFactor: 2,
        colorScheme: 'dark',
        locale: 'en-US',
        timezoneId: 'UTC',
        reducedMotion: 'reduce',
    });
    page = await context.newPage();
    watchPolicy(page);

    // Public status page: the hero image, and the whole page
    await page.goto(`${BASE_URL}/`);
    await settle(page, 'Product Search');
    await shot(page, 'status-page.png');
    await shot(page, 'status-page-full.png', { fullPage: true, scale: 'css' });

    // Admin: wider window so tables show every column, then sign in
    // through the login form like a user would
    await page.setViewportSize({ width: 1600, height: 1000 });
    await page.goto(`${BASE_URL}/admin/login`);
    await page.locator('input[type="email"]').fill(EMAIL);
    await page.locator('input[type="password"]').fill(PASSWORD);
    await page.locator('button[type="submit"]').click();
    await page.waitForURL(`${BASE_URL}/admin`, { timeout: 30_000 });

    const adminPages = [
        { path: '/admin', wait: 'prod-eu-west-1', file: 'admin-dashboard.png' },
        { path: '/admin/services', wait: 'Grafana', file: 'admin-services.png' },
        { path: '/admin/agents', wait: 'prod-eu-west-1', file: 'admin-agents.png' },
        { path: '/admin/incidents', wait: 'Slow search results', file: 'admin-incidents.png' },
        { path: '/admin/settings/alerts', wait: '#ops-alerts', file: 'admin-alerts.png' },
    ];
    for (const p of adminPages) {
        await page.goto(`${BASE_URL}${p.path}`);
        await settle(page, p.wait);
        await shot(page, p.file);
    }

    // Services that failed together, with what changed just before
    await page.goto(`${BASE_URL}/admin/incidents`);
    const outage = page.locator('section', { hasText: '2 services failed together' });
    await outage.waitFor({ timeout: 30_000 });
    await settle(page, 'services failed together');
    await shot(outage, 'admin-outage.png');

    // Adding a service: the server itself checks it unless you pick an agent
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    await page.getByRole('button', { name: 'Add Service' }).click();
    const checkedBy = page.locator('select[name="agent_id"]');
    await checkedBy.locator('option', { hasText: 'This server (built-in)' }).waitFor({ state: 'attached', timeout: 30_000 });
    const chosen = await checkedBy.evaluate((select) => select.selectedOptions[0]?.textContent);
    if (chosen !== 'This server (built-in)') throw new Error(`New services are checked by "${chosen}"`);
    await page.locator('input[name="name"]').fill('Company website');
    await page.locator('input[name="url"]').fill('https://www.example.com');
    await page.locator('input[name="group_name"]').fill('Websites');
    await settle(page, 'New Service');
    await shot(page, 'admin-add-service.png');

    // What a good answer looks like: a text, status codes, headers, slow
    await page.getByText('What a good answer looks like').click();
    await page.locator('input[name="expect_text"]').fill('Add to basket');
    await page.locator('input[name="slow_ms"]').fill('1500');
    await page.getByRole('button', { name: 'Add a header' }).click();
    await page.locator('input[name="header_name"]').fill('Authorization');
    await settle(page, 'Accepted status codes');
    await shot(page.locator('details', { hasText: 'What a good answer looks like' }), 'admin-answer.png');
    await page.locator('input[name="header_value"]').fill('Bearer not-for-everybody');
    await page.getByRole('button', { name: 'Create Service' }).click();
    await captureAnswers();

    await captureBulk();

    await captureJobs();

    // Maintenance that repeats
    await page.goto(`${BASE_URL}/admin/maintenance`);
    await settle(page, 'Cache restart');
    await page.getByText('every week', { exact: false }).first().waitFor();

    // One service, reached from the list like a user would
    await page.goto(`${BASE_URL}/admin/services`);
    await page.getByRole('link', { name: 'Product Search' }).click();
    await settle(page, 'Failed checks');
    await page.getByRole('img', { name: /Response time over the last 24 hours/ }).waitFor({ timeout: 30_000 });
    await shot(page, 'admin-service.png', { fullPage: true });

    // A service that works from one place and not from another, and who is on it
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    await page.getByRole('link', { name: 'Public API' }).click();
    const places = page.locator('section', { hasText: 'Checked from 2 places' });
    await places.waitFor({ timeout: 30_000 });
    await settle(page, 'Checked from 2 places');
    await shot(places, 'admin-places.png');
    await page.goto(`${BASE_URL}/admin/incidents`);
    await settle(page, 'Sam Rivera is on it');

    // Containers that nobody is watching: only where the master has a DOCKER_HOST
    const unwatched = page.getByRole('region', { name: /Nobody is watching/ });
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    if (await unwatched.count()) {
        await shot(unwatched, 'admin-containers.png');
    } else if (process.env.CI) {
        throw new Error('The list of unwatched containers is missing');
    }

    // The new-channel form with one of the chat apps
    await page.goto(`${BASE_URL}/admin/settings/alerts`);
    await settle(page, '#ops-alerts');
    await page.getByRole('button', { name: 'New Channel' }).click();
    await page.getByRole('button', { name: 'ntfy' }).click();
    await settle(page, 'Push messages on your phone');
    await shot(page, 'admin-new-channel.png');

    await captureScope();

    // The fire drill, before it starts
    await page.goto(`${BASE_URL}/admin/settings/alerts`);
    await settle(page, 'Start fire drill');
    await shot(page.locator('section', { hasText: 'Fire drill' }), 'admin-fire-drill.png');

    // API keys, with a new one, and the look of the status page
    await page.goto(`${BASE_URL}/admin/settings/api-keys`);
    await settle(page, 'API keys');
    await page.getByRole('button', { name: 'New key' }).click();
    await page.locator('input[name="name"]').fill('Deploy pipeline');
    await page.getByRole('button', { name: 'Create key' }).click();
    await settle(page, 'Copy the key now');
    // Not a real one in the picture
    await page.locator('code, .font-mono').evaluateAll((all) => all.forEach((e) => { e.textContent = e.textContent.replace(/uhk_[0-9a-f]+…?/, 'uhk_3f9a1c…'); }));
    await shot(page, 'admin-api-keys.png');

    await page.goto(`${BASE_URL}/admin/settings/status-page`);
    await settle(page, 'Share it');
    await page.locator('input[type="file"]').setInputFiles({
        name: 'logo.svg', mimeType: 'image/svg+xml',
        buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="52" height="40"><circle cx="20" cy="20" r="16" fill="#14b8a6"/><circle cx="32" cy="20" r="16" fill="#5eead4" fill-opacity=".7"/></svg>'),
    });
    await settle(page, 'Saved.');
    await page.locator('input[name="title"]').fill('Northsea Shop');
    await page.locator('textarea[name="description"]').fill('How our shop and its services are doing right now.');
    await page.locator('input[name="homepage"]').fill('https://shop.example.com');
    await page.locator('input[type="color"]').fill('#14b8a6');
    await page.locator('input[name="response_times"]').check();
    const saved = page.waitForResponse((r) => r.url().endsWith('/api/admin/site') && r.ok());
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await saved;
    await settle(page, 'Saved.');
    await shot(page, 'admin-status-page.png', { fullPage: true });
    await page.goto(`${BASE_URL}/`);
    await page.getByRole('heading', { name: 'Northsea Shop' }).waitFor({ timeout: 30_000 });
    await settle(page, 'Product Search');
    await page.getByRole('img', { name: /Response times of the last 24 hours/ }).first().waitFor({ timeout: 30_000 });
    await shot(page, 'status-page-branded.png');

    // Signing out ends the session, and signing in leads back to the page
    await page.goto(`${BASE_URL}/admin/account`);
    await settle(page, 'Other sessions');
    const signedIn = await context.storageState();
    await context.clearCookies();
    await page.goto(`${BASE_URL}/admin/incidents`);
    await page.waitForURL(`${BASE_URL}/admin/login?next=%2Fadmin%2Fincidents`, { timeout: 30_000 });
    await page.locator('input[type="email"]').fill(EMAIL);
    await page.locator('input[type="password"]').fill(PASSWORD);
    await page.locator('button[type="submit"]').click();
    await page.waitForURL(`${BASE_URL}/admin/incidents`, { timeout: 30_000 });
    await settle(page, 'Slow search results');
    await page.getByRole('button', { name: 'Sign out' }).click();
    await page.waitForURL(`${BASE_URL}/admin/login`, { timeout: 30_000 });
    if ((await page.request.get(`${BASE_URL}/api/admin/me`)).status() !== 401) throw new Error('Still signed in after signing out');
    await context.addCookies(signedIn.cookies);

    await captureLanguages();
    if (MAIL_URL) await captureNews();
    if (COPY_URL) await captureCopy();
    await capturePhone(signedIn);

    if (GRAFANA_URL) {
        // Fixed times: the history ends when the workflow made it
        const now = Date.now();
        await page.setViewportSize({ width: 1600, height: 1960 });
        await page.goto(`${GRAFANA_URL}/d/uptimehub?kiosk&from=${now - 24 * 3600_000}&to=${now - 60_000}`);
        await page.getByText('Orders Database').first().waitFor({ timeout: 60_000 });
        await page.waitForLoadState('networkidle');
        await page.waitForTimeout(2000);
        await shot(page, 'grafana-dashboard.png', { scale: 'css' });
    }

    // Social preview (1280x640) built from the logo and the status page shot
    const social = await browser.newPage({ viewport: { width: 1280, height: 640 }, deviceScaleFactor: 1 });
    const html = path.join(OUT_DIR, '_social-preview.html');
    await copyFile(path.join(here, 'social-preview.html'), html);
    try {
        await social.goto(`file://${html}`);
        await social.waitForLoadState('load');
        await shot(social, 'social-preview.png');
    } finally {
        await rm(html, { force: true });
    }

    await browser.close();
}

// The service that was just added keeps its header, whose value nobody sees
// again, when somebody changes something else
async function captureAnswers() {
    const stored = async () => (await (await page.request.get(`${BASE_URL}/api/admin/services`)).json()).find((s) => s.name === 'Company website');
    const until = async (what, right) => {
        for (let i = 0; i < 60; i++) {
            const s = await stored();
            if (s && right(s)) return s;
            await page.waitForTimeout(500);
        }
        throw new Error(`${what}: ${JSON.stringify(await stored())}`);
    };
    const added = await until('The service was not added', (s) => s.expect_text === 'Add to basket' && s.slow_ms === 1500 && s.header_names.join() === 'Authorization');
    if (JSON.stringify(added).includes('not-for-everybody')) throw new Error('The value of a header is shown');
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Company website');
    await page.getByRole('row', { name: /Company website/ }).getByRole('button', { name: /Edit/ }).click();
    await page.locator('input[name="expect_text"]').waitFor();
    if (await page.locator('input[name="header_name"]').inputValue() !== 'Authorization') throw new Error('The form has lost the header');
    await page.locator('input[name="slow_ms"]').fill('2000');
    await page.locator('form').getByRole('button', { name: /Save|Update/ }).click();
    await until('The change was not stored', (s) => s.slow_ms === 2000 && s.header_names.join() === 'Authorization' && s.expect_text === 'Add to basket');
    const removed = await page.request.delete(`${BASE_URL}/api/admin/services/${added.id}`, { headers: { 'X-UptimeHub-Page': '1' } });
    if (!removed.ok()) throw new Error(`The service can't be removed: ${removed.status()}`);
}

// The status page in the languages of its visitors
async function captureLanguages() {
    const desktop = page;
    const speak = async (language) => {
        const answer = await desktop.request.put(`${BASE_URL}/api/admin/site`, { headers: { 'X-UptimeHub-Page': '1' }, data: { language } });
        if (!answer.ok()) throw new Error(`The language can't be ${language}: ${answer.status()}`);
    };
    const context = await browser.newContext({
        viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2, colorScheme: 'dark', locale: 'de-AT', timezoneId: 'Europe/Vienna', reducedMotion: 'reduce',
    });
    const visitor = page = await context.newPage(); // the one main() leaves a picture of when this fails
    watchPolicy(visitor);
    const html = visitor.locator('html');
    await visitor.goto(`${BASE_URL}/`);
    await settle(visitor, 'Einige Dienste sind eingeschränkt');
    const said = `${await html.getAttribute('lang')}, ${await visitor.title()}`;
    if (said !== 'de, Northsea Shop — Status') throw new Error(`The page is in German, and says: ${said}`);
    await shot(visitor, 'status-page-de.png');

    // Another one, which the browser remembers
    const choice = visitor.locator('footer select');
    await choice.selectOption('ur');
    await settle(visitor, 'کچھ سروسز میں مسئلہ ہے');
    await visitor.reload();
    await settle(visitor, 'کچھ سروسز میں مسئلہ ہے');
    if (await html.getAttribute('dir') !== 'rtl') throw new Error('Urdu is not from right to left');
    await shot(visitor, 'status-page-ur.png');

    // Each of them fits on a phone, and into the little room next to a service
    await visitor.setViewportSize({ width: 390, height: 844 });
    for (const code of await choice.locator('option').evaluateAll((all) => all.map((o) => o.value))) {
        await choice.selectOption(code);
        await visitor.waitForFunction((want) => document.documentElement.lang.startsWith(want), code, { timeout: 30_000 });
        const tooWide = await visitor.evaluate(() => [
            ...(document.documentElement.scrollWidth > window.innerWidth ? ['the page'] : []),
            ...[...document.querySelectorAll('.w-28 > *')].filter((e) => e.getBoundingClientRect().width > 114 || e.scrollWidth > 118).map((e) => e.textContent),
        ]);
        if (tooWide.length) throw new Error(`Too wide in ${code}: ${[...new Set(tooWide)].join(', ')}`);
    }
    if (MAIL_URL) {
        await visitor.goto(`${BASE_URL}/subscribe`);
        await visitor.locator('main select').selectOption('fr');
        await settle(visitor, 'Adresse e-mail');
        // The email is in the language of the page
        await visitor.locator('input[name="email"]').fill('visiteur@example.com');
        await visitor.getByRole('button', { name: 'M’envoyer le lien de confirmation' }).click();
        await settle(visitor, 'Consultez votre boîte de réception');
        for (let i = 0; ; i++) {
            const { messages } = await (await visitor.request.get(`${MAIL_URL}/api/v1/messages`)).json();
            const mail = messages.find((m) => m.To[0].Address === 'visiteur@example.com');
            if (mail?.Subject.startsWith('Confirmez que vous voulez')) break;
            if (mail || i === 30) throw new Error(`The email in French: ${mail?.Subject}`);
            await visitor.waitForTimeout(500);
        }
    }

    // The admin chooses one for everybody
    await speak('es');
    await visitor.goto(`${BASE_URL}/`);
    await settle(visitor, 'Algunos servicios funcionan con problemas');
    if (await choice.count()) throw new Error('Visitors can choose a language although everybody gets the same');
    await speak('');
    await context.close();
    page = desktop;
}

// A channel for one team: what the form asks, and what the admin says when
// nobody would hear about a service
async function captureScope() {
    const channels = async () => (await page.request.get(`${BASE_URL}/api/admin/alerts/channels`)).json();
    const change = async (channel, data) => {
        const answer = await page.request.put(`${BASE_URL}/api/admin/alerts/channels/${channel.id}`, { headers: { 'X-UptimeHub-Page': '1' }, data });
        if (!answer.ok()) throw new Error(`The channel can't be changed: ${answer.status()}`);
    };
    await page.goto(`${BASE_URL}/admin/settings/alerts`);
    await settle(page, 'Only hears about the group Storefront, and Payments Webhooks');
    await page.getByRole('button', { name: 'New Channel' }).click();
    await page.getByRole('button', { name: 'Discord' }).click();
    await page.locator('input[name="name"]').fill('Platform team');
    await page.locator('input[name="webhook_url"]').fill('https://discord.example.com/api/webhooks/demo');
    await page.getByLabel('Only some services').check();
    await page.getByRole('button', { name: 'Save Channel' }).click();
    await page.getByText('Pick a group or a service').waitFor(); // and not everything, in silence
    await page.getByLabel('Platform', { exact: true }).check();
    await page.getByLabel('Orders Database').check();
    await settle(page, 'What it hears about');
    await shot(page.locator('fieldset', { hasText: 'What it hears about' }), 'admin-scope.png');
    await page.getByRole('button', { name: 'Save Channel' }).click();
    await page.getByText('Only hears about the group Platform, and Orders Database').waitFor();
    const all = await channels();
    const added = all.find((c) => c.name === 'Platform team');
    if (added.only_groups.join() !== 'Platform' || added.only_services.length !== 1) throw new Error(`Stored: ${JSON.stringify(added)}`);

    // Changing something else keeps the choice
    const card = page.locator('.glass-card', { has: page.getByRole('heading', { name: 'Platform team' }) });
    await card.getByTitle('Edit').click();
    await page.locator('input[name="name"]').fill('Platform');
    await page.getByRole('button', { name: 'Save Channel' }).click();
    await page.getByRole('heading', { name: 'Platform', exact: true }).waitFor();
    const renamed = (await channels()).find((c) => c.id === added.id);
    if (renamed.only_groups.join() !== 'Platform' || renamed.only_services.length !== 1) throw new Error(`After a change: ${JSON.stringify(renamed)}`);

    // Without a channel for everything, some services are left over
    const everything = all.filter((c) => !c.only_groups.length && !c.only_services.length);
    for (const channel of everything) await change(channel, { enabled: false });
    for (const place of ['/admin', '/admin/services', '/admin/settings/alerts']) {
        await page.goto(`${BASE_URL}${place}`);
        await settle(page, 'No alert channel hears about');
    }
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    await shot(page.getByRole('status').filter({ hasText: 'No alert channel hears about' }), 'admin-unheard.png');
    await page.getByRole('link', { name: 'Grafana' }).click();
    await settle(page, 'No alert channel hears about it');
    for (const channel of everything) await change(channel, { enabled: true });
    const removed = await page.request.delete(`${BASE_URL}/api/admin/alerts/channels/${added.id}`, { headers: { 'X-UptimeHub-Page': '1' } });
    if (!removed.ok()) throw new Error(`The channel can't be removed: ${removed.status()}`);
    await page.reload();
    await settle(page, 'Alerts go to ');
}

// Two services get another group at once, and their old ones back
async function captureBulk() {
    const groups = async () => Object.fromEntries((await (await page.request.get(`${BASE_URL}/api/admin/services`)).json()).map((s) => [s.name, s]));
    const before = await groups();
    const names = ['Orders Database', 'Session Cache'];
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    for (const name of names) await page.getByRole('checkbox', { name: `Pick ${name}` }).check();
    await page.getByText('2 services picked').waitFor();
    await page.getByLabel('What to change').selectOption({ label: 'Group' });
    await page.locator('input[name="value"]').fill('Databases');
    const panel = page.getByRole('region', { name: 'Change several services' });
    await shot(panel, 'admin-bulk.png');
    await page.getByRole('button', { name: 'Change them' }).click();
    await page.getByText('Changed 2 services.').waitFor();
    const after = await groups();
    for (const name of names) if (after[name].group_name !== 'Databases') throw new Error(`${name} is in ${after[name].group_name}`);
    if (after['Grafana'].group_name !== before['Grafana'].group_name) throw new Error('Another service was changed too');
    const back = await page.request.post(`${BASE_URL}/api/admin/services/bulk`, {
        headers: { 'X-UptimeHub-Page': '1' }, data: { ids: names.map((n) => before[n].id), group_name: 'Data' },
    });
    if (!back.ok()) throw new Error(`The groups can't be put back: ${back.status()}`);
}

// A new scheduled job, up to its first report, and the page of one
async function captureJobs() {
    await page.goto(`${BASE_URL}/admin/services`);
    await settle(page, 'Grafana');
    await page.getByRole('button', { name: 'Add Service' }).click();
    await page.locator('select[name="agent_id"] option', { hasText: 'This server (built-in)' }).waitFor({ state: 'attached', timeout: 30_000 });
    await page.locator('select[name="type"]').selectOption({ label: 'Scheduled job (cron, backup)' });
    await page.locator('input[name="name"]').fill('Weekly report');
    await page.locator('input[name="job_every"]').fill('7');
    await page.locator('input[name="job_grace"]').fill('2');
    await settle(page, 'It may be late by');
    await shot(page, 'admin-add-job.png');
    await page.getByRole('button', { name: 'Create Service' }).click();
    await settle(page, 'How the job reports');
    await page.getByText('runs every 7 days, may be 2 hours late').waitFor();
    const id = new URL(page.url()).searchParams.get('id');
    const line = await page.getByText('/path/to/job.sh').first().textContent();
    const address = /https?:\S+\/ping\/[\w-]+/.exec(line)[0];
    const reported = await page.request.get(`${address}/0`);
    if (!reported.ok()) throw new Error(`The job can't report: ${reported.status()}`);
    await page.reload();
    await settle(page, 'Last report');
    const removed = await page.request.delete(`${BASE_URL}/api/admin/services/${id}`, { headers: { 'X-UptimeHub-Page': '1' } });
    if (!removed.ok()) throw new Error(`The job can't be removed: ${removed.status()}`);

    await page.goto(`${BASE_URL}/admin/services`);
    await page.getByRole('link', { name: 'Nightly database backup' }).click();
    await settle(page, 'How the job reports');
    // Not a real key in the picture
    await page.locator('main').evaluate((main) => {
        const walker = document.createTreeWalker(main, NodeFilter.SHOW_TEXT);
        while (walker.nextNode()) walker.currentNode.nodeValue = walker.currentNode.nodeValue.replace(/https?:\/\/\S+\/ping\/[\w-]+/, 'https://status.example.com/ping/dEm0-3xAmpLe-k3y-0nLy');
    });
    await shot(page, 'admin-job.png');
}

// A visitor signs up for news, confirms it, and stops it again, each time with
// the link in the email
async function captureNews() {
    const context = await browser.newContext({ viewport: { width: 1280, height: 720 }, deviceScaleFactor: 2, colorScheme: 'dark', locale: 'en-US', reducedMotion: 'reduce' });
    const desktop = page;
    page = await context.newPage(); // the one main() leaves a picture of when this fails
    watchPolicy(page);
    await page.goto(`${BASE_URL}/`);
    await page.getByRole('link', { name: /Get news/ }).click();
    await settle(page, 'News about Northsea Shop');
    await shot(page, 'subscribe.png');
    await page.locator('input[name="email"]').fill('visitor@example.com');
    await page.getByRole('button', { name: 'Send me the link to confirm' }).click();
    await settle(page, 'Please check your inbox');

    let text = '';
    for (let i = 0; i < 30 && !text; i++) {
        const { messages } = await (await page.request.get(`${MAIL_URL}/api/v1/messages`)).json();
        const mail = messages.find((m) => m.To[0].Address === 'visitor@example.com');
        if (mail) text = (await (await page.request.get(`${MAIL_URL}/api/v1/message/${mail.ID}`)).json()).Text;
        else await page.waitForTimeout(500);
    }
    if (!text.includes('press the button to confirm it')) throw new Error(`The email isn't in English: ${text}`);
    const link = /https?:\S+\/subscribe\?confirm=\w+/.exec(text)?.[0];
    if (!link) throw new Error(`No link to confirm in the email: ${text}`);
    await page.goto(link);
    await page.getByRole('button', { name: 'Yes, send me news by email' }).click();
    await settle(page, 'You will get news by email');
    await page.goto(link.replace('confirm=', 'leave='));
    await page.getByRole('button', { name: 'Yes, stop them' }).click();
    await settle(page, 'You won’t get any more emails');
    await page.goto(link);
    await page.getByRole('button', { name: 'Yes, send me news by email' }).click();
    await settle(page, "This link doesn't work any more");
    await context.close();

    page = desktop;
    await page.goto(`${BASE_URL}/admin/settings/status-page`);
    await settle(page, '3 people get news');
    await page.getByRole('button', { name: 'Send me a test' }).click();
    await settle(page, `Sent to ${EMAIL}`);
    await page.getByRole('button', { name: 'Show the addresses' }).click();
    await shot(page.getByRole('region', { name: 'News by email' }), 'admin-subscribers.png');
}

// The copy of the status page. Its script is what tells people that the copy is
// old, so this also checks that it does, and only then.
async function captureCopy() {
    await page.goto(`${BASE_URL}/admin/settings/status-page`);
    const copied = page.waitForResponse((r) => r.url().endsWith('/api/admin/status-copy') && r.request().method() === 'POST');
    await page.getByRole('button', { name: 'Copy now' }).click();
    const state = await (await copied).json();
    if (state.problem || state.address_problem) throw new Error(`Copying failed: ${JSON.stringify(state)}`);
    await page.getByText('Copied less than a minute ago').waitFor({ timeout: 30_000 });

    const open = async (options = {}) => {
        const context = await browser.newContext({
            viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2, locale: 'en-US', timezoneId: 'Asia/Karachi', ...options,
        });
        const copy = await context.newPage();
        copy.on('console', (m) => { if (m.type() === 'error' && !/ERR_INTERNET_DISCONNECTED/.test(m.text())) throw new Error(`The copy: ${m.text()}`); });
        copy.on('pageerror', (e) => { throw e; });
        return { context, copy };
    };
    const isOld = (copy, old, when) => copy.waitForFunction(
        (want) => document.querySelector('#page').classList.contains('old') === want
            && document.querySelector('#old').hidden !== want, old, { timeout: 10_000 },
    ).catch(() => { throw new Error(`The copy ${old ? 'does not say' : 'says'} that it is old ${when}`); });

    // A new copy, in the reader's own time zone
    let { context, copy } = await open();
    await copy.goto(COPY_URL);
    await copy.getByRole('heading', { name: 'Northsea Shop' }).waitFor();
    await copy.getByText('less than 2 minutes ago').waitFor();
    if (await copy.getByText('If that was a while ago').isVisible()) throw new Error('The copy leaves it to people to judge its age');
    await copy.getByText('Partial Service Degradation').waitFor();
    if (await copy.locator('time', { hasText: 'UTC' }).count()) throw new Error('The copy shows UTC');
    await isOld(copy, false, 'when it is new');
    await shot(copy, 'status-copy.png', { fullPage: true, scale: 'css' });

    // The storage service can't be reached any more: the page grows old
    await copy.clock.install();
    await copy.goto(COPY_URL);
    await context.setOffline(true);
    await copy.clock.runFor(4 * 60_000);
    await isOld(copy, false, 'after 4 minutes');
    await copy.clock.runFor(5 * 60_000);
    await isOld(copy, true, 'after 9 minutes');
    // And it is back when there is a new copy
    await context.setOffline(false);
    await copy.clock.runFor(61_000);
    await isOld(copy, false, 'after it was renewed');
    await context.close();

    // A device whose clock is wrong doesn't make a new copy old
    ({ context, copy } = await open());
    await copy.clock.install({ time: Date.now() + 3 * 3600_000 });
    await copy.goto(COPY_URL);
    await isOld(copy, false, 'on a device whose clock is ahead');
    await context.close();

    // The server went down 20 minutes ago
    const outage = async (route) => {
        const response = await route.fetch();
        const then = new Date(Date.now() - 20 * 60_000).toISOString().slice(0, 19) + 'Z';
        const made = /data-copied="([^"]+)"/.exec(await response.text())[1];
        await route.fulfill({ response, body: (await response.text()).replaceAll(made, then) });
    };
    ({ context, copy } = await open());
    await copy.route(COPY_URL, outage);
    await copy.goto(COPY_URL);
    await isOld(copy, true, 'after 20 minutes');
    await copy.getByRole('heading', { name: 'Status Unknown' }).waitFor();
    await copy.getByText('This page is out of date.').waitFor();
    await copy.getByText('(20 minutes ago)').waitFor();
    if (await copy.getByText('Partial Service Degradation').isVisible()) throw new Error('An old copy still says how things are');
    await shot(copy, 'status-copy-old.png');
    await context.close();

    // On a phone, and without scripts
    ({ context, copy } = await open({ viewport: { width: 390, height: 844 }, isMobile: true, javaScriptEnabled: false }));
    await copy.goto(COPY_URL);
    await copy.getByText('If that was a while ago').waitFor();
    await copy.getByText('Partial Service Degradation').waitFor();
    await context.close();
    ({ context, copy } = await open({ viewport: { width: 390, height: 844 }, isMobile: true }));
    await copy.goto(COPY_URL);
    const extra = await copy.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    if (extra > 0) throw new Error(`The copy is ${extra}px wider than a phone`);
    await context.close();

    // In the language of the reader's browser, also after it was renewed, and
    // when it is old
    ({ context, copy } = await open({ locale: 'de-AT' }));
    await copy.clock.install();
    await copy.goto(COPY_URL);
    await copy.getByRole('heading', { name: 'Einige Dienste sind eingeschränkt' }).waitFor();
    await copy.getByText('vor weniger als 2 Minuten').waitFor();
    if (await copy.title() !== 'Northsea Shop — Status' || await copy.locator('html').getAttribute('lang') !== 'de') throw new Error('The copy isn’t in German');
    const renewed = copy.waitForResponse(COPY_URL);
    await copy.clock.runFor(61_000);
    await renewed;
    await copy.waitForTimeout(500);
    await copy.getByRole('heading', { name: 'Einige Dienste sind eingeschränkt' }).waitFor();
    if (await copy.getByText('Past Incidents').count()) throw new Error('The copy is in English again after it was renewed');
    await context.close();
    ({ context, copy } = await open({ locale: 'ur-PK' }));
    await copy.route(COPY_URL, outage);
    await copy.goto(COPY_URL);
    await isOld(copy, true, 'in Urdu');
    await copy.getByText('یہ صفحہ پرانا ہو چکا ہے۔').waitFor();
    if (await copy.locator('html').getAttribute('dir') !== 'rtl') throw new Error('The copy in Urdu is not from right to left');
    await shot(copy, 'status-copy-ur.png');
    await context.close();
    for (const locale of ['en-GB', 'de', 'es', 'fr', 'pt-BR', 'ar', 'ur', 'ja', 'zh-CN']) {
        ({ context, copy } = await open({ locale, viewport: { width: 390, height: 844 }, isMobile: true }));
        await copy.goto(COPY_URL);
        await copy.locator('#page.sure').waitFor();
        const wrong = await copy.evaluate(() => [
            ...(document.documentElement.scrollWidth > window.innerWidth ? ['too wide'] : []),
            ...(document.documentElement.lang === navigator.language.split('-')[0] || document.documentElement.lang === 'zh-Hans' ? [] : [`lang is ${document.documentElement.lang}`]),
            ...[...document.querySelectorAll('[data-t]')].filter((e) => !e.textContent.trim() || /[{}]|undefined/.test(e.textContent)).map((e) => `${e.dataset.t}: "${e.textContent}"`),
            ...[...document.querySelectorAll('[data-label]')].filter((e) => /[{}]|null/.test(e.getAttribute('aria-label'))).map((e) => e.getAttribute('aria-label')),
        ]);
        if (wrong.length) throw new Error(`The copy in ${locale}: ${[...new Set(wrong)].join(', ')}`);
        await context.close();
    }

    // One for everybody, also where scripts don't run
    const speak = async (language) => {
        const answer = await page.request.put(`${BASE_URL}/api/admin/site`, { headers: { 'X-UptimeHub-Page': '1' }, data: { language } });
        const again = await page.request.post(`${BASE_URL}/api/admin/status-copy`, { headers: { 'X-UptimeHub-Page': '1' } });
        if (!answer.ok() || !again.ok()) throw new Error(`The copy can't be in ${language}: ${answer.status()}, ${again.status()}`);
    };
    await speak('es');
    for (const javaScriptEnabled of [true, false]) {
        ({ context, copy } = await open({ javaScriptEnabled }));
        await copy.goto(COPY_URL);
        await copy.getByRole('heading', { name: 'Algunos servicios funcionan con problemas' }).waitFor();
        if (await copy.getByText('Partial Service Degradation').count()) throw new Error('The copy is in English although everybody gets Spanish');
        await context.close();
    }
    await speak('');
}

// The admin pages on a phone. Fails when a page is wider than the screen,
// because it would then slide around under the thumb.
async function capturePhone(storageState) {
    const context = await browser.newContext({
        viewport: { width: 390, height: 844 },
        deviceScaleFactor: 2,
        isMobile: true,
        hasTouch: true,
        colorScheme: 'dark',
        locale: 'en-US',
        timezoneId: 'UTC',
        reducedMotion: 'reduce',
        storageState,
    });
    const desktop = page;
    page = await context.newPage(); // the one main() leaves a picture of when this fails
    watchPolicy(page);
    const pages = [
        { path: '/', wait: 'Product Search', shot: 'phone-status.png' },
        ...(MAIL_URL ? [{ path: '/subscribe', wait: 'Email address' }] : []),
        { path: '/admin', wait: 'prod-eu-west-1', shot: 'phone-dashboard.png' },
        { path: '/admin/services', wait: 'Grafana', shot: 'phone-services.png' },
        { path: '/admin/incidents', wait: 'Slow search results', shot: 'phone-incidents.png' },
        { path: '/admin/maintenance', wait: 'Orders database upgrade' },
        { path: '/admin/agents', wait: 'prod-eu-west-1' },
        { path: '/admin/settings/alerts', wait: '#ops-alerts' },
        { path: '/admin/settings/status-page', wait: 'Share it' },
        { path: '/admin/settings/api-keys', wait: 'without a password' },
        { path: '/admin/users', wait: 'viewers can only look' },
        { path: '/admin/account', wait: 'Current password' },
    ];
    // Waits for words that aren't in the menu, which is hidden here
    for (const p of pages) {
        await page.goto(`${BASE_URL}${p.path}`);
        await settle(page, p.wait);
        const extra = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        if (extra > 0) throw new Error(`${p.path} is ${extra}px wider than a phone`);
        if (p.shot) await shot(page, p.shot);
    }

    // The menu
    await page.getByRole('button', { name: 'Open menu' }).click();
    await page.getByRole('link', { name: 'Services' }).click();
    await page.waitForURL(`${BASE_URL}/admin/services`);
    await page.getByRole('button', { name: 'Open menu' }).click();
    await shot(page, 'phone-menu.png');
    await context.close();

    // Side by side, for the README
    page = desktop;
    const sheet = await browser.newPage({ viewport: { width: 1280, height: 680 }, deviceScaleFactor: 1 });
    const files = ['phone-status.png', 'phone-dashboard.png', 'phone-services.png', 'phone-incidents.png'];
    const html = path.join(OUT_DIR, '_phones.html');
    await writeFile(html, `<body style="margin:0;height:680px;display:flex;gap:28px;justify-content:center;align-items:center;background:#0b1120">
        ${files.map((f) => `<img src="${f}" style="width:285px;border-radius:24px;border:1px solid #334155">`).join('')}</body>`);
    try {
        await sheet.goto(`file://${html}`);
        await sheet.waitForLoadState('load');
        await shot(sheet, 'admin-phone.png');
    } finally {
        for (const f of ['_phones.html', 'phone-menu.png', ...files]) await rm(path.join(OUT_DIR, f), { force: true });
        await sheet.close();
    }
}

main().catch(async (err) => {
    console.error(err);
    // Leave a picture of where it stopped (the CI workflow uploads it)
    if (page) {
        console.error(`Stopped at ${page.url()}`);
        await page.screenshot({ path: '/tmp/screenshot-debug.png' }).catch(() => {});
    }
    await browser?.close();
    process.exit(1);
});
