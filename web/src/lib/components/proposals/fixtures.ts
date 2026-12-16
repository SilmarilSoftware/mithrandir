import type { ProposalDetail, ProposalRow, ProposalSummary } from '#lib/proposals/states.ts';

export const summary = (over: Partial<ProposalSummary> = {}): ProposalSummary => ({
	id: 'p1',
	runId: 'r1',
	libraryId: 'l1',
	type: 'series',
	title: 'Alien',
	explanation: 'The Alien films.',
	target: 'collection',
	state: 'staged',
	editable: true,
	itemCount: 2,
	createdAt: '2026-11-24T05:00:00Z',
	updatedAt: '2026-11-24T05:00:00Z',
	...over
});

export const row = (over: Partial<ProposalRow> = {}): ProposalRow => ({
	...summary(),
	libraryTitle: 'Movies',
	mediaType: 'movie',
	source: 'auto',
	posters: [
		{ id: 'i1', title: 'Alien' },
		{ id: 'i2', title: 'Aliens' }
	],
	...over
});

export const detail = (over: Partial<ProposalDetail> = {}): ProposalDetail => ({
	...summary(),
	mediaType: 'movie',
	items: [
		{ id: 'i1', title: 'Alien', year: 1979 },
		{ id: 'i2', title: 'Aliens', year: 1986 }
	],
	why: {
		type: 'series',
		source: 'auto',
		explanation: 'The Alien films.',
		itemCount: 2,
		inCollectionCount: 0,
		collections: []
	},
	...over
});
