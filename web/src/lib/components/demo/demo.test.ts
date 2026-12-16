import { fireEvent, render, screen } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, describe, expect, it } from 'vitest';
import { demoRefusal, projectURL, showDemoRefusal } from '#lib/demo.svelte.ts';
import DemoBanner from './DemoBanner.svelte';
import DemoRefusal from './DemoRefusal.svelte';

afterEach(() => {
	demoRefusal.open = false;
});

describe('DemoBanner', () => {
	const demo = (resetsAt: string) => ({ resetsAt, prompts: [] });
	const now = () => new Date('2026-12-16T02:20:30Z');

	it('says when the demo starts afresh and where to get Mithrandir', () => {
		render(DemoBanner, { demo: demo('2026-12-16T03:00:00Z'), now });
		const banner = screen.getByRole('complementary', { name: 'Demo' });
		expect(banner).toHaveTextContent('starts afresh in 40 minutes');
		expect(screen.getByRole('link', { name: 'Get Mithrandir' })).toHaveAttribute(
			'href',
			projectURL
		);
	});

	it('never counts below a minute', () => {
		render(DemoBanner, { demo: demo('2026-12-16T02:20:00Z'), now });
		expect(screen.getByRole('complementary', { name: 'Demo' })).toHaveTextContent(
			'starts afresh in a minute'
		);
	});
});

describe('DemoRefusal', () => {
	it('explains the refusal and closes to keep exploring', async () => {
		render(DemoRefusal);
		showDemoRefusal('demo_mode: this is turned off in the demo');
		await tick();
		const dialog = await screen.findByRole('dialog', { name: "You're in the demo" });
		expect(dialog).toHaveTextContent('This is turned off in the demo.');
		expect(screen.getByRole('link', { name: 'Get Mithrandir' })).toHaveAttribute(
			'href',
			projectURL
		);
		await fireEvent.click(screen.getByRole('button', { name: 'Keep exploring' }));
		expect(demoRefusal.open).toBe(false);
	});
});
