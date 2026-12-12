import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { stubApi } from '#lib/testing/fetch.ts';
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
const dialog = () => within(screen.getByRole('dialog'));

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

	it('copies the new invitation link', async () => {
		const writeText = vi.fn().mockResolvedValue(undefined);
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		stubApi({
			'POST /api/v1/admin/invitations': {
				status: 201,
				body: { id: 'i2', expiresAt: '2026-11-24T12:00:00Z', path: '/invite#cap' }
			}
		});
		render(UserAdmin, { users, invitations });

		await fireEvent.click(screen.getByRole('button', { name: 'Create invitation link' }));
		await fireEvent.click(await screen.findByRole('button', { name: 'Copy link' }));

		expect(writeText).toHaveBeenCalledWith(`${location.origin}/invite#cap`);
		expect(await screen.findByRole('button', { name: 'Copied' })).toBeInTheDocument();
	});

	it('says why an invitation could not be created', async () => {
		stubApi({
			'POST /api/v1/admin/invitations': { status: 500, body: { detail: 'database is locked' } }
		});
		render(UserAdmin, { users, invitations });

		await fireEvent.click(screen.getByRole('button', { name: 'Create invitation link' }));

		expect(await screen.findByRole('alert')).toHaveTextContent('database is locked');
		expect(screen.queryByTestId('invitation-link')).toBeNull();
	});

	it('revokes an invitation', async () => {
		stubApi({ 'DELETE /api/v1/admin/invitations/i1': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('Invitation i1').getByRole('button', { name: 'Revoke' }));

		expect(await screen.findByText('No open invitations')).toBeInTheDocument();
	});

	it('shows each user with their role and status', () => {
		render(UserAdmin, {
			users: [users[0], { ...users[1], status: 'disabled' as const }],
			invitations
		});

		expect(row('mike').getByText('Admin')).toBeInTheDocument();
		expect(row('sam').getByText('Member')).toBeInTheDocument();
		expect(row('sam').getByText('Disabled')).toBeInTheDocument();
		expect(row('sam').getByText('Never signed in')).toBeInTheDocument();
		expect(row('sam').queryByRole('button', { name: 'Disable' })).toBeNull();
	});

	it('shows sign-in and expiry times as relative times with the full time on hover', () => {
		render(UserAdmin, {
			users: [{ ...users[0], lastLoginAt: '2026-11-23T12:00:00Z' }, users[1]],
			invitations
		});

		const signedIn = row('mike').getByText(/^Last signed in/);
		expect(signedIn.querySelector('time')).toHaveAttribute('datetime', '2026-11-23T12:00:00.000Z');
		expect(signedIn.querySelector('time')).toHaveAttribute(
			'title',
			expect.stringContaining('Nov 2')
		);
		const expires = row('Invitation i1').getByText(/^Expires/);
		expect(expires.querySelector('time')).toHaveAttribute('datetime', '2026-11-24T10:00:00.000Z');
	});

	it('disables a user after confirming', async () => {
		const seen = stubApi({ 'POST /api/v1/admin/users/u2/disable': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('sam').getByRole('button', { name: 'Disable' }));
		expect(seen).toHaveLength(0);
		expect(dialog().getByText('Disable sam?')).toBeInTheDocument();
		await fireEvent.click(dialog().getByRole('button', { name: 'Disable user' }));

		expect(await row('sam').findByText('Disabled')).toBeInTheDocument();
		expect(row('sam').queryByRole('button', { name: 'Disable' })).toBeNull();
		await expect.poll(() => screen.queryByRole('dialog')).toBeNull();
	});

	it('does nothing when the confirmation is cancelled', async () => {
		const seen = stubApi({});
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('sam').getByRole('button', { name: 'Remove' }));
		await fireEvent.click(dialog().getByRole('button', { name: 'Cancel' }));

		await expect.poll(() => screen.queryByRole('dialog')).toBeNull();
		expect(seen).toHaveLength(0);
		expect(screen.getByRole('listitem', { name: 'sam' })).toBeInTheDocument();
	});

	it('removes a user after confirming', async () => {
		stubApi({ 'DELETE /api/v1/admin/users/u2': { status: 204 } });
		render(UserAdmin, { users, invitations });

		await fireEvent.click(row('sam').getByRole('button', { name: 'Remove' }));
		expect(dialog().getByText(/cannot be undone/)).toBeInTheDocument();
		await fireEvent.click(dialog().getByRole('button', { name: 'Remove for good' }));

		await expect.poll(() => screen.queryByRole('listitem', { name: 'sam' })).toBeNull();
	});

	it('offers no way to disable or remove yourself', () => {
		render(UserAdmin, { users, invitations });

		expect(row('mike').getByText('You')).toBeInTheDocument();
		expect(row('mike').queryByRole('button', { name: 'Disable' })).toBeNull();
		expect(row('mike').queryByRole('button', { name: 'Remove' })).toBeNull();
		expect(row('sam').queryByText('You')).toBeNull();
	});

	it('says why the server refused to disable a user', async () => {
		const ann = { ...users[0], id: 'u3', username: 'ann', displayName: '' };
		stubApi({
			'POST /api/v1/admin/users/u3/disable': {
				status: 409,
				body: { detail: 'the last admin cannot be disabled or removed' }
			}
		});
		render(UserAdmin, { users: [...users, ann], invitations });

		await fireEvent.click(row('ann').getByRole('button', { name: 'Disable' }));
		await fireEvent.click(dialog().getByRole('button', { name: 'Disable user' }));

		expect(await dialog().findByRole('alert')).toHaveTextContent('the last admin');
		expect(row('ann').queryByText('Disabled')).toBeNull();
	});
});
