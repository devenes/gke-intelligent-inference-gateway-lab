import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';

const screenshotDir = path.resolve(
  process.cwd(),
  '../../artifacts/screenshots',
);

test.beforeAll(() => {
  fs.mkdirSync(screenshotDir, { recursive: true });
});

test.describe('GKE Intelligent Inference Gateway Lab E2E', () => {
  test.setTimeout(180000);
  test('completes full task -> LoRA routing -> Model Armor -> benchmark workflow', async ({
    page,
  }) => {
    await page.goto('/');
    await expect(
      page.getByRole('heading', {
        name: 'GKE Intelligent Inference Gateway Lab',
      }),
    ).toBeVisible();

    // 1. Playground: Run News Summarization (xsum-lora)
    await expect(page.getByTestId('view-playground')).toBeVisible();
    await page.getByTestId('submit-inference-btn').click();
    await expect(page.getByTestId('decision-chain-card')).toBeVisible({
      timeout: 60000,
    });
    await expect(page.getByTestId('record-status-pill')).toContainText(
      'completed',
      { timeout: 60000 },
    );
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: path.join(screenshotDir, '01-playground-xsum-lora.png'),
      fullPage: true,
    });

    // 2. Playground: Switch to Receipt Extraction (receipt-extractor)
    await page.getByTestId('select-task').selectOption('receipt_extraction');
    await page.getByTestId('submit-inference-btn').click();
    await expect(page.getByTestId('decision-chain-card')).toContainText(
      'receipt-extractor',
      { timeout: 60000 },
    );

    // 3. Playground: Negative Test — Unapproved Adapter Rejected with 400
    await page
      .getByTestId('select-model')
      .selectOption('unapproved-adapter-xyz');
    await page.getByTestId('submit-inference-btn').click();
    await expect(page.getByTestId('infer-error-box')).toBeVisible();
    await expect(page.getByTestId('infer-error-box')).toContainText(
      'allowlist',
    );

    // 4. Live Routing Explorer Tab
    await page.getByTestId('nav-tab-routing').click();
    await expect(page.getByTestId('view-routing')).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: path.join(screenshotDir, '02-live-routing-explorer.png'),
      fullPage: true,
    });

    // 5. Adapter Explorer Tab
    await page.getByTestId('nav-tab-adapters').click();
    await expect(page.getByTestId('view-adapters')).toBeVisible();
    await expect(page.getByTestId('adapter-card-xsum-lora')).toBeVisible();
    await expect(
      page.getByTestId('adapter-card-receipt-extractor'),
    ).toBeVisible();
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: path.join(screenshotDir, '03-adapter-explorer.png'),
      fullPage: true,
    });

    // 6. Security Inspector Tab — Run prompt injection (input block) & response-body URI test (output block)
    await page.getByTestId('nav-tab-security').click();
    await expect(page.getByTestId('view-security')).toBeVisible();
    await page.getByTestId('run-security-prompt-injection-jailbreak').click();
    await expect(
      page.getByTestId('run-security-prompt-injection-jailbreak'),
    ).toHaveText('Test Scenario', { timeout: 60000 });
    await page.getByTestId('run-security-response-malicious-uri').click();
    await expect(
      page.getByTestId('run-security-response-malicious-uri'),
    ).toHaveText('Test Scenario', { timeout: 60000 });
    await expect(
      page.getByTestId('security-row-response-malicious-uri'),
    ).toContainText('blocked_output (HTTP 403)', { timeout: 60000 });
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: path.join(screenshotDir, '04-security-inspector.png'),
      fullPage: true,
    });

    // 7. Experiments Tab — Run benchmark experiment
    await page.getByTestId('nav-tab-experiments').click();
    await expect(page.getByTestId('view-experiments')).toBeVisible();
    await page
      .getByTestId('select-experiment-type')
      .selectOption('security_matrix');
    await page.getByTestId('run-experiment-btn').click();
    await expect(
      page.locator('[data-testid^="experiment-report-"]').first(),
    ).toBeVisible({ timeout: 90000 });
    await page.evaluate(() => window.scrollTo(0, 0));
    await page.screenshot({
      path: path.join(screenshotDir, '05-experiments-benchmarks.png'),
      fullPage: true,
    });
  });
});
