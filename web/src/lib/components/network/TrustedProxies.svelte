<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Input from '../ui/Input.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';

	type Proxies = components['schemas']['TrustedProxies'];

	/** The private and loopback ranges "Trust private networks" adds. */
	const privateNetworks = [
		'10.0.0.0/8',
		'172.16.0.0/12',
		'192.168.0.0/16',
		'127.0.0.0/8',
		'fc00::/7',
		'::1'
	];

	let { proxies }: { /** The list as the page loaded it. */ proxies: Proxies } = $props();

	let current = $state<Proxies | null>(null);
	let adding = $state('');
	let busy = $state(false);
	let failure = $state('');

	const shown = $derived(current ?? proxies);
	const list = $derived(shown.proxies ?? []);
	const allPrivate = $derived(privateNetworks.every((p) => list.includes(p)));

	/** save replaces the list, keeping the first of any duplicates. */
	async function save(next: string[], fallback: string) {
		busy = true;
		failure = '';
		const { data, error } = await api.PUT('/api/v1/admin/trusted-proxies', {
			body: { proxies: [...new Set(next)] }
		});
		busy = false;
		if (!data) {
			failure = problemDetail(error, fallback);
			return false;
		}
		current = data;
		return true;
	}

	async function add(event: SubmitEvent) {
		event.preventDefault();
		if (await save([...list, adding.trim()], 'Could not add the proxy.')) adding = '';
	}
</script>

<Card
	title="Trusted proxies"
	description="A reverse proxy or tunnel in front of Mithrandir passes on each visitor's address in X-Forwarded-For. Mithrandir believes that only from the proxies listed here, and uses it for sign-in limits and /metrics access. A change applies at once."
>
	{#if list.length}
		<List label="Trusted proxies">
			{#each list as p (p)}
				<ListItem label={p}>
					<span class="font-medium break-all">{p}</span>
					{#snippet actions()}
						{#if !shown.lockedByEnvironment}
							<Button
								variant="outline"
								size="sm"
								disabled={busy}
								aria-label={`Remove ${p}`}
								onclick={() =>
									save(
										list.filter((x) => x !== p),
										'Could not remove the proxy.'
									)}
							>
								Remove
							</Button>
						{/if}
					{/snippet}
				</ListItem>
			{/each}
		</List>
	{:else}
		<p class="text-sm text-muted-fg">
			No trusted proxies. Each request counts as the address that connects to Mithrandir.
		</p>
	{/if}
	{#if shown.lockedByEnvironment}
		<p class="text-sm text-muted-fg">
			MITHRANDIR_SERVER_TRUSTED_PROXIES sets this list, so it can't be changed here. To manage
			trusted proxies in Settings, unset the variable and restart Mithrandir.
		</p>
	{:else}
		{#if shown.suggestion}
			<div class="flex flex-wrap items-center gap-3 rounded-md border bg-muted px-4 py-3">
				<p class="min-w-0 flex-1 basis-64 text-sm">
					This page came through <span class="font-medium">{shown.suggestion}</span>, which passed
					on a visitor's address but isn't trusted. If that is your proxy, add it.
				</p>
				<Button
					size="sm"
					disabled={busy}
					aria-label={`Add ${shown.suggestion}`}
					onclick={() => save([...list, shown.suggestion!], 'Could not add the proxy.')}
				>
					Add
				</Button>
			</div>
		{/if}
		<form class="flex flex-wrap items-end gap-2" onsubmit={add}>
			<div class="min-w-0 flex-1 basis-64">
				<Field
					label="Add a proxy"
					hint="An IP address, such as 172.18.0.2, or a range, such as 172.18.0.0/16."
				>
					<Input bind:value={adding} required placeholder="172.18.0.2" autocomplete="off" />
				</Field>
			</div>
			<Button type="submit" disabled={busy || !adding.trim()}>Add proxy</Button>
		</form>
		{#if !allPrivate}
			<div class="flex flex-col gap-2 border-t pt-4">
				<p class="text-sm text-muted-fg">
					For a tunnel or proxy container whose address changes when it restarts, such as
					cloudflared on a Docker network, trust the private networks instead. Any device on those
					networks can then set the address Mithrandir sees.
				</p>
				<div>
					<Button
						variant="outline"
						disabled={busy}
						onclick={() =>
							save([...list, ...privateNetworks], 'Could not add the private networks.')}
					>
						Trust private networks
					</Button>
				</div>
			</div>
		{/if}
	{/if}
	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
</Card>
