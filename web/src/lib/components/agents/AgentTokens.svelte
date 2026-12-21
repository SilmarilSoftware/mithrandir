<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { projectURL } from '#lib/demo.svelte.ts';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Input from '../ui/Input.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import CopyLine from './CopyLine.svelte';

	type AgentToken = components['schemas']['AgentToken'];

	let {
		tokens,
		endpoint,
		now = () => new Date()
	}: {
		/** The person's tokens as the page loaded them, newest first. */
		tokens: AgentToken[];
		/** The MCP address agents connect to. */
		endpoint: string;
		/** The clock for the times shown; tests pass a fixed one. */
		now?: () => Date;
	} = $props();

	let current = $state<AgentToken[] | null>(null);
	let name = $state('');
	let busy = $state(false);
	let failure = $state('');
	/** The token just made: the only time it can be shown. */
	let made = $state<{ id: string; name: string; token: string } | null>(null);

	const list = $derived(current ?? tokens);
	const command = $derived(
		made
			? `claude mcp add --transport http mithrandir ${endpoint} --header "Authorization: Bearer ${made.token}"`
			: ''
	);

	async function create(event: SubmitEvent) {
		event.preventDefault();
		busy = true;
		failure = '';
		try {
			const { data, error } = await api.POST('/api/v1/agent-tokens', {
				body: { name: name.trim() }
			});
			if (!data) {
				failure = problemDetail(error, 'Could not make the token.');
				return;
			}
			made = { id: data.agentToken.id, name: data.agentToken.name, token: data.token };
			current = [data.agentToken, ...list];
			name = '';
		} catch {
			failure = 'Could not make the token. Check your connection and try again.';
		} finally {
			busy = false;
		}
	}

	async function remove(t: AgentToken) {
		busy = true;
		failure = '';
		try {
			const { error, response } = await api.DELETE('/api/v1/agent-tokens/{id}', {
				params: { path: { id: t.id } }
			});
			// Gone already, such as from another tab, is as good as removed.
			if (error && response.status !== 404) {
				failure = problemDetail(error, `Could not remove ${t.name}.`);
				return;
			}
			current = list.filter((x) => x.id !== t.id);
			if (made?.id === t.id) made = null;
		} catch {
			failure = `Could not remove ${t.name}. Check your connection and try again.`;
		} finally {
			busy = false;
		}
	}
</script>

<div class="flex flex-col gap-6">
	<Card
		title="Connect an agent"
		description="Make a token for each agent and give it this address. The agent acts as you, so keep its token as secret as a password."
	>
		<CopyLine label="MCP address" text={endpoint} />
		<form class="flex flex-wrap items-end gap-2" onsubmit={create}>
			<div class="min-w-0 flex-1 basis-64">
				<Field label="Name" hint="Where the agent runs, so you can tell tokens apart.">
					<Input
						bind:value={name}
						required
						maxlength={80}
						placeholder="Claude Code on my laptop"
						autocomplete="off"
					/>
				</Field>
			</div>
			<Button type="submit" disabled={busy || !name.trim()}>Make token</Button>
		</form>
		{#if made}
			<section
				aria-label="New token"
				class="flex flex-col gap-3 rounded-md border bg-muted/40 px-4 py-3"
			>
				<p class="text-sm">
					Copy the token for <span class="font-medium">{made.name}</span> now: it is shown only once.
				</p>
				<CopyLine label="Token" text={made.token} />
				<p class="text-sm text-muted-fg">For Claude Code, run this in a terminal:</p>
				<CopyLine label="Claude Code command" text={command} />
				<p class="text-sm text-muted-fg">
					For Cursor, VS Code and other agents, see the
					<!-- eslint-disable svelte/no-navigation-without-resolve -- another site -->
					<a
						href={`${projectURL}/blob/main/docs/mcp.md`}
						class="font-medium text-fg underline underline-offset-2"
						rel="noopener"
					>
						setup guide
					</a>.
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				</p>
			</section>
		{/if}
		{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
	</Card>

	<Card
		title="Tokens"
		description="Remove a token to cut its agent off at once. Proposals it sent stay in Review."
	>
		{#if list.length}
			<List label="Agent tokens">
				{#each list as t (t.id)}
					<ListItem label={t.name}>
						<span class="font-medium break-all">{t.name}</span>
						<span class="text-xs text-muted-fg">
							Made <RelativeTime at={t.createdAt} {now} /> ·
							{#if t.lastUsedAt}last used <RelativeTime at={t.lastUsedAt} {now} />{:else}never used{/if}
						</span>
						{#snippet actions()}
							<Button
								variant="outline"
								size="sm"
								disabled={busy}
								aria-label={`Remove ${t.name}`}
								onclick={() => remove(t)}
							>
								Remove
							</Button>
						{/snippet}
					</ListItem>
				{/each}
			</List>
		{:else}
			<p class="text-sm text-muted-fg">No tokens yet. No agent can use your libraries.</p>
		{/if}
	</Card>
</div>
