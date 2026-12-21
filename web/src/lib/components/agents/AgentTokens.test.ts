import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '#lib/testing/fetch.ts';
import AgentTokens from './AgentTokens.svelte';

afterEach(() => vi.unstubAllGlobals());

const endpoint = 'http://mithrandir.lan:8080/mcp';
const now = () => new Date('2026-12-20T12:00:00Z');
const laptop = {
	id: 't1',
	name: 'Claude Code on my laptop',
	createdAt: '2026-12-18T12:00:00Z',
	lastUsedAt: '2026-12-20T11:58:00Z'
};

const show = (tokens: (typeof laptop | Omit<typeof laptop, 'lastUsedAt'>)[]) =>
	render(AgentTokens, { tokens: tokens as never, endpoint, now });

describe('Agent tokens', () => {
	it('shows the address and the tokens with their last use', () => {
		show([laptop, { id: 't2', name: 'Cursor', createdAt: '2026-12-19T12:00:00Z' }]);
		expect(screen.getByLabelText('MCP address')).toHaveTextContent(endpoint);
		const row = screen.getByRole('listitem', { name: 'Claude Code on my laptop' });
		expect(row).toHaveTextContent('Made 2 days ago');
		expect(row).toHaveTextContent('last used 2 minutes ago');
		expect(screen.getByRole('listitem', { name: 'Cursor' })).toHaveTextContent('never used');
	});

	it('makes a token and shows it once with the Claude Code command', async () => {
		const seen = stubApi({
			'POST /api/v1/agent-tokens': {
				status: 201,
				body: {
					token: 'mth_secret',
					agentToken: { id: 't3', name: 'Cursor', createdAt: '2026-12-20T12:00:00Z' }
				}
			}
		});
		show([]);
		expect(screen.getByText(/No tokens yet/)).toBeInTheDocument();

		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: ' Cursor ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Make token' }));
		const made = await screen.findByRole('region', { name: 'New token' });
		expect(await seen[0].json()).toEqual({ name: 'Cursor' });
		expect(made).toHaveTextContent('shown only once');
		expect(within(made).getByLabelText('Token')).toHaveTextContent('mth_secret');
		expect(within(made).getByLabelText('Claude Code command')).toHaveTextContent(
			`claude mcp add --transport http mithrandir ${endpoint} --header "Authorization: Bearer mth_secret"`
		);
		expect(screen.getByRole('listitem', { name: 'Cursor' })).toHaveTextContent('never used');
		expect(screen.getByLabelText('Name')).toHaveValue('');
	});

	it('removes a token, and drops the new token shown for it', async () => {
		const seen = stubApi({
			'POST /api/v1/agent-tokens': {
				status: 201,
				body: { token: 'mth_secret', agentToken: { ...laptop, id: 't3', name: 'Cursor' } }
			},
			'DELETE /api/v1/agent-tokens/t3': { status: 204 },
			'DELETE /api/v1/agent-tokens/t1': { status: 404, body: { detail: 'no such agent token' } }
		});
		show([laptop]);
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'Cursor' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Make token' }));
		await screen.findByRole('region', { name: 'New token' });

		await fireEvent.click(screen.getByRole('button', { name: 'Remove Cursor' }));
		await waitFor(() => expect(screen.queryByRole('listitem', { name: 'Cursor' })).toBeNull());
		expect(screen.queryByRole('region', { name: 'New token' })).toBeNull();
		expect(seen[1].method).toBe('DELETE');

		// One already gone, such as from another tab, leaves the list too.
		await fireEvent.click(screen.getByRole('button', { name: 'Remove Claude Code on my laptop' }));
		await waitFor(() => expect(screen.getByText(/No tokens yet/)).toBeInTheDocument());
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('says why a token could not be made', async () => {
		stubApi({
			'POST /api/v1/agent-tokens': {
				status: 409,
				body: { detail: 'you already have 25 agent tokens; remove one first' }
			}
		});
		show([]);
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'One more' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Make token' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('remove one first');
		expect(screen.queryByRole('region', { name: 'New token' })).toBeNull();
	});

	it('gives the buttons back when the connection drops', async () => {
		const drop = () => {
			throw new TypeError('Failed to fetch');
		};
		stubApi({ 'POST /api/v1/agent-tokens': drop, 'DELETE /api/v1/agent-tokens/t1': drop });
		show([laptop]);
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'One more' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Make token' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Could not make the token. Check your connection and try again.'
		);
		expect(screen.getByRole('button', { name: 'Make token' })).toBeEnabled();

		const remove = screen.getByRole('button', { name: 'Remove Claude Code on my laptop' });
		await fireEvent.click(remove);
		await waitFor(() =>
			expect(screen.getByRole('alert')).toHaveTextContent(
				'Could not remove Claude Code on my laptop. Check your connection and try again.'
			)
		);
		expect(remove).toBeEnabled();
		expect(screen.getByRole('button', { name: 'Make token' })).toBeEnabled();
	});
});
