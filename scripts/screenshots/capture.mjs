// Captures the README screenshots from a running UptimeHub that has demo
// data (see `make demo`). Usage:
//
//   cd scripts/screenshots && npm ci && npx playwright install chromium
//   BASE_URL=http://localhost:8080 npm run capture
//
// Set GRAFANA_URL as well to capture the Grafana dashboard (`make demo-grafana`
// serves it on http://localhost:3001).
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

    // One service, reached from the list like a user would
    await page.goto(`${BASE_URL}/admin/services`);
    await page.getByRole('link', { name: 'Product Search' }).click();
    await settle(page, 'Failed checks');
    await page.getByRole('img', { name: /Response time over the last 24 hours/ }).waitFor({ timeout: 30_000 });
    await shot(page, 'admin-service.png', { fullPage: true });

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
    await page.locator('code').evaluateAll((codes) => codes.forEach((c) => { c.textContent = c.textContent.replace(/uhk_[0-9a-f]+/, 'uhk_3f9a1c…'); }));
    await shot(page, 'admin-api-keys.png');

    await page.goto(`${BASE_URL}/admin/settings/status-page`);
    await settle(page, 'Share it');
    await page.locator('input[type="file"]').setInputFiles({
        name: 'logo.svg', mimeType: 'image/svg+xml',
        buffer: Buffer.from('<svg xmlns="http://www.w3.org/2000/svg" width="150" height="40"><circle cx="20" cy="20" r="16" fill="#14b8a6"/><circle cx="32" cy="20" r="16" fill="#5eead4" fill-opacity=".7"/><text x="58" y="27" font-family="sans-serif" font-size="21" font-weight="700" fill="#fff">Northsea</text></svg>'),
    });
    await settle(page, 'Saved.');
    await page.locator('input[name="title"]').fill('Northsea Shop');
    await page.locator('textarea[name="description"]').fill('How our shop and its services are doing right now.');
    await page.locator('input[name="homepage"]').fill('https://shop.example.com');
    await page.locator('input[type="color"]').fill('#14b8a6');
    const saved = page.waitForResponse((r) => r.url().endsWith('/api/admin/site') && r.ok());
    await page.getByRole('button', { name: 'Save', exact: true }).click();
    await saved;
    await settle(page, 'Saved.');
    await shot(page, 'admin-status-page.png', { fullPage: true });
    await page.goto(`${BASE_URL}/`);
    await page.getByRole('heading', { name: 'Northsea Shop' }).waitFor({ timeout: 30_000 });
    await settle(page, 'Product Search');
    await shot(page, 'status-page-branded.png');

    await capturePhone(await context.storageState());

    if (GRAFANA_URL) {
        // Fixed times: the history ends when the workflow made it
        const now = Date.now();
        await page.setViewportSize({ width: 1600, height: 1440 });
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
    const pages = [
        { path: '/', wait: 'Product Search' },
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
    const sheet = await browser.newPage({ viewport: { width: 1280, height: 860 }, deviceScaleFactor: 1 });
    const files = ['phone-dashboard.png', 'phone-services.png', 'phone-incidents.png'];
    const html = path.join(OUT_DIR, '_phones.html');
    await writeFile(html, `<body style="margin:0;height:860px;display:flex;gap:40px;justify-content:center;align-items:center;background:#0b1120">
        ${files.map((f) => `<img src="${f}" style="width:370px;border-radius:32px;border:1px solid #334155">`).join('')}</body>`);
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
