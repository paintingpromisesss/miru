const assert = require('node:assert/strict');

// Run using the existing authenticated local browser fixture; no real source
// or router is touched. These clients exercise the actual page and controls.
module.exports = async function checkCatalogCache(page, base, catalog) {
  const snapshot = {...catalog(), warning:'Catalog refresh failed', loaded_at:'2026-12-10T09:30:45Z', stale:true};
  let reads = 0;
  let cold = false;
  await page.route('**/api/catalog?*', async route => {
    reads++;
    if (cold) return route.fulfill({status:502, json:{error:'Catalog refresh failed'}});
    return route.fulfill({json:snapshot});
  });
  const open = page.waitForResponse(r => r.url().startsWith(base+'/api/catalog?'));
  await page.getByRole('button',{name:'+ Add ruleset', exact:true}).click();
  await open;
  const notice = page.locator('#catalog-cache-notice');
  await notice.waitFor({timeout:2500});
  assert.match(await notice.innerText(),/Catalog refresh failed/);
  assert.match(await notice.innerText(),/2026-12-10T09:30:45Z/);
  await page.locator('#cat-tbody').getByText('spotify-domain',{exact:true}).waitFor();
  // No cached list for the *new* source: the old source's timestamp and
  // objects must not bleed through even though its refresh failed.
  cold = true;
  const failed = page.waitForResponse(r => r.url().includes('source=metacubex') && r.status()===502);
  await page.locator('#catalog-source').selectOption('metacubex');
  await failed;
  await page.getByText(/^Catalog unavailable:/).waitFor();
  assert.doesNotMatch(await page.locator('#tab-content').innerText(),/2026-12-10T09:30:45Z|spotify-domain/);

  await page.getByRole('button',{name:'Installed',exact:true}).click();
  const before = reads;
  const edit = page.locator('[data-edit-rule="spotify-domain"]');
  const original = await edit.elementHandle();
  await edit.click();
  const localRead = page.waitForResponse(r=>r.url().endsWith('/api/local') && r.status()===200);
  await page.locator('#modal-edit-save').click();
  await localRead;
  // Wait for this save's actual DOM refresh before checking the request count.
  await page.locator('#modal-container').waitFor({state:'hidden'});
  await page.waitForFunction(old=>!old.isConnected,original);
  await original.dispose();
  assert.equal(reads,before,'off-tab rule edit requested catalog data');
  await page.unroute('**/api/catalog?*');
  console.log('Catalog stale timestamp, cold failure and off-tab CRUD passed');
};
