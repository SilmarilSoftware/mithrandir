<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Input from '../ui/Input.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';

	type Addresses = components['schemas']['AddressesOutputBody'];

	let {
		addresses,
		here = typeof location === 'undefined' ? '' : location.origin
	}: {
		/** The list as the page loaded it. */
		addresses: Addresses;
		/** The origin this page is open at, which cannot be removed. */
		here?: string;
	} = $props();

	let current = $state<Addresses | null>(null);
	let adding = $state('');
	let busy = $state(false);
	let failure = $state('');

	const shown = $derived(current ?? addresses);
	/** Plain HTTP, which Mithrandir allows only on a home network address. */
	const unencrypted = (origin: string) => origin.startsWith('http://');
	const list = $derived(shown.addresses ?? []);

	async function add(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		failure = '';
		const { data, error } = await api.POST('/api/v1/admin/addresses', {
			body: { origin: adding.trim() }
		});
		busy = false;
		if (!data) return (failure = problemDetail(error, 'Could not add the address.'));
		current = data;
		adding = '';
	}

	async function remove(origin: string) {
		busy = true;
		failure = '';
		const { data, error } = await api.DELETE('/api/v1/admin/addresses', {
			params: { query: { origin } }
		});
		busy = false;
		if (!data) return (failure = problemDetail(error, 'Could not remove the address.'));
		current = data;
	}
</script>

<Card
	title="Addresses"
	description="The addresses people open Mithrandir at, such as your reverse proxy's name or the server's LAN address. Sign-in works only at these; a change applies at once."
>
	<List label="Addresses">
		{#each list as a (a.origin)}
			<ListItem label={a.origin}>
				<span class="flex flex-wrap items-center gap-2 font-medium break-all">
					{a.origin}
					{#if a.origin === here}<Badge tone="accent">This address</Badge>{/if}
					{#if unencrypted(a.origin)}<Badge>Not encrypted</Badge>{/if}
				</span>
				{#if unencrypted(a.origin)}
					<span class="block text-sm text-muted-fg">
						Anyone on your network can read what is sent here, sign-in included, so use HTTPS for
						access from outside your home.
					</span>
				{/if}
				{#snippet actions()}
					{#if !shown.lockedByEnvironment && a.origin !== here && list.length > 1}
						<Button
							variant="outline"
							size="sm"
							disabled={busy}
							aria-label={`Remove ${a.origin}`}
							onclick={() => remove(a.origin)}
						>
							Remove
						</Button>
					{/if}
				{/snippet}
			</ListItem>
		{/each}
	</List>
	{#if shown.lockedByEnvironment}
		<p class="text-sm text-muted-fg">
			MITHRANDIR_SERVER_PUBLIC_URL sets this address, so it can't be changed here. To manage
			addresses in Settings, unset the variable and restart Mithrandir.
		</p>
	{:else}
		<form class="flex flex-wrap items-end gap-2" onsubmit={add}>
			<div class="min-w-0 flex-1 basis-64">
				<Field
					label="Add an address"
					hint="HTTPS, or plain HTTP on your home network: a private IP, or a name such as tower.local."
				>
					<Input
						bind:value={adding}
						type="url"
						required
						placeholder="https://mithrandir.example.com"
						autocomplete="off"
					/>
				</Field>
			</div>
			<Button type="submit" disabled={busy || !adding.trim()}>Add</Button>
		</form>
	{/if}
	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
</Card>
