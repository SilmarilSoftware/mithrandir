import { render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it } from 'vitest';
import { setSession } from '$lib/session.svelte';
import MessageView from './MessageView.svelte';

const message = (id: string, role: 'user' | 'assistant', text: string) => ({
	id,
	role,
	text,
	toolCalls: null,
	toolResults: null,
	inputTokens: 0,
	outputTokens: 0,
	createdAt: '2026-11-26T07:00:00Z'
});
const messages = [message('m1', 'user', 'Find heist films'), message('m2', 'assistant', 'Here.')];

afterEach(() => setSession(null));

describe('MessageView', () => {
	it('links each of an admin’s turns to its prompt debug page', () => {
		setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
		render(MessageView, { messages, turn: null });

		const links = screen.getAllByRole('link', { name: 'Debug' });
		expect(links).toHaveLength(1);
		expect(links[0]).toHaveAttribute('href', '/settings/debug/turns/m1');
		expect(within(screen.getByRole('listitem', { name: 'You' })).getByRole('link')).toBe(links[0]);
	});

	it('shows no debug link to a member', () => {
		setSession({ id: 'u2', username: 'sam', displayName: '', role: 'member' }, 'tok');
		render(MessageView, { messages, turn: null });

		expect(screen.queryByRole('link', { name: 'Debug' })).not.toBeInTheDocument();
	});
});
