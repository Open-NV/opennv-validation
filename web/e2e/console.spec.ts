import { expect, test } from '@playwright/test';

async function openPrimaryRoute(page: import('@playwright/test').Page, link: string, heading: string) {
  const menu = page.getByRole('button', { name: 'Open navigation' });
  if (await menu.isVisible()) await menu.click();
  await page.getByRole('link', { name: link }).click();
  await expect(page.getByRole('heading', { name: heading, exact: true }).first()).toBeVisible();
}

test('shell reports observed demo state and every primary route is reachable', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
  await expect(page.getByText('DEMO', { exact: true })).toBeVisible();
  await expect(page.getByText('Synthetic demo data · not production evidence')).toHaveCount(1);
  await expect(page.getByText('Synthetic demo dashboard')).toBeVisible();
  await expect(page.getByText('UAT', { exact: true })).toHaveCount(0);
  await expect(page.getByText('Network Engineering Lab', { exact: true })).toHaveCount(0);
  for (const [link, heading] of [
    ['Devices', 'Devices'], ['Command Runner', 'Command Runner'], ['Validations', 'Validation Catalog'],
    ['Runs & History', 'Runs & History'], ['OutputFSM Studio', 'OutputFSM Studio'], ['Repositories', 'Repositories'], ['Settings', 'Settings'],
  ] as const) await openPrimaryRoute(page, link, heading);
});

test('global command search supports Enter, arrows, Escape, and theme toggles', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Search pages and actions' }).click();
  const search = page.getByRole('textbox', { name: 'Search pages and actions' });
  await search.fill('emulated');
  await search.press('Enter');
  await expect(page.getByRole('heading', { name: 'OutputFSM Studio' })).toBeVisible();
  await page.getByRole('button', { name: 'Use dark theme' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(page.locator('.logo--dark')).toBeVisible();
  await page.getByRole('button', { name: 'Use light theme' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.keyboard.press(process.platform === 'darwin' ? 'Meta+K' : 'Control+K');
  const keyboardSearch = page.getByRole('textbox', { name: 'Search pages and actions' });
  await keyboardSearch.press('ArrowDown');
  await keyboardSearch.press('Enter');
  await expect(page.getByRole('heading', { name: 'Command Runner' })).toBeVisible();
  await page.keyboard.press(process.platform === 'darwin' ? 'Meta+K' : 'Control+K');
  await expect(page.getByRole('dialog', { name: 'Search OpenNV' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Search OpenNV' })).not.toBeVisible();
});

test('command runner filters catalog, preserves order, and queues only synthetic emulation', async ({ page }) => {
  await page.goto('/commands');
  await expect(page.getByText('Resolved targets')).toBeVisible();
  await page.getByRole('button', { name: /Continue to commands/ }).click();
  await expect(page.getByText('Execution order')).toBeVisible();

  const search = page.getByRole('textbox', { name: 'Search command catalog' });
  await search.fill('bgp');
  await expect(page.getByText('show bgp summary', { exact: true })).toBeVisible();
  await page.getByRole('checkbox', { name: /Select show bgp summary/ }).check();
  await search.fill('no-such-command');
  await expect(page.getByText('No catalog commands match')).toBeVisible();
  await expect(page.getByText('2 selected')).toBeVisible();
  await page.getByRole('button', { name: 'Clear command filters' }).click();
  await page.getByRole('combobox', { name: 'Filter command catalog by platform' }).selectOption('cisco_iosxe');
  await expect(page.getByText(/of 12 commands/)).toBeVisible();
  await expect(page.getByText(/Catalog advertised for all 1 resolved target platform/).first()).toBeVisible();

  await page.getByRole('button', { name: /Continue to execution/ }).click();
  await expect(page.getByRole('button', { name: /Real network · unavailable/ })).toBeDisabled();
  await page.getByRole('button', { name: /^Emulated/ }).click();
  await page.getByRole('button', { name: /Continue to review/ }).click();
  await expect(page.getByRole('heading', { name: 'Resolved impact' })).toBeVisible();
  const impact = page.locator('.impact-grid');
  await expect(impact).toContainText('3target devices');
  await expect(impact).toContainText('2ordered commands');
  await expect(impact).toContainText('6target-command tasks');
  await page.getByRole('checkbox', { name: /I reviewed the resolved target count/ }).check();
  await page.getByRole('button', { name: 'Queue run' }).click();
  await expect(page.getByRole('heading', { name: /\[Demo\] Manual network health collection/ })).toBeVisible();
  await expect(page.locator('.page-heading .status--warning').filter({ hasText: 'synthetic demo' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Synthetic task evidence' })).toBeVisible();
});

test('inventory filtering, selection, advanced logic, and details drawer work', async ({ page }) => {
  await page.goto('/inventory');
  await page.getByRole('button', { name: /Advanced logic/ }).click();
  await expect(page.getByRole('heading', { name: 'Advanced selector builder' })).toBeVisible();
  await page.getByRole('button', { name: 'Close builder' }).click();
  await page.getByRole('textbox', { name: 'Filter devices' }).fill('ams-adc');
  const row = page.getByRole('row', { name: /ams-adc-03/ });
  await expect(row.getByText('Citrix ADC')).toBeVisible();
  await row.getByRole('checkbox', { name: 'Select ams-adc-03' }).check();
  await row.getByText('ams-adc-03', { exact: true }).click();
  const drawer = page.getByRole('complementary', { name: /ams-adc-03 details/ });
  await expect(drawer).toBeVisible();
  await expect(drawer.getByText(/image reported|image missing/)).toBeVisible();
  await drawer.getByRole('button', { name: 'Close device details' }).click();
  await expect(drawer).not.toBeVisible();
  await page.getByRole('button', { name: 'Run commands for 1 selected' }).click();
  await expect(page.getByRole('heading', { name: 'Command Runner' })).toBeVisible();
  await expect(page.locator('.sticky-summary .hero-number')).toHaveText('1');
  await expect(page.getByRole('combobox', { name: 'Condition field' })).toHaveValue('name');
  await expect(page.getByRole('combobox', { name: 'Condition field' }).locator('option:checked')).toHaveText('Device name');
  await expect(page.getByRole('textbox', { name: 'Condition value' })).toHaveValue('ams-adc-03');
});

test('device drawer hands an unselected device to an exact command selector', async ({ page }) => {
  await page.goto('/inventory');
  await page.getByRole('textbox', { name: 'Filter devices' }).fill('lon-edge-08');
  await page.getByText('lon-edge-08', { exact: true }).click();
  const drawer = page.getByRole('complementary', { name: /lon-edge-08 details/ });
  await drawer.getByRole('button', { name: 'Run commands for this device' }).click();
  await expect(page.getByRole('heading', { name: 'Command Runner' })).toBeVisible();
  await expect(page.locator('.sticky-summary .hero-number')).toHaveText('1');
  await expect(page.getByRole('combobox', { name: 'Condition field' })).toHaveValue('name');
  await expect(page.getByRole('combobox', { name: 'Condition field' }).locator('option:checked')).toHaveText('Device name');
  await expect(page.getByRole('textbox', { name: 'Condition value' })).toHaveValue('lon-edge-08');
});

test('emulator definition controls render explicitly synthetic evidence', async ({ page }) => {
  await page.goto('/emulator');
  await page.getByRole('combobox', { name: 'Filter OutputFSM definitions by platform' }).selectOption('juniper_junos');
  await expect(page.getByText('1 of 8 definitions')).toBeVisible();
  await expect(page.locator('.editor-title').getByText('juniper_junos')).toBeVisible();
  await page.getByRole('textbox', { name: 'Search OutputFSM definitions' }).fill('no-such-definition');
  await expect(page.getByText('No definitions match')).toBeVisible();
  await page.getByRole('button', { name: 'Clear filters' }).click();
  await expect(page.getByText('8 of 8 definitions')).toBeVisible();
  await page.getByRole('tab', { name: 'Processor summary' }).click();
  await expect(page.getByRole('textbox', { name: 'processor viewer' })).toBeVisible();
  await page.getByRole('tab', { name: 'Template summary' }).click();
  await expect(page.getByRole('textbox', { name: 'template viewer' })).toBeVisible();
  await page.getByRole('button', { name: /Render output/ }).click();
  await expect(page.getByText('Rendered', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Structured synthetic evidence' })).toBeVisible();
  await expect(page.getByText(/not a raw-output parser round trip/)).toBeVisible();
  await page.getByRole('button', { name: 'Show whitespace' }).click();
  await expect(page.getByRole('button', { name: 'Hide whitespace' })).toBeVisible();
  await page.getByRole('button', { name: 'Refresh pack' }).click();
  await expect(page.getByRole('heading', { name: 'OutputFSM Studio' })).toBeVisible();
});

test('validation catalog exposes checks and queues a labeled synthetic suite run', async ({ page }) => {
  await page.goto('/validations');
  await page.getByRole('textbox', { name: 'Search validation catalog' }).fill('Campus Readiness');
  await page.getByText('Campus Readiness', { exact: true }).first().click();
  await page.getByRole('tab', { name: /Checks/ }).click();
  await expect(page.getByText('Check details unavailable')).toBeVisible();
  await page.getByRole('button', { name: 'Run suite' }).click();
  const dialog = page.getByRole('dialog', { name: /Run Campus Readiness/ });
  await expect(dialog.getByRole('button', { name: /real · unavailable/ })).toBeDisabled();
  await dialog.getByRole('button', { name: 'Resolve and queue' }).click();
  await expect(page.getByRole('heading', { name: /\[Demo\] Campus Readiness — manual run/ })).toBeVisible();
  await expect(page.locator('.page-heading .status--warning').filter({ hasText: 'synthetic demo' })).toBeVisible();
});

test('run history labels synthetic records and evidence drawer actions work', async ({ page }) => {
  await page.goto('/runs');
  await expect(page.getByText('Synthetic demo evidence')).toBeVisible();
  await page.getByRole('textbox', { name: 'Search runs' }).fill('Global core health');
  await page.getByText('[Demo] Global core health', { exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Synthetic task evidence' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Synthetic demo timeline' })).toBeVisible();
  const evidenceTable = page.locator('.findings-panel table');
  await evidenceTable.locator('tbody tr').first().click();
  const drawer = page.getByRole('complementary', { name: /evidence/ });
  await expect(drawer.getByText(/Synthetic demo result · not persisted/)).toBeVisible();
  await drawer.getByRole('button', { name: 'Raw CLI' }).click();
  await expect(drawer.getByText(/synthetic demo output/)).toBeVisible();
  await drawer.getByRole('button', { name: 'Lineage' }).click();
  await expect(drawer.getByText(/synthetic demo; not persisted/)).toBeVisible();
  await drawer.getByRole('button', { name: 'Close evidence' }).click();
  await page.getByRole('button', { name: 'Cancel run' }).click();
  const cancelDialog = page.getByRole('dialog', { name: 'Cancel this run?' });
  await cancelDialog.getByRole('button', { name: 'Keep running' }).click();
  await expect(cancelDialog).not.toBeVisible();
});

test('repository demo protections and settings tabs are interactive and honest', async ({ page }) => {
  await page.goto('/repositories');
  await expect(page.getByText('Synthetic demo repository view')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Sync all' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Connect repository' })).toBeDisabled();
  await page.getByRole('textbox', { name: 'Search repositories' }).fill('outputfsm');
  await expect(page.getByRole('heading', { name: 'open-nv/outputfsm-packs' })).toBeVisible();

  await page.goto('/settings');
  await expect(page.getByText('Synthetic demo mode')).toBeVisible();
  for (const [tab, expected] of [
    ['Execution', 'Implemented admission limits'], ['Integrations', 'Not implemented in this release'],
    ['Security', 'Secret boundaries'], ['Retention', 'Evidence lifecycle'], ['General', 'Console build configuration'],
  ] as const) {
    await page.getByRole('button', { name: tab, exact: true }).click();
    await expect(page.getByRole('heading', { name: expected })).toBeVisible();
  }
  await page.getByRole('button', { name: 'Test API connection' }).click();
  await expect(page.getByText('Synthetic demo mode')).toBeVisible();
});

test('mobile navigation opens and closes onto the selected screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto('/');
  await page.getByRole('button', { name: 'Open navigation' }).click();
  await page.getByRole('link', { name: 'Repositories' }).click();
  await expect(page.getByRole('heading', { name: 'Repositories' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Open navigation' })).toBeVisible();
});
