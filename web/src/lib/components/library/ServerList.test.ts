import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import ServerList from './ServerList.svelte';

const servers = [
	{ machineIdentifier: 'pms-1', name: 'Basement', role: 'owner' as const, connectionId: null },
	{ machineIdentifier: 'pms-2', name: 'Friend', role: 'shared' as const, connectionId: 'c2' }
];

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

function row(name: string) {
	return within(screen.getByRole('listitem', { name }));
}

describe('ServerList', () => {
	it('lists servers with their role and whether they are connected', () => {
		stubApi({});
		render(ServerList, { servers });
		expect(row('Basement').getByText('Owner')).toBeInTheDocument();
		expect(row('Basement').getByRole('button', { name: 'Connect' })).toBeEnabled();
		expect(row('Friend').getByText('Shared with you')).toBeInTheDocument();
		expect(row('Friend').getByText('Connected')).toBeInTheDocument();
	});

	it('connects a server', async () => {
		const seen = stubApi({
			'POST /api/v1/servers/pms-1/connect': {
				status: 200,
				body: {
					id: 'c1',
					machineIdentifier: 'pms-1',
					name: 'Basement',
					role: 'owner',
					endpoint: 'https://10-0-0-2.example.plex.direct:32400',
					endpointKind: 'local',
					verifiedAt: '2026-11-23T18:00:00Z'
				}
			}
		});
		const onconnect = vi.fn();
		render(ServerList, { servers, onconnect });

		await fireEvent.click(row('Basement').getByRole('button', { name: 'Connect' }));

		expect(await row('Basement').findByText('Connected')).toBeInTheDocument();
		expect(seen[0].headers.get('X-CSRF-Token')).toBe('tok');
		expect(onconnect).toHaveBeenCalledWith(servers[0], 'c1');
	});

	it('shows why a connect failed on that server', async () => {
		stubApi({
			'POST /api/v1/servers/pms-1/connect': {
				status: 502,
				body: { detail: 'no address Plex lists for this server answered as it' }
			}
		});
		render(ServerList, { servers });

		await fireEvent.click(row('Basement').getByRole('button', { name: 'Connect' }));

		expect(await row('Basement').findByRole('alert')).toHaveTextContent(
			'no address Plex lists for this server answered as it'
		);
		expect(row('Basement').getByRole('button', { name: 'Connect' })).toBeEnabled();
	});

	it('says when there are no servers', () => {
		stubApi({});
		render(ServerList, { servers: [] });
		expect(screen.getByText(/No Plex servers/)).toBeInTheDocument();
	});
});
