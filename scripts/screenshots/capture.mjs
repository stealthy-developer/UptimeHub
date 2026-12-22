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
import { copyFile, mkdir, rm } from 'node:fs/promises';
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
