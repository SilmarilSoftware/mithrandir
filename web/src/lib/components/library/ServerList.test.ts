import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import ServerList from './ServerList.svelte';

const servers = [
	{
		machineIdentifier: 'pms-1',
		name: 'Basement',
		role: 'owner' as const,
		connectionId: null as string | null,
		listed: true
	},
	{
		machineIdentifier: 'pms-2',
		name: 'Friend',
		role: 'shared' as const,
		connectionId: 'c2',
		listed: true
	}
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

	it('offers Disconnect only where the page asks for it, on connected servers', () => {
		stubApi({});
		render(ServerList, { servers });
		expect(screen.queryByRole('button', { name: 'Disconnect' })).not.toBeInTheDocument();
		cleanup();
		render(ServerList, { servers, ondisconnect: vi.fn() });
		expect(row('Basement').queryByRole('button', { name: 'Disconnect' })).not.toBeInTheDocument();
		expect(row('Friend').getByRole('button', { name: 'Disconnect' })).toBeEnabled();
	});

	it('disconnects a server after one confirmation that names what goes and what stays', async () => {
		const seen = stubApi({ 'DELETE /api/v1/connections/c2': { status: 204 } });
		const ondisconnect = vi.fn();
		render(ServerList, { servers, ondisconnect });

		await fireEvent.click(row('Friend').getByRole('button', { name: 'Disconnect' }));
		const dialog = await screen.findByRole('dialog', { name: 'Disconnect “Friend”?' });
		expect(dialog).toHaveTextContent('Its libraries, movies and shows in Mithrandir');
		expect(dialog).toHaveTextContent('Nothing changes in Plex');
		expect(seen).toHaveLength(0);

		await fireEvent.click(within(dialog).getByRole('button', { name: 'Disconnect and delete' }));

		await vi.waitFor(() => expect(ondisconnect).toHaveBeenCalled());
		expect(seen[0].method).toBe('DELETE');
		expect(seen[0].headers.get('X-CSRF-Token')).toBe('tok');
		expect(row('Friend').getByRole('button', { name: 'Connect' })).toBeEnabled();
		expect(row('Friend').queryByText('Connected')).not.toBeInTheDocument();
	});

	it('keeps the server when Cancel is pressed', async () => {
		const seen = stubApi({});
		render(ServerList, { servers, ondisconnect: vi.fn() });
		await fireEvent.click(row('Friend').getByRole('button', { name: 'Disconnect' }));
		const dialog = await screen.findByRole('dialog');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		expect(seen).toHaveLength(0);
		expect(row('Friend').getByText('Connected')).toBeInTheDocument();
	});

	it('shows why a disconnect failed', async () => {
		stubApi({ 'DELETE /api/v1/connections/c2': { status: 500, body: { detail: 'boom' } } });
		const ondisconnect = vi.fn();
		render(ServerList, { servers, ondisconnect });
		await fireEvent.click(row('Friend').getByRole('button', { name: 'Disconnect' }));
		await fireEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', {
				name: 'Disconnect and delete'
			})
		);
		expect(await row('Friend').findByRole('alert')).toHaveTextContent('boom');
		expect(ondisconnect).not.toHaveBeenCalled();
	});

	it('lists a connected server Plex no longer shares so it can be disconnected', async () => {
		stubApi({ 'DELETE /api/v1/connections/c3': { status: 204 } });
		const gone = {
			machineIdentifier: 'pms-3',
			name: 'Old',
			role: 'shared' as const,
			connectionId: 'c3',
			listed: false
		};
		render(ServerList, { servers: [...servers, gone], ondisconnect: vi.fn() });
		expect(row('Old').getByText(/No longer on your Plex account/)).toBeInTheDocument();
		expect(row('Old').queryByRole('button', { name: 'Refresh' })).not.toBeInTheDocument();

		await fireEvent.click(row('Old').getByRole('button', { name: 'Disconnect' }));
		await fireEvent.click(
			within(await screen.findByRole('dialog')).getByRole('button', {
				name: 'Disconnect and delete'
			})
		);
		await vi.waitFor(() =>
			expect(screen.queryByRole('listitem', { name: 'Old' })).not.toBeInTheDocument()
		);
	});

	it('says when there are no servers', () => {
		stubApi({});
		render(ServerList, { servers: [] });
		expect(screen.getByText(/No Plex servers/)).toBeInTheDocument();
	});
});
