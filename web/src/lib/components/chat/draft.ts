import type { components } from '#lib/api/schema.js';

export type ChatDraft = components['schemas']['ChatDraftJSON'];

/** The fields of a saved draft the card shows. */
export type DraftFields = {
	title: string;
	type: string;
	target: string;
	explanation: string;
	itemCount: number;
	/** For a draft that adds films to an existing collection, its title. */
	collection: string;
};

const text = (v: unknown) => (typeof v === 'string' ? v : '');

/** Reads the draft the model produced, which the API passes through as JSON. */
export function draftFields(d: ChatDraft): DraftFields {
	const raw = (d.draft && typeof d.draft === 'object' ? d.draft : {}) as Record<string, unknown>;
	return {
		title: text(raw.title) || 'Untitled draft',
		type: text(raw.type),
		target: text(raw.target),
		explanation: text(raw.explanation),
		itemCount: Array.isArray(raw.items) ? raw.items.length : (d.items?.length ?? 0),
		collection: text(raw.outputId) ? text(raw.collection) || 'a collection' : ''
	};
}

/** The card's kicker: "Draft collection", or "Add to Kung Fu" for an addition. */
export function draftKicker(f: DraftFields): string {
	if (f.collection) return `Add to ${f.collection}`;
	return f.target ? `Draft ${f.target}` : 'Draft';
}

/** Why a stage call failed, in words. */
export function stageError(status: number, target: string, detail: string): string {
	if (status === 404) {
		return target === 'collection'
			? 'Only the server owner can stage a collection. Ask for a playlist instead.'
			: 'This draft is gone. It may have been deleted with its conversation.';
	}
	if (status === 409) return 'A newer version of this draft replaced it. Send that one to review.';
	if (status === 422) return detail || 'An item of this draft is no longer in the library.';
	return detail || 'Could not stage this draft.';
}
