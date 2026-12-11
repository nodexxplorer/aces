import { test, expect } from '@playwright/test';

test('login page loads without runtime errors', async ({ page }) => {
  const errors: string[] = [];
  page.on('pageerror', (err) => errors.push(err.message));

  await page.goto('/login');
  await expect(page.locator('body')).toBeVisible();
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: /Sign Up/i })).toBeVisible();
  expect(errors).toEqual([]);
});

test('unknown route renders redesigned 404 page', async ({ page }) => {
  await page.goto('/this-route-does-not-exist');
  await expect(page.getByText('404', { exact: true })).toBeVisible();
  await expect(page.getByText("We couldn't find that page")).toBeVisible();
  await expect(page.getByRole('link', { name: /Back to Dashboard/i })).toBeVisible();
});

test('staff portal login route renders', async ({ page }) => {
  await page.goto('/portalsign/login');
  await expect(page.locator('body')).toBeVisible();
  await expect(page.getByRole('button', { name: /sign in/i })).toBeVisible();
});
