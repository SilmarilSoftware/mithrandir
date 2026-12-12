import { api, problemDetail } from '#lib/api/client.ts';
import type { components } from '#lib/api/schema.js';

export type User = components['schemas']['AdminUser'];
export type Invitation = components['schemas']['Invitation'];

// Result of an action: the error message to show, or '' on success.
type Outcome = Promise<string>;

// The admin's users and open invitations, shared by the users page's
// components. Each action calls the API and updates the local copy on success.
export class UserDirectory {
	users = $state<User[]>([]);
	invitations = $state<Invitation[]>([]);
	// The newest invitation's full link. The server shows it only once, so it
	// lives here until the page is left.
	newLink = $state('');

	constructor(users: User[], invitations: Invitation[]) {
		this.users = users;
		this.invitations = invitations;
	}

	async invite(): Outcome {
		this.newLink = '';
		const { data, error } = await api.POST('/api/v1/admin/invitations');
		if (!data) return problemDetail(error, 'Could not create an invitation.');
		this.newLink = location.origin + data.path;
		this.invitations.push({ id: data.id, expiresAt: data.expiresAt });
		return '';
	}

	async revoke(id: string): Outcome {
		const { error } = await api.DELETE('/api/v1/admin/invitations/{id}', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not revoke the invitation.');
		this.invitations = this.invitations.filter((i) => i.id !== id);
		return '';
	}

	async disable(id: string): Outcome {
		const { error } = await api.POST('/api/v1/admin/users/{id}/disable', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not disable this user.');
		const user = this.users.find((u) => u.id === id);
		if (user) user.status = 'disabled';
		return '';
	}

	async purge(id: string): Outcome {
		const { error } = await api.DELETE('/api/v1/admin/users/{id}', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not remove this user.');
		this.users = this.users.filter((u) => u.id !== id);
		return '';
	}
}

export const userName = (u: User) => u.displayName || u.username;
