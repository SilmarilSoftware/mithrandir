import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ConversationList from './ConversationList.svelte';

const at = '2026-11-26T07:00:00Z';
const now = () => new Date(2026, 10, 26, 15, 0);
const conv = (id: string, title: string, libraryId: string) => ({
	id,
	libraryId,
	libraryTitle: `from the API ${libraryId}`,
	title,
	createdAt: at,
	updatedAt: at
});
const library = (id: string, title: string, enabled = true) => ({
	id,
	connectionId: 'conn1',
	serverName: 'Home',
	title,
	mediaType: 'movie',
	enabled,
	itemCount: 3,
	syncedAt: at,
	syncState: 'synced' as const
});
const conversations = [conv('c1', 'Heists', 'l2'), conv('c2', 'Westerns', 'l1')];

function rows(libraries: ReturnType<typeof library>[], list = conversations) {
	render(ConversationList, {
		conversations: list,
		libraries,
		current: '',
		now,
		ondelete: () => {}
	});
	return screen.getAllByRole('listitem');
}

describe('ConversationList', () => {
	it("shows each chat's library when the user has more than one", () => {
		const [heists, westerns] = rows([library('l1', 'Movies'), library('l2', 'Anime Movies')]);
		expect(heists).toHaveTextContent(/^Heists\s*Anime Movies\s*Delete$/);
		expect(westerns).toHaveTextContent(/^Westerns\s*Movies\s*Delete$/);
	});

	it('leaves the library off when the user has one', () => {
		const [, westerns] = rows([library('l1', 'Movies')]);
		expect(westerns).toHaveTextContent(/^Westerns\s*Delete$/);
		expect(screen.queryByText('Movies')).toBeNull();
		expect(screen.queryByText(/from the API/)).toBeNull();
	});

	it('counts a turned-off library only when a chat is in it', () => {
		const [westerns] = rows(
			[library('l1', 'Movies'), library('l2', 'Shows', false)],
			[conversations[1]]
		);
		expect(westerns).toHaveTextContent(/^Westerns\s*Delete$/);
	});

	it('names a turned-off library that holds a chat', () => {
		const [heists, westerns] = rows([
			library('l1', 'Movies'),
			library('l2', 'Anime Movies', false)
		]);
		expect(heists).toHaveTextContent(/^Heists\s*Anime Movies\s*Delete$/);
		expect(westerns).toHaveTextContent(/^Westerns\s*Movies\s*Delete$/);
	});

	it('shows no label for a library the user no longer has', () => {
		const [heists] = rows([library('l1', 'Movies'), library('l3', 'Shows')]);
		expect(heists).toHaveTextContent(/^Heists\s*Delete$/);
		expect(screen.queryByText(/l2/)).toBeNull();
	});
});
