// Smoke test of the live site, as a visitor. Never signs in or pays, so it
// costs nothing. Run after each deploy:
//   cd tools/smoke && npm install && npx playwright install chromium && node smoke.mjs
// BASE_URL defaults to https://amplifly.app. Exit code 1 means something broke.
import { chromium } from 'playwright';

const BASE = process.env.BASE_URL || 'https://amplifly.app';
const fails = [];
const ok = (cond, msg) => { if (!cond) fails.push(msg); console.log((cond ? '  ok   ' : '  FAIL ') + msg); };
const SECRET = /(xai-[A-Za-z0-9]{10,}|\bre_[A-Za-z0-9]{12,}|whsec_|sk_(live|test)|AKIA[0-9A-Z]{16}|client_secret|access_token|refresh_token|ADMIN_TOKEN|SESSION_SECRET)/i;

const browser = await chromium.launch();
for (const [label, viewport] of [['desktop', { width: 1280, height: 900 }], ['phone', { width: 375, height: 812 }]]) {
  console.log(`\n${label}`);
  const page = await browser.newPage({ viewport });
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  page.on('console', m => { if (m.type() === 'error') errors.push(m.text()); });

  for (const path of ['/', '/login', '/sample', '/creators', '/brands', '/privacy', '/terms']) {
    const res = await page.goto(BASE + path, { waitUntil: 'networkidle' });
    ok(res.status() === 200, `${path} loads (${res.status()})`);
    const html = await page.content();
    ok(!SECRET.test(html), `${path} has no secrets in the page`);
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
    ok(!overflow, `${path} doesn't scroll sideways`);
  }

  await page.goto(BASE + '/', { waitUntil: 'networkidle' });
  const text = await page.innerText('body');
  for (const price of ['$7', '$15', '$19', '$39', '$149', '$449']) ok(text.includes(price), `pricing shows ${price}`);

  await page.goto(BASE + '/sample', { waitUntil: 'networkidle' });
  for (const tab of ['Week', 'What worked', 'Next week']) {
    ok(await page.locator('label', { hasText: tab }).count() > 0, `sample report has the ${tab} tab`);
  }
  const nextTab = page.locator('label', { hasText: 'Next week' }).first();
  if (await nextTab.isVisible()) await nextTab.click(); // wide screens show every panel, no tabs
  ok(await page.locator('.pp').count() > 0, 'sample report shows ready-post cards');
  ok(await page.getByText('How X picks what people see').count() > 0, 'sample report shows the algorithm steps');

  ok(errors.length === 0, `no browser errors (${errors.slice(0, 3).join(' | ')})`);
  await page.close();
}

console.log('\nsecurity');
const ctx = await browser.newContext();
const req = ctx.request;
for (const [method, path] of [['POST', '/admin/run'], ['POST', '/admin/plan'], ['GET', '/.env'], ['GET', '/r/doesnotexist'], ['GET', '/c/doesnotexist']]) {
  const r = await req.fetch(BASE + path, { method, maxRedirects: 0 });
  ok(r.status() === 404, `${method} ${path} is hidden (${r.status()})`);
}
for (const path of ['/l/doesnotexist', '/app/launches', '/app/algorithm']) {
  const r = await req.get(BASE + path, { maxRedirects: 0 });
  ok(r.status() >= 300 && r.status() < 400, `${path} needs sign-in (${r.status()})`);
}
const r = await req.get(BASE + '/app', { maxRedirects: 0 });
ok(r.status() >= 300 && r.status() < 400, `/app needs sign-in (${r.status()})`);
const h = (await req.get(BASE + '/')).headers();
ok((h['content-security-policy'] || '').includes("frame-ancestors 'none'"), 'Content-Security-Policy set');
ok((h['strict-transport-security'] || '').includes('max-age'), 'HSTS set');
ok(h['x-frame-options'] === 'DENY', 'X-Frame-Options DENY');
ok(!h['server'], 'Server header hidden');
const csrf = await req.post(BASE + '/app/settings', { form: { niche: 'x' }, headers: { Origin: 'https://evil.example' }, maxRedirects: 0 });
ok(csrf.status() === 403, `cross-site form post blocked (${csrf.status()})`);

await browser.close();
console.log(fails.length ? `\n${fails.length} problem(s)` : '\nall good');
process.exit(fails.length ? 1 : 0);
