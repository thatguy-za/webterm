// The offline copy of saved credentials. Browsers only encrypt and run service workers on HTTPS or localhost, so
// this forwards localhost:3000 to the app, and closing the forwarder is the server going away.
const net = require('net');
const { chromium } = require('playwright');
const OUT = process.env.OUT || '/work/out';
const PASS = 'a long offline passphrase';

const sockets = new Set();
const forwarder = net.createServer(client => {
  const up = net.connect(3000, 'webterm');
  for (const s of [client, up]) { sockets.add(s); s.on('close', () => sockets.delete(s)); s.on('error', () => { client.destroy(); up.destroy(); }); }
  client.pipe(up).pipe(client);
});

(async () => {
  await new Promise(done => forwarder.listen(3000, '127.0.0.1', done));
  const browser = await chromium.launch();
  const ctx = await browser.newContext({ baseURL: 'http://localhost:3000', viewport: { width: 390, height: 844 }, permissions: ['clipboard-read', 'clipboard-write'] });
  const page = await ctx.newPage();
  const errors = [];
  page.on('pageerror', e => errors.push(e.message));
  const dlg = () => page.locator('dialog[open]');
  const closed = () => page.waitForSelector('dialog[open]', { state: 'detached' });
  const post = (path, body) => page.evaluate(([p, b]) => api('POST', p, b), [path, body]);
  const accessible = async what => {
    await page.waitForTimeout(450);
    if (!await page.evaluate(() => !!window.axe)) await page.evaluate(require('axe-core').source);
    const found = await page.evaluate(async () => (await axe.run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa'] })).violations.map(v => v.id));
    if (found.length) throw new Error(`accessibility, ${what}: ${found.join(', ')}`);
    await page.screenshot({ path: `${OUT}/offline-${what}.png` });
  };
  const openSecurity = () => page.evaluate(() => { settingsTab = 'security'; showView('settings'); renderSettings(); });

  await page.goto('/');
  await page.fill('input[name=username]', 'owner');
  await page.fill('input[name=password]', 'test-password-1234');
  await page.fill('input[name=confirm]', 'test-password-1234');
  await page.click('button:has-text("Create account")');
  await page.check('input[name=saved]');
  await page.click('button:has-text("Continue")');
  await page.waitForSelector('#shell');
  await post('/identities/generate', { name: 'laptop', kind: 'ed25519' });
  await post('/hosts', { name: 'pi', address: '10.0.0.2', port: 22, username: 'pi', auth: 'password', password: 'host-secret-42', protocol: 'ssh' });
  await post('/admin/offline-copy', { enabled: true });
  await page.reload(); await page.waitForSelector('#shell');
  await page.evaluate(() => navigator.serviceWorker.ready);

  await openSecurity();
  await page.click('#off-save');
  await dlg().locator('input[name=password]').fill('test-password-1234');
  await dlg().locator('input[name=passphrase]').fill(PASS);
  await dlg().locator('input[name=confirm]').fill(PASS);
  await accessible('save');
  await dlg().locator('button.primary').click();
  await closed();
  await page.waitForSelector('#off-open');
  await accessible('settings');
  const stored = await page.evaluate(() => localStorage.getItem('wt_offline'));
  if (/host-secret-42|PRIVATE KEY|10\.0\.0\.2/.test(stored)) throw new Error('the stored copy is readable');
  console.log('ok   a copy is saved, encrypted');

  forwarder.close(); sockets.forEach(s => s.destroy());
  await page.reload();
  await page.waitForSelector('text=Can’t reach the server');
  await page.click('#offline');
  await dlg().locator('input[name=passphrase]').fill('not the passphrase');
  await dlg().locator('button.primary').click();
  await page.waitForSelector('text=Wrong passphrase.');
  await dlg().locator('input[name=passphrase]').fill(PASS);
  await dlg().locator('button.primary').click();
  await page.waitForSelector('text=Copy private key');
  await accessible('list');
  const link = await dlg().locator('button:has-text("Open in SSH app")').getAttribute('data-ssh');
  if (link !== 'ssh://pi@10.0.0.2:22') throw new Error('wrong SSH link: ' + link);
  await dlg().locator('button:has-text("Copy password")').click();
  if (await page.evaluate(() => navigator.clipboard.readText()) !== 'host-secret-42') throw new Error('the password was not copied');
  console.log('ok   opens with the server gone, and copies a password');

  await new Promise(done => forwarder.listen(3000, '127.0.0.1', done));
  await page.reload(); await page.waitForSelector('#shell');
  await page.evaluate(() => signOut());
  await page.waitForSelector('button:has-text("Sign in")');
  if (await page.evaluate(() => localStorage.getItem('wt_offline'))) throw new Error('signing out kept the copy');
  console.log('ok   signing out deletes the copy');

  if (errors.length) throw new Error('page errors: ' + errors.join(' | '));
  await browser.close();
  process.exit(0);
})().catch(e => { console.log('FAIL offline copy: ' + e.message.split('\n').slice(0, 3).join(' ')); process.exit(1); });
