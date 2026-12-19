import { chromium } from '../apps/dashboard/node_modules/playwright-core/index.mjs';

const baseURL = process.env.AIGW_BASE_URL;
const adminToken = process.env.AIGW_ADMIN_TOKEN;
if (!baseURL || !adminToken) {
  console.error('AIGW_BASE_URL and AIGW_ADMIN_TOKEN are required');
  process.exit(2);
}

function log(msg) { console.log(`[dashboard-e2e] ${msg}`); }
async function text(page, sel) { return (await page.textContent(sel)) || ''; }

const browser = await chromium.launch({
  executablePath: process.env.CHROME_PATH || 'google-chrome',
  headless: true,
  args: ['--no-sandbox', '--disable-gpu'],
});
const context = await browser.newContext();
const page = await context.newPage();
page.setDefaultTimeout(15000);

try {
  log('open dashboard');
  await page.goto(baseURL + '/dashboard/', { waitUntil: 'networkidle' });
  await page.getByRole('heading', { name: 'Admin login' }).waitFor();
  log('login');
  await page.getByLabel('Admin token').fill(adminToken);
  await page.getByRole('button', { name: 'Log in' }).click();
  await page.getByText('Logged in.').waitFor();

  log('create project');
  await page.getByRole('button', { name: 'Projects' }).click();
  await page.getByLabel('Project ID').fill('proj_e2e');
  await page.getByLabel('Name').fill('E2E Project');
  await page.getByRole('button', { name: 'Create project' }).click();
  await page.getByText('Project created.').waitFor();
  await page.getByText('proj_e2e').waitFor();

  log('create key');
  await page.getByRole('button', { name: 'Keys' }).click();
  await page.getByLabel('Project ID').fill('proj_e2e');
  await page.getByLabel('Key name').fill('e2e-key');
  await page.getByRole('button', { name: 'Create key' }).click();
  await page.getByText('API key created.').waitFor();
  const secretBox = page.locator('code').first();
  await secretBox.waitFor();
  const secret = (await secretBox.textContent() || '').trim();
  if (!secret.startsWith('aigw_')) throw new Error('expected generated key secret, got: ' + secret);
  log('created key secret prefix ok');

  // Generate usage via API using the created key.
  log('generate usage via API');
  const chatResp = await fetch(baseURL + '/v1/chat/completions', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', 'Authorization': `Bearer ${secret}` },
    body: JSON.stringify({ model: 'default', messages: [{ role: 'user', content: 'hello from e2e' }] }),
  });
  const chatBody = await chatResp.text();
  if (!chatResp.ok) throw new Error('chat failed: ' + chatResp.status + ' ' + chatBody);
  const chatJson = JSON.parse(chatBody);
  const requestId = chatResp.headers.get('x-request-id') || chatJson.id;
  if (!requestId) throw new Error('missing request id');
  log('chat ok request_id=' + requestId);

  log('revoke key');
  page.once('dialog', d => d.accept());
  await page.getByRole('button', { name: 'Revoke' }).first().click();
  await page.getByText('Key revoked.').waitFor();
  await page.getByText('revoked', { exact: true }).first().waitFor();

  log('verify usage');
  await page.getByRole('button', { name: 'Usage' }).click();
  await page.getByRole('button', { name: 'Refresh' }).click();
  await page.getByText(requestId).waitFor();
  await page.getByText('mock / mock-model').first().waitFor();

  log('verify trace');
  await page.getByRole('button', { name: 'Traces' }).click();
  await page.getByLabel('Request ID').fill(requestId);
  await page.getByRole('button', { name: 'Load trace' }).click();
  await page.getByText('Trace loaded.').waitFor();
  const tracePre = page.locator('pre').last();
  const traceText = await tracePre.textContent();
  if (!traceText || !traceText.includes(requestId)) throw new Error('trace not rendered');
  if (!traceText.includes('proj_e2e')) throw new Error('trace missing project');

  log('verify audit');
  await page.getByRole('button', { name: 'Audit' }).click();
  await page.getByRole('button', { name: 'Refresh' }).click();
  await page.getByText('key.create').first().waitFor();
  await page.getByText('key.revoke').first().waitFor();
  await page.getByText('project.create').first().waitFor();

  log('ok');
} finally {
  await context.close();
  await browser.close();
}
