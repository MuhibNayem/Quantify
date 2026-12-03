import { test, expect } from '@playwright/test';
import { dismissOnboarding } from './helpers';

const username = process.env.E2E_USERNAME;
const password = process.env.E2E_PASSWORD;
const hasUser = Boolean(username && password);

test.describe('Authentication', () => {
	test('login page renders correctly', async ({ page }) => {
		await page.goto('/login');
		await expect(page.locator('text=Welcome Back')).toBeVisible();
		await expect(page.locator('input#username')).toBeVisible();
		await expect(page.locator('input#password')).toBeVisible();
	});

	test('shows validation errors for empty login form', async ({ page }) => {
		await page.goto('/login');
		await page.waitForLoadState('networkidle');
		await page.click('button[type="submit"]');
		await expect(page.locator('text=Username and password are required')).toBeVisible({ timeout: 10000 });
	});

	test('login with invalid credentials shows error', async ({ page }) => {
		await page.goto('/login');
		await page.fill('#username', 'nonexistent_user');
		await page.fill('#password', 'wrongpassword');
		await page.click('button[type="submit"]');
		await expect(page.locator('.sonner-toast, [data-sonner-toast]')).toBeVisible({ timeout: 10000 });
	});

	test('successful login redirects to dashboard', async ({ page }) => {
		test.skip(!hasUser, 'E2E_USERNAME/E2E_PASSWORD are required');
		await page.goto('/login');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('/', { timeout: 10000 });
		expect(page.url()).toContain('/');
	});

	test('protected route redirects with returnTo', async ({ page }) => {
		await page.goto('/catalog');
		await page.waitForURL('**/login?returnTo=*', { timeout: 10000 });
		expect(page.url()).toContain('returnTo=%2Fcatalog');
	});

	test('login honors returnTo', async ({ page }) => {
		test.skip(!hasUser, 'E2E_USERNAME/E2E_PASSWORD are required');
		await page.goto('/login?returnTo=%2Fcatalog');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('**/catalog', { timeout: 10000 });
	});

	test('browser storage contains no bearer tokens', async ({ page }) => {
		test.skip(!hasUser, 'E2E_USERNAME/E2E_PASSWORD are required');
		await page.goto('/login');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('/', { timeout: 10000 });
		const keys = await page.evaluate(() => Object.keys(localStorage));
		expect(keys).not.toContain('accessToken');
		expect(keys).not.toContain('refreshToken');
		expect(keys).not.toContain('idToken');
	});

	test('expired session redirects to login', async ({ page, context }) => {
		test.skip(!hasUser, 'E2E_USERNAME/E2E_PASSWORD are required');
		await page.goto('/login');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('/', { timeout: 10000 });
		await dismissOnboarding(page);
		await context.clearCookies();
		await page.goto('/catalog').catch(() => undefined);
		await page.waitForURL(/\/login\?returnTo=/, { timeout: 10000 });
	});

	test('logout clears session and redirects to login', async ({ page }) => {
		test.skip(!hasUser, 'E2E_USERNAME/E2E_PASSWORD are required');
		await page.goto('/login');
		await page.fill('#username', username!);
		await page.fill('#password', password!);
		await page.click('button[type="submit"]');
		await page.waitForURL('/', { timeout: 10000 });
		await dismissOnboarding(page);

		await page.locator('[aria-label="Sign out"]').first().click();
		await page.waitForURL('**/login', { timeout: 10000 });
		expect(page.url()).toContain('/login');
	});

	test('register page collects identity without a password', async ({ page }) => {
		await page.goto('/register');
		await expect(page.locator('text=Create Account')).toBeVisible();
		await expect(page.locator('input#username')).toBeVisible();
		await expect(page.locator('input#password')).toHaveCount(0);
		await expect(page.locator('text=verification email')).toBeVisible();
	});

	test('login page has link to register', async ({ page }) => {
		await page.goto('/login');
		const registerLink = page.locator('a[href="/register"]');
		await expect(registerLink).toBeVisible();
		await registerLink.click();
		await page.waitForURL('**/register');
	});
});
