import { test, expect } from '@playwright/test';
import { dismissOnboarding } from './helpers';

const username = process.env.E2E_STAFF_USERNAME;
const password = process.env.E2E_STAFF_PASSWORD;

test.describe('Role access', () => {
	test.skip(!username || !password, 'E2E_STAFF_USERNAME/E2E_STAFF_PASSWORD are required');

	test('staff does not see admin navigation', async ({ page }) => {
		await page.goto('/login');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('/', { timeout: 10000 });
		await dismissOnboarding(page);
		await expect(page.locator('a[href="/users"]')).toHaveCount(0);
		await expect(page.locator('a[href="/settings"]')).toHaveCount(0);
	});
});
