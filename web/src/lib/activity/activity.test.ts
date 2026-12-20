import { describe, expect, it } from 'vitest';
import {
	byDay,
	dayLabel,
	timeOfChange,
	filmLines,
	filmNames,
	mark,
	note,
	sentence,
	type ActivityEntry
} from './activity';

const entry = (e: Partial<ActivityEntry>): ActivityEntry => ({
	id: 'a1',
	kind: 'created',
	automatic: false,
	target: 'collection',
	title: 'Christmas',
	libraryId: 'l1',
	added: 0,
	removed: 0,
	addedFilms: [],
	removedFilms: [],
	at: '2026-12-13T18:00:00Z',
	...e
});

const film = (title: string) => ({ title });
const text = (e: ActivityEntry) =>
	sentence(e)
		.map((p) => p.text)
		.join('');

describe('sentence', () => {
	it.each([
		[entry({ kind: 'created', added: 2 }), 'Added the collection Christmas to Plex'],
		[
			entry({ kind: 'auto_added', automatic: true, added: 1, addedFilms: [film('Elf')] }),
			'Elf joined Christmas'
		],
		[entry({ kind: 'added', added: 1, addedFilms: [film('Elf')] }), 'Added Elf to Christmas'],
		[entry({ kind: 'added', added: 3 }), 'Added 3 movies to Christmas'],
		[
			entry({ kind: 'edited', removed: 1, removedFilms: [film('Cats')] }),
			'Took Cats out of Christmas'
		],
		[entry({ kind: 'edited', added: 1, removed: 2 }), 'Changed the movies in Christmas'],
		[entry({ kind: 'synced_to_plex', added: 1 }), 'Synced Christmas to Plex'],
		[entry({ kind: 'synced_from_plex', removed: 1 }), 'Synced Christmas from Plex'],
		[
			entry({ kind: 'adopted', target: 'playlist', added: 4 }),
			'Started managing the playlist Christmas'
		],
		[entry({ kind: 'deleted' }), 'Deleted the collection Christmas from Plex'],
		[entry({ kind: 'auto_apply_on' }), 'Started adding new movies that fit to Christmas'],
		[entry({ kind: 'auto_apply_off' }), 'Stopped adding new movies to Christmas'],
		[
			entry({ kind: 'auto_apply_off', automatic: true, reason: 'drifted' }),
			'Stopped adding new movies to Christmas because someone changed it in Plex'
		]
	])('words %o', (e, want) => {
		expect(text(e)).toBe(want);
	});

	it('marks the movie and the collection', () => {
		const parts = sentence(entry({ kind: 'auto_added', added: 1, addedFilms: [film('Elf')] }));
		expect(parts.filter((p) => p.role).map((p) => [p.role, p.text])).toEqual([
			['film', 'Elf'],
			['output', 'Christmas']
		]);
	});

	it('words a TV library’s changes in shows', () => {
		const words = (e: ActivityEntry) =>
			sentence(e, 'show')
				.map((p) => p.text)
				.join('');
		expect(words(entry({ kind: 'added', added: 3, title: 'Star Trek' }))).toBe(
			'Added 3 shows to Star Trek'
		);
		expect(words(entry({ kind: 'edited', added: 1, removed: 2, title: 'Star Trek' }))).toBe(
			'Changed the shows in Star Trek'
		);
		expect(words(entry({ kind: 'auto_apply_on', title: 'Star Trek' }))).toBe(
			'Started adding new shows that fit to Star Trek'
		);
		expect(note(entry({ kind: 'adopted', added: 1 }), 'show')).toBe('1 show');
	});
});

describe('mark', () => {
	it.each([
		[entry({ kind: 'auto_added', added: 1 }), 'add'],
		[entry({ kind: 'edited', removed: 1 }), 'remove'],
		[entry({ kind: 'edited', added: 1, removed: 1 }), 'change'],
		[entry({ kind: 'synced_from_plex', added: 1 }), 'sync'],
		[entry({ kind: 'deleted' }), 'delete'],
		[entry({ kind: 'auto_apply_off' }), 'rule'],
		[entry({ kind: 'adopted' }), 'add']
	])('%o is %s', (e, want) => {
		expect(mark(e)).toBe(want);
	});
});

describe('filmNames', () => {
	it.each([
		[[], 0, ''],
		[[film('Elf')], 1, 'Elf'],
		[[film('Elf'), film('Up')], 2, 'Elf and Up'],
		[[film('Elf'), film('Up'), film('Cats')], 3, 'Elf, Up and Cats'],
		[[film('Elf'), film('Up'), film('Cats'), film('Big')], 12, 'Elf, Up, Cats and 9 more'],
		// Past the names the entry keeps, the count still says how many.
		[[film('Elf')], 60, 'Elf and 59 more']
	])('%o of %d reads %s', (list, count, want) => {
		expect(filmNames(list, count)).toBe(want);
	});
});

describe('filmLines', () => {
	it('names the movies a change added and removed, with what each side means', () => {
		expect(
			filmLines(
				entry({
					kind: 'synced_to_plex',
					added: 1,
					addedFilms: [film('Elf')],
					removed: 1,
					removedFilms: [film('Cats')]
				})
			)
		).toEqual([
			{ sign: '+', label: 'Put back in Plex', text: 'Elf' },
			{ sign: '−', label: 'Taken out of Plex', text: 'Cats' }
		]);
		expect(
			filmLines(entry({ kind: 'created', added: 2, addedFilms: [film('Elf'), film('Up')] }))
		).toEqual([{ sign: '+', label: '', text: 'Elf and Up' }]);
	});

	it('leaves out a movie the sentence names, and an adoption', () => {
		expect(filmLines(entry({ kind: 'auto_added', added: 1, addedFilms: [film('Elf')] }))).toEqual(
			[]
		);
		expect(filmLines(entry({ kind: 'adopted', added: 2, addedFilms: [film('Elf')] }))).toEqual([]);
	});
});

describe('note', () => {
	it('says who did it, what an adoption held and whether it was undone', () => {
		expect(note(entry({ kind: 'auto_added', automatic: true, undone: true }))).toBe(
			'Automatic · Undone'
		);
		expect(note(entry({ kind: 'adopted', added: 24 }))).toBe('24 movies');
		expect(note(entry({ kind: 'deleted' }))).toBe('');
	});
});

describe('days', () => {
	const now = new Date(2026, 11, 13, 20, 0);

	it('heads today, yesterday and older days', () => {
		expect(dayLabel(new Date(2026, 11, 13, 1, 0), now)).toBe('Today');
		expect(dayLabel(new Date(2026, 11, 12, 23, 0), now)).toBe('Yesterday');
		expect(dayLabel(new Date(2026, 11, 9, 12, 0), now)).toBe('Wed, Dec 9');
		expect(dayLabel(new Date(2025, 11, 9, 12, 0), now)).toBe('Tue, Dec 9, 2025');
	});

	it('gives a time ago today and the time of day before', () => {
		const now = new Date(2026, 11, 13, 9, 30);
		expect(timeOfChange(new Date(2026, 11, 13, 9, 20), now)).toBe('10 minutes ago');
		expect(timeOfChange(new Date(2026, 11, 12, 22, 42), now)).toBe('10:42 PM');
	});

	it('groups entries under their day, newest first', () => {
		const at = (d: Date) => d.toISOString();
		const days = byDay(
			[
				entry({ id: 'a', at: at(new Date(2026, 11, 13, 19, 0)) }),
				entry({ id: 'b', at: at(new Date(2026, 11, 13, 9, 0)) }),
				entry({ id: 'c', at: at(new Date(2026, 11, 11, 9, 0)) })
			],
			now
		);
		expect(days.map((d) => [d.label, d.entries.map((e) => e.id)])).toEqual([
			['Today', ['a', 'b']],
			['Fri, Dec 11', ['c']]
		]);
	});
});
