import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it } from 'vitest';
import { setSession } from '$lib/session.svelte';
import { stubApi } from '$lib/testing/fetch';
import UserAdmin from './UserAdmin.svelte';

const users = [
	{
		id: 'u1',
		username: 'mike',
		displayName: 'Mike',
		role: 'admin' as const,
		status: 'active' as const,
		lastLoginAt: null,
		createdAt: '2026-11-23T10:00:00Z'
	},
	{
		id: 'u2',
		username: 'sam',
		displayName: '',
		role: 'member' as const,
		status: 'active' as const,
		lastLoginAt: null,
		createdAt: '2026-11-23T11:00:00Z'
	}
];
const invitations = [{ id: 'i1', expiresAt: '2026-11-24T10:00:00Z' }];

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

const row = (name: string) => within(screen.getByRole('listitem', { name }));

describe('UserAdmin', () => {
	it('creates an invitation and shows its link once', async () => {
		const seen = stubApi({
			'POST /api/v1/admin/invitations': {
				status: 201,
				body: { id: 'i2', expiresAt: '2026-11-24T12:00:00Z', path: '/invite#cap' }
			}
		});
		render(UserAdmin, { users, invitations });

		await fireEvent.click(screen.getByRole('button', { name: 'Create invitation link' }));

		expect(await screen.findByTestId('invitation-link')).toHaveTextContent(
			`${location.origin}/invite#cap`
		);
		expect(screen.getByRole('listitem', { name: 'Invitation i2' })).toBeInTheDocument();
		expect(seen[0].headers.get('X-CSRF-Token')).toBe('tok');
	});

	it('revokes an invitation', async () => {
		stubApi({ 'DELETE /api/v1/admin/invitations/i1': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('Invitation i1').getByRole('button', { name: 'Revoke' }));

		expect(await screen.findByText('No open invitations.')).toBeInTheDocument();
	});

	it('disables a user', async () => {
		stubApi({ 'POST /api/v1/admin/users/u2/disable': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('sam').getByRole('button', { name: 'Disable' }));

		expect(await row('sam').findByText('Member · Disabled')).toBeInTheDocument();
		expect(row('sam').queryByRole('button', { name: 'Disable' })).toBeNull();
	});

	it('removes a user only after a second click', async () => {
		const seen = stubApi({ 'DELETE /api/v1/admin/users/u2': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('sam').getByRole('button', { name: 'Remove' }));
		expect(seen).toHaveLength(0);
		await fireEvent.click(row('sam').getByRole('button', { name: 'Remove for good' }));

		await expect.poll(() => screen.queryByRole('listitem', { name: 'sam' })).toBeNull();
	});

	it('says why the last admin cannot be disabled', async () => {
		stubApi({
			'POST /api/v1/admin/users/u1/disable': {
				status: 409,
				body: { detail: 'the last admin cannot be disabled or removed' }
			}
		});
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('mike').getByRole('button', { name: 'Disable' }));

		expect(await screen.findByRole('alert')).toHaveTextContent('the last admin');
		expect(row('mike').getByText('Admin')).toBeInTheDocument();
	});
});
