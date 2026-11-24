import { api, problemDetail } from '$lib/api/client';
import { countByState, type ProposalState, type ProposalSummary } from './states';

const pageSize = 200;

/** The proposals of one library, loaded in full so the queue can count them by state. */
export class ReviewQueue {
	proposals = $state<ProposalSummary[]>([]);
	loading = $state(true);
	failure = $state('');
	counts = $derived(countByState(this.proposals));

	constructor(readonly libraryId: string) {}

	inState(state: ProposalState): ProposalSummary[] {
		return this.proposals.filter((p) => p.state === state);
	}

	async load(): Promise<void> {
		const all: ProposalSummary[] = [];
		for (let offset = 0; ; offset += pageSize) {
			const { data, error } = await api.GET('/api/v1/libraries/{id}/proposals', {
				params: { path: { id: this.libraryId }, query: { offset, limit: pageSize } }
			});
			if (!data) {
				this.failure = problemDetail(error, 'Could not load the proposals.');
				this.loading = false;
				return;
			}
			const page = data.proposals ?? [];
			all.push(...page);
			if (page.length < pageSize) break;
		}
		this.proposals = all;
		this.failure = '';
		this.loading = false;
	}
}
