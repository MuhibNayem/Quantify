import type { Page } from '@playwright/test';

export async function dismissOnboarding(page: Page) {
	const skip = page.getByRole('button', { name: 'Skip' });
	if (await skip.isVisible({ timeout: 1500 }).catch(() => false)) {
		await skip.click();
	}
}
