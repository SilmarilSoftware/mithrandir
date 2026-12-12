import { api, problemDetail } from '#lib/api/client.ts';
import { toast } from '#lib/components/ui/toast.svelte.ts';
import type { ProposalDetail } from './states';

type Item = ProposalDetail['items'] extends (infer T)[] | null ? T : never;
type Result = { data?: ProposalDetail; error?: unknown };

/** One proposal under review. Every edit saves at once; the API's answer replaces the local copy. */
export class ProposalEditor {
	proposal = $state() as ProposalDetail;
	busy = $state(false);

	constructor(proposal: ProposalDetail) {
		this.proposal = proposal;
	}

	get items(): Item[] {
		return this.proposal.items ?? [];
	}

	rename(title: string): Promise<boolean> {
		return this.edit({ title }, 'Renamed.');
	}

	describe(explanation: string): Promise<boolean> {
		return this.edit({ explanation }, 'Description saved.');
	}

	remove(itemId: string): Promise<boolean> {
		return this.edit({ itemIds: this.items.filter((i) => i.id !== itemId).map((i) => i.id) });
	}

	add(item: Item): Promise<boolean> {
		if (this.items.some((i) => i.id === item.id)) return Promise.resolve(true);
		return this.edit({ itemIds: [...this.items.map((i) => i.id), item.id] });
	}

	setState(state: 'approved' | 'rejected' | 'staged'): Promise<boolean> {
		return this.save(() =>
			api.POST('/api/v1/proposals/{id}/state', {
				params: { path: { id: this.proposal.id } },
				body: { state }
			})
		);
	}

	/** Deletes a rejected proposal for good; nothing in Plex changes. */
	async delete(): Promise<boolean> {
		if (this.busy) return false;
		this.busy = true;
		try {
			const { error, response } = await api.DELETE('/api/v1/proposals/{id}', {
				params: { path: { id: this.proposal.id } }
			});
			if (response.ok) {
				toast(`Deleted “${this.proposal.title}”.`, 'success');
				return true;
			}
			toast(problemDetail(error, 'Could not delete the proposal.'), 'danger');
			await this.reload();
			return false;
		} finally {
			this.busy = false;
		}
	}

	/** Replaces the local copy with the API's current one. */
	async reload(): Promise<void> {
		const fresh = await api.GET('/api/v1/proposals/{id}', {
			params: { path: { id: this.proposal.id } }
		});
		if (fresh.data) this.proposal = fresh.data;
	}

	private edit(
		body: { title?: string; explanation?: string; itemIds?: string[] },
		done?: string
	): Promise<boolean> {
		return this.save(
			() =>
				api.PATCH('/api/v1/proposals/{id}', { params: { path: { id: this.proposal.id } }, body }),
			done
		);
	}

	// A refused change (for example 409 when someone else moved the proposal
	// first) shows the API's reason and reloads, so the page shows what is true.
	private async save(call: () => Promise<Result>, done?: string): Promise<boolean> {
		// One change at a time: a second edit built while the first is in
		// flight would carry a stale item list and undo the first.
		if (this.busy) return false;
		this.busy = true;
		try {
			const { data, error } = await call();
			if (data) {
				this.proposal = data;
				if (done) toast(done, 'success');
				return true;
			}
			toast(problemDetail(error, 'Could not save the change.'), 'danger');
			await this.reload();
			return false;
		} finally {
			this.busy = false;
		}
	}
}
