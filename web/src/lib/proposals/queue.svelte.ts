import { api, problemDetail } from '$lib/api/client';
import { reviewTabs, tabOf, type ProposalDetail, type ProposalRow, type ReviewTab } from './states';

const pageSize = 200;

/** The proposals of one library, loaded in full so the queue can count them by tab. */
export class ReviewQueue {
	proposals = $state<ProposalRow[]>([]);
	loading = $state(true);
	failure = $state('');
	counts = $derived(
		Object.fromEntries(
			reviewTabs.map((t) => [t.id, this.proposals.filter((p) => tabOf(p.state) === t.id).length])
		) as Record<ReviewTab, number>
	);

	constructor(readonly libraryId: string) {}

	inTab(tab: ReviewTab): ProposalRow[] {
		return this.proposals.filter((p) => tabOf(p.state) === tab);
	}

	/** Takes a proposal the review pane changed into its row, without a reload. */
	update(p: ProposalDetail): void {
		const i = this.proposals.findIndex((row) => row.id === p.id);
		if (i < 0) return;
		const items = p.items ?? [];
		this.proposals[i] = {
			...this.proposals[i],
			title: p.title,
			explanation: p.explanation,
			state: p.state,
			editable: p.editable,
			itemCount: p.itemCount,
			updatedAt: p.updatedAt,
			posters: items.slice(0, 4).map(({ id, title }) => ({ id, title }))
		};
	}

	async load(): Promise<void> {
		const all: ProposalRow[] = [];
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
