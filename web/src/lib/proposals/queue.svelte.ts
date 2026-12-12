import { api, problemDetail } from '#lib/api/client.ts';
import { toast } from '#lib/components/ui/toast.svelte.ts';
import { reviewTabs, tabOf, type ProposalDetail, type ProposalRow, type ReviewTab } from './states';

const pageSize = 200;

/**
 * The library filter a ?library= link opens the queue on: that library when
 * it is one of the user's, else '' for all of them.
 */
export function libraryFilter(libraries: { id: string }[], wanted: string | null): string {
	return wanted && libraries.some((l) => l.id === wanted) ? wanted : '';
}

/**
 * The proposals of every library, loaded in full so the queue can count them
 * by tab, and narrowed to one library when library is set.
 */
export class ReviewQueue {
	proposals = $state<ProposalRow[]>([]);
	loading = $state(true);
	failure = $state('');
	/** The library the queue shows, or '' for all of them. */
	library = $state('');
	shown = $derived(
		this.library ? this.proposals.filter((p) => p.libraryId === this.library) : this.proposals
	);
	counts = $derived(
		Object.fromEntries(
			reviewTabs.map((t) => [t.id, this.shown.filter((p) => tabOf(p.state) === t.id).length])
		) as Record<ReviewTab, number>
	);

	constructor(library = '') {
		this.library = library;
	}

	inTab(tab: ReviewTab): ProposalRow[] {
		return this.shown.filter((p) => tabOf(p.state) === tab);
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

	/**
	 * Drops a deleted proposal's row and returns the row to open next: the one
	 * that took its place in tab, else the one before it.
	 */
	remove(id: string, tab: ReviewTab): ProposalRow | undefined {
		const i = this.inTab(tab).findIndex((p) => p.id === id);
		this.proposals = this.proposals.filter((p) => p.id !== id);
		const rest = this.inTab(tab);
		return i < 0 ? undefined : rest[Math.min(i, rest.length - 1)];
	}

	/**
	 * Deletes every rejected proposal the queue shows, of its library when one
	 * is picked. Returns the IDs it removed, or null when the API refused.
	 */
	async deleteRejected(): Promise<string[] | null> {
		const ids = this.inTab('rejected').map((p) => p.id);
		const { data, error } = await api.DELETE('/api/v1/proposals', {
			params: { query: { state: 'rejected', library: this.library || undefined } }
		});
		if (!data) {
			toast(problemDetail(error, 'Could not delete the rejected proposals.'), 'danger');
			return null;
		}
		this.proposals = this.proposals.filter((p) => !ids.includes(p.id));
		toast(
			data.deleted === 1 ? 'Deleted 1 proposal.' : `Deleted ${data.deleted} proposals.`,
			'success'
		);
		return ids;
	}

	// Loads can overlap (the first paint, the stream's ready, a finished
	// job); only the one started last may set the list.
	private loads = 0;

	async load(): Promise<void> {
		const load = ++this.loads;
		const all: ProposalRow[] = [];
		for (let offset = 0; ; offset += pageSize) {
			const { data, error } = await api.GET('/api/v1/proposals', {
				params: { query: { offset, limit: pageSize } }
			});
			if (load !== this.loads) return;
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
