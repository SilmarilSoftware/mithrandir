<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import Dropdown from '../ui/Dropdown.svelte';

	type ChatModel = components['schemas']['ChatModelChoice'];

	// The chat model, under the chat box: quiet text that opens the models an
	// admin offers, each with its note and where it runs. It shows only when there
	// is more than one to pick. A pick is the person's, not the chat's: it
	// is saved for them and answers their next message, in this chat and the
	// next. saving is true until the pick is saved, so a message sent at once
	// cannot reach the server first.
	let {
		models = $bindable(),
		admin = false,
		saving = $bindable(false),
		onfailure,
		onpicked
	}: {
		/** The offered chat models, by name, as GET /api/v1/chat/models gives them. */
		models: ChatModel[];
		/** An admin's menu points to where the list is chosen. */
		admin?: boolean;
		saving?: boolean;
		onfailure: (message: string) => void;
		/** Called once a new pick is saved. */
		onpicked?: () => void;
	} = $props();

	const current = $derived(models.find((m) => m.picked) ?? models.find((m) => m.default));
	const cloud = $derived(models.some((m) => !m.local));
	const where = (m: ChatModel) => (m.local ? 'Runs on your network' : `${m.provider} cloud`);

	// One pick saves at a time: the menu is disabled until it is saved, and
	// a failed save, even a dropped connection, puts the old pick back.
	async function pick(id: string) {
		if (saving) return;
		const before = models;
		models = models.map((m) => ({ ...m, picked: m.id === id }));
		saving = true;
		try {
			const { error, response } = await api.PUT('/api/v1/chat/model', { body: { id } });
			if (response.ok) return onpicked?.();
			models = before;
			onfailure(
				response.status === 404
					? 'That model is no longer offered. Reload the page to see the models you can pick.'
					: problemDetail(error, 'Could not switch the chat model.')
			);
		} catch {
			models = before;
			onfailure('Could not switch the chat model. Check your connection and try again.');
		} finally {
			saving = false;
		}
	}
</script>

{#if models.length > 1}
	<Dropdown
		look="quiet"
		label="Chat model"
		align="end"
		value={current?.id ?? ''}
		options={models.map((m) => ({
			value: m.id,
			label: m.name,
			tag: m.default ? 'Default' : '',
			detail: [m.note, where(m)].filter(Boolean).join(' · ')
		}))}
		onpick={pick}
		disabled={saving}
		class="h-8 max-w-48 rounded-md px-2 text-xs text-muted-fg hover:text-fg data-[state=open]:text-fg sm:max-w-64"
	>
		{#snippet footer()}
			<p class="max-w-72">
				{cloud ? 'Cloud models send your chat to their provider. ' : ''}Your next reply uses the
				model you pick.
			</p>
			{#if admin}
				<p class="mt-1.5">
					<a href={resolve('settings/models')} class="underline hover:text-fg">
						Choose the models people see
					</a>
				</p>
			{/if}
		{/snippet}
	</Dropdown>
{/if}
