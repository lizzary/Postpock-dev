import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cp, mkdir, rename } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { join } from 'node:path';
import { watchPage, withBackend } from '../test-support/backend.js';

test('Browser opens a second database beside the first, works in both, and finds a way on without the primary one', {
  skip: !(process.env.POSTPOCK_TEST_EXE && process.env.POSTPOCK_BROWSER_TEST), timeout: 100_000,
}, (t) => withBackend(t, async ({ base, dir }) => {
  const { chromium } = createRequire(import.meta.url)('playwright');
  await cp('dist', join(dir, 'frontend'), { recursive: true });
  await mkdir(join(dir, 'Second'));
  const setup = await fetch('/api/setup', { method: 'POST', body: '{}' });
  assert.equal(setup.status, 200);
  await fetch('/api/settings', { method: 'PATCH', body: JSON.stringify({ language: 'en' }) });
  const browser = await chromium.launch({ channel: 'chrome', headless: true });
  const context = await browser.newContext({ locale: 'en', reducedMotion: 'reduce', viewport: { width: 1440, height: 960 } });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  const errors = [];
  watchPage(page, base, errors);
  const top = page.getByRole('dialog').last();
  const click = (name, within = page) => within.getByRole('button', { name, exact: true }).first().click();
  const databases = async () => (await (await fetch('/api/database')).json()).databases;
  const row = (name) => page.locator('[data-id]').filter({ hasText: name });
  /** The books of a database on its shelf, once they are painted, and whose books are on the desk. */
  const books = async (name) => { await row(name).locator('[data-there="true"]').waitFor(); return row(name).locator('[data-volume]').count(); };
  const onDesk = () => page.locator('[data-night] [data-books]').getAttribute('data-books');
  // they are looked after in the settings, and not in the crowded toolbar
  const openDatabases = async () => {
    await click('Settings', page.locator('header'));
    await click('Data and backup');
    await page.getByText('Manage', { exact: true }).first().click();
  };
  try {
    await page.goto(base);
    const window = page.getByRole('dialog', { name: 'Databases', exact: true });
    // on a phone they are among the rest, even if there is only one
    await page.setViewportSize({ width: 390, height: 844 });
    await click('More', page.locator('nav'));
    await click('Databases', top);
    await window.waitFor();
    await page.keyboard.press('Escape');
    await page.setViewportSize({ width: 1440, height: 960 });
    await openDatabases();
    await click('Add a database', window);
    // the picker starts at the first drive. A press beside the way there lets one write the path
    const { programDir } = await (await fetch('/api/info')).json();
    await top.locator('nav + div > div').first().locator('> div').click({ position: { x: 300, y: 12 } });
    await page.keyboard.press('Control+A');
    await page.keyboard.type(programDir);
    await page.keyboard.press('Enter');
    await top.getByText('Second', { exact: true }).click();
    await top.getByText('Starts a new database', { exact: true }).waitFor();
    await click('Select folder', top);
    await row('Second').waitFor();
    const [first, second] = await databases();
    assert.equal(second.available, true);
    assert.equal(await onDesk(), first.id);
    assert.equal(await books('Second'), 1);
    await page.keyboard.press('Escape');

    await click('New custom platform');
    await top.locator('input[data-autofocus]').fill('Zines');
    await click('Create platform', top);
    // the author goes to the database that is chosen, and takes the platform along
    await click('New author');
    await top.locator('input[data-autofocus]').fill('Over there');
    await top.getByRole('button', { name: 'Databases', exact: true }).click();
    await page.getByRole('option', { name: 'Second', exact: true }).click();
    await click('Create author', top);
    await page.getByRole('heading', { name: 'Over there' }).waitFor();
    await page.getByRole('main').getByText('Second', { exact: true }).waitFor();
    const [author] = await (await fetch('/api/authors')).json();
    assert.equal(author.databaseId, second.id);

    // out and in again, while the page goes on
    assert.equal(await page.locator('header').getByRole('button', { name: 'Databases' }).count(), 0);
    await openDatabases();
    await click('Unmount', row('Second'));
    await page.getByText('This author could not be found', { exact: true }).waitFor();
    await click('Undo');
    await page.getByRole('heading', { name: 'Over there' }).waitFor();
    await click('Make primary', row('Second'));
    await click('Make primary', top);
    await page.getByText('“Second” is now the primary database').waitFor();
    assert.equal((await databases())[0].id, second.id);
    assert.equal(await onDesk(), second.id);
    await page.keyboard.press('Escape');

    // its folder goes away: nothing works without it, but the other one can take its place
    await fetch('/api/database/mount/' + first.id, { method: 'DELETE' });
    await fetch('/api/database/mount', { method: 'POST', body: JSON.stringify({ path: first.path }) });
    if (process.platform !== 'win32') {                          // an open database cannot be moved there
      await rename(join(dir, 'Second'), join(dir, 'Away'));
      await page.getByRole('heading', { name: 'The primary database can’t be opened' }).waitFor({ timeout: 12_000 });
      await page.getByRole('button', { name: /data/ }).last().click();
      await page.getByRole('button', { name: 'New author', exact: true }).first().waitFor();
      assert.equal((await databases())[0].id, first.id);
    }
    assert.deepEqual(errors, []);
  } catch (error) {
    console.error(page.url(), await page.locator('body').innerText({ timeout: 1000 }).catch(() => ''), errors.slice(-3));
    throw error;
  } finally {
    await browser.close();
  }
}));
