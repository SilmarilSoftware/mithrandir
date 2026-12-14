const { chromium } = require('playwright');
const base = 'http://localhost:5199/mockup-chat-models';
const out = process.argv[2] || '/tmp/shots';
const only = process.argv[3] ? new RegExp(process.argv[3]) : null;
const views = [
  // name, query, phone?
  ['admin-a', 'v=admin-a&add=1'],
  ['admin-b', 'v=admin-b'],
  ['chat-a-welcome', 'v=chat-a'],
  ['chat-a-menu', 'v=chat-a&state=menu'],
  ['chat-a-convo', 'v=chat-a&state=convo'],
  ['chat-a-convomenu', 'v=chat-a&state=convomenu'],
  ['chat-b-welcome', 'v=chat-b'],
  ['chat-b-menu', 'v=chat-b&state=menu'],
  ['chat-b-convo', 'v=chat-b&state=convo'],
  ['chat-b-convomenu', 'v=chat-b&state=convomenu'],
];
(async () => {
  const browser = await chromium.launch();
  for (const theme of ['dark', 'light']) {
    for (const device of ['desktop', 'phone']) {
      const ctx = await browser.newContext(device === 'desktop'
        ? { viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2 }
        : { viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true });
      await ctx.addInitScript((t) => localStorage.setItem('mithrandir.theme', t), theme);
      const page = await ctx.newPage();
      for (const [name, query] of views) {
        const file = `${out}/${name}-${device}-${theme}.png`;
        if (only && !only.test(`${name}-${device}-${theme}`)) continue;
        await page.goto(`${base}?${query}`, { waitUntil: 'networkidle' });
        await page.evaluate(() => document.fonts.ready);
        await page.waitForTimeout(300);
        if (device === 'phone' && name.startsWith('admin')) await page.addStyleTag({ content: 'nav[aria-label=Tabs]{display:none!important}' });
        const full = name.startsWith('admin');
        await page.screenshot({ path: file, fullPage: full });
        console.log(file);
      }
      await ctx.close();
    }
  }
  await browser.close();
})();
