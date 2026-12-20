import type { components } from '#lib/api/schema.js';

export type ProposalSummary = components['schemas']['ProposalSummary'];
/** A row of the review queue: a summary with its library, source and poster stack. */
export type ProposalRow = components['schemas']['LibraryProposalItem'];
export type ProposalDetail = components['schemas']['ProposalDetail'];
export type ProposalState = ProposalSummary['state'];
export type Tone = 'neutral' | 'accent' | 'success' | 'danger';

/** Every state, in the order the queue shows them. */
export const states: ProposalState[] = [
	'staged',
	'approved',
	'rejected',
	'applying',
	'apply_pending',
	'applied',
	'apply_uncertain'
];

export const stateLabel: Record<ProposalState, string> = {
	staged: 'Staged',
	approved: 'Approved',
	rejected: 'Rejected',
	applying: 'Applying',
	apply_pending: 'Apply pending',
	applied: 'Applied',
	apply_uncertain: 'Apply uncertain'
};

export const stateTone: Record<ProposalState, Tone> = {
	staged: 'accent',
	approved: 'success',
	rejected: 'neutral',
	applying: 'neutral',
	apply_pending: 'neutral',
	applied: 'success',
	apply_uncertain: 'danger'
};

/** How many proposals are in each state. */
export function countByState(list: { state: ProposalState }[]): Record<ProposalState, number> {
	const counts = Object.fromEntries(states.map((s) => [s, 0])) as Record<ProposalState, number>;
	for (const p of list) counts[p.state]++;
	return counts;
}

export type Move = { to: 'approved' | 'rejected' | 'staged'; label: string };

const approve: Move = { to: 'approved', label: 'Approve' };
const reject: Move = { to: 'rejected', label: 'Reject' };
const restage: Move = { to: 'staged', label: 'Re-stage' };

/** The review moves the lifecycle allows from a state (mirrors internal/proposals). */
export function moves(state: ProposalState): Move[] {
	switch (state) {
		case 'staged':
			return [approve, reject];
		case 'approved':
			return [restage, reject];
		case 'rejected':
			return [approve, restage];
		default:
			return [];
	}
}

/** The Review page's queue tabs and the states each holds. */
export type ReviewTab = 'waiting' | 'in_plex' | 'rejected';

export const reviewTabs: { id: ReviewTab; label: string; states: ProposalState[] }[] = [
	{ id: 'waiting', label: 'Waiting', states: ['staged', 'approved'] },
	{
		id: 'in_plex',
		label: 'In Plex',
		states: ['applying', 'apply_pending', 'applied', 'apply_uncertain']
	},
	{ id: 'rejected', label: 'Rejected', states: ['rejected'] }
];

/** The queue tab a proposal in this state is listed under. */
export function tabOf(state: ProposalState): ReviewTab {
	return reviewTabs.find((t) => t.states.includes(state))?.id ?? 'waiting';
}

/** How a proposal's type reads after its target: "Collection · by director". */
const kinds: Record<string, string> = {
	series: 'series',
	universe: 'shared universe',
	actor: 'by actor',
	director: 'by director',
	genre: 'by genre',
	decade: 'by decade',
	year: 'by year',
	studio: 'by studio',
	label: 'by label',
	plex_collection: 'from a Plex collection'
};

/** A TV library's studios are its networks: "Collection · by network". */
export function kindLabel(type: string, mediaType = 'movie'): string {
	if (type === 'studio' && mediaType === 'show') return 'by network';
	return kinds[type] ?? type.replaceAll('_', ' ');
}

export const sourceLabel: Record<'auto' | 'chat' | 'agent', string> = {
	auto: 'Auto-categorize',
	chat: 'Chat',
	agent: 'Agent'
};

/** Where a proposal came from, naming the agent that staged it over MCP. */
export function sourceText(p: { source: 'auto' | 'chat' | 'agent'; agent?: string }): string {
	return (p.source === 'agent' && p.agent) || sourceLabel[p.source];
}
