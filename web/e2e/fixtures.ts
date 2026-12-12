import { test as base, expect } from '@playwright/test';

export { expect };

// Every spec imports test from here. CI cannot hand back Playwright's traces
// (the network in front of the agents blocks artifact downloads), so when a
// test fails this prints each page still open, where it was and what it
// showed, to the job log.
export const test = base.extend<{ pageStateOnFailure: void; noCspViolations: void }>({
	// The shell's hash-based CSP must hold on every page every spec opens:
	// Chromium logs each blocked script, style or request to the console.
	noCspViolations: [
		async ({ context }, use) => {
			const violations: string[] = [];
			context.on('console', (msg) => {
				if (/Content Security Policy/i.test(msg.text())) violations.push(msg.text());
			});
			await use();
			expect(violations, 'CSP violations').toEqual([]);
		},
		{ auto: true }
	],
	pageStateOnFailure: [
		async ({ context }, use, info) => {
			await use();
			if (info.status === info.expectedStatus) return;
			const contexts = context.browser()?.contexts() ?? [context];
			for (const page of contexts.flatMap((c) => c.pages())) {
				const shown = await page
					.locator('body')
					.ariaSnapshot({ timeout: 2_000 })
					.catch((err: Error) => `(could not read the page: ${err.message})`);
				console.log(`--- ${info.title}: page at ${page.url()}\n${shown}`);
			}
		},
		{ auto: true }
	]
});
