<script lang="ts">
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Field from '#lib/components/ui/Field.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import Switch from '#lib/components/ui/Switch.svelte';
	import { chatModels, dot, providers } from './data';

	// v: 'a' keeps every chat model in one list on the Chat job; 'b' switches
	// models on under each provider and picks the default on the Chat job.
	// add: the Add a model form is open (a).
	let { v, add = false }: { v: 'a' | 'b'; add?: boolean } = $props();

	const offered = new Set(chatModels.map((m) => m.model));
	const named = Object.fromEntries(chatModels.map((m) => [m.model, m]));
	const ctx: Record<string, string> = {
		'claude-sonnet-5-5': 'Tools · 1M context',
		'claude-opus-5-5': 'Tools · 1M context',
		'claude-haiku-5-5': 'Tools · 200k context',
		'claude-fable-5-2': 'Tools · 1M context',
		'claude-sonnet-5': 'Tools · 200k context',
		'claude-haiku-5': 'Tools · 200k context'
	};
</script>

{#snippet health(tone: 'good' | 'bad' | 'quiet', text: string)}
	<span role="status" class="flex items-center gap-2 text-sm">
		<span aria-hidden="true" class="size-2 shrink-0 rounded-full {dot[tone]}"></span>{text}
	</span>
{/snippet}

{#snippet chevron(up = false)}
	<svg
		aria-hidden="true"
		class={['size-3.5 shrink-0', up && 'rotate-180']}
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="2.2"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path d="m6 9 6 6 6-6" />
	</svg>
{/snippet}

<!-- A job row as Settings shows it today (JobCard), for the jobs that keep one model. -->
{#snippet job(
	label: string,
	what: string,
	provider: string,
	model: string,
	state: { tone: 'good' | 'bad' | 'quiet'; text: string },
	hint: string,
	check = true
)}
	<div class="@container p-5">
		<div class="grid gap-x-6 gap-y-3 @xl:grid-cols-2 @3xl:grid-cols-[14rem_1fr_1fr]">
			<div
				class="grid content-start items-center gap-x-4 gap-y-1 @xl:col-span-2 @xl:grid-cols-[1fr_auto] @3xl:col-span-1 @3xl:row-span-2 @3xl:grid-cols-1"
			>
				<h4 class="text-lg font-semibold">{label}</h4>
				<div
					class="order-last flex min-h-8 items-center gap-3 text-sm @xl:order-none @3xl:order-last"
				>
					{@render health(state.tone, state.text)}
					{#if check}<Button size="sm" variant="outline">Check again</Button>{/if}
				</div>
				<p class="text-sm text-muted-fg @xl:col-span-2 @3xl:col-span-1">{what}</p>
			</div>
			<Field label="Provider">
				<Select value={provider}><option>{provider}</option></Select>
			</Field>
			<Field label="Model" {hint}>
				<Select value={model}><option>{model}</option></Select>
			</Field>
		</div>
	</div>
{/snippet}

<PageHeader
	title="AI models"
	description="Pick a model for each job, then manage the providers they come from."
/>

<div class="flex flex-col gap-8">
	<section class="flex flex-col gap-3">
		<div class="flex flex-col gap-1">
			<h3 class="text-xl font-semibold">What each job uses</h3>
			<p class="text-sm text-muted-fg">Changes save as you pick.</p>
		</div>
		<div class="flex flex-col divide-y rounded-lg border bg-surface">
			{#if v === 'a'}
				<!-- Chat: the models people can pick, in the order they see them. -->
				<div class="@container p-5">
					<div class="grid gap-x-6 gap-y-4 @3xl:grid-cols-[14rem_1fr]">
						<div class="flex flex-col gap-1">
							<h4 class="text-lg font-semibold">Chat</h4>
							<div class="flex min-h-8 items-center gap-3">
								{@render health('good', '2 of 3 working')}
								<Button size="sm" variant="outline">Check all</Button>
							</div>
							<p class="text-sm text-muted-fg">
								Talks with you and drafts collections. People pick one of these when they chat; new
								chats start on the default.
							</p>
						</div>
						<div class="flex min-w-0 flex-col gap-3">
							<ul aria-label="Chat models" class="divide-y rounded-md border">
								{#each chatModels as m (m.id)}
									<li class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3">
										<div class="flex min-w-0 flex-1 basis-60 flex-col gap-0.5">
											<span class="flex flex-wrap items-center gap-2 font-medium">
												{m.name}
												{#if m.isDefault}<Badge tone="accent">Default</Badge>{/if}
												<Badge>{m.local ? 'Local' : 'Cloud'}</Badge>
											</span>
											<span class="truncate text-xs text-muted-fg">
												“{m.note}” · <span class="font-mono">{m.model}</span> on {m.provider}
											</span>
										</div>
										{@render health(m.health.tone, m.health.text)}
										<div class="flex items-center gap-2">
											{#if !m.isDefault}
												<Button size="sm" variant="outline">Make default</Button>
											{/if}
											<Button size="sm" variant="ghost">Edit</Button>
										</div>
									</li>
								{/each}
							</ul>
							{#if add}
								<section
									aria-label="Add a chat model"
									class="flex flex-col gap-4 rounded-md border border-dashed p-4"
								>
									<p class="text-sm font-medium">Add a model people can pick</p>
									<div class="grid gap-x-4 gap-y-3 @xl:grid-cols-2">
										<Field label="Provider">
											<Select value="Homelab Ollama"><option>Homelab Ollama</option></Select>
										</Field>
										<Field label="Model" hint="Reports tools and a 32k context.">
											<Select value="gemma4:12b"><option>gemma4:12b</option></Select>
										</Field>
										<Field label="Name people see">
											<Input value="Gemma 4" />
										</Field>
										<Field label="Note people see" hint="Optional. A few words on when to pick it.">
											<Input value="Good with older films" />
										</Field>
									</div>
									<div class="flex flex-wrap items-center justify-end gap-2">
										<span class="mr-auto text-xs text-muted-fg">
											Adding it checks that it can use chat's tools.
										</span>
										<Button size="sm" variant="ghost">Cancel</Button>
										<Button size="sm">Add and check</Button>
									</div>
								</section>
							{:else}
								<div><Button size="sm" variant="outline">Add a model</Button></div>
							{/if}
						</div>
					</div>
				</div>
			{:else}
				<!-- Chat: only the default here; the models are switched on per provider. -->
				<div class="@container p-5">
					<div class="grid gap-x-6 gap-y-3 @3xl:grid-cols-[14rem_1fr]">
						<div class="flex flex-col gap-1">
							<h4 class="text-lg font-semibold">Chat</h4>
							<div class="flex min-h-8 items-center gap-3">
								{@render health('good', '2 of 3 working')}
								<Button size="sm" variant="outline">Check all</Button>
							</div>
							<p class="text-sm text-muted-fg">Talks with you and drafts collections.</p>
						</div>
						<div class="flex max-w-md flex-col gap-3">
							<Field
								label="New chats start on"
								hint="People can pick from the 3 models switched on for chat under Providers."
							>
								<Select value="sonnet">
									{#each chatModels as m (m.id)}
										<option value={m.id}>{m.name} · {m.provider}</option>
									{/each}
								</Select>
							</Field>
						</div>
					</div>
				</div>
			{/if}
			{@render job(
				'Auto-categorize',
				'Judges groups in bulk. Needs a 4k-token context window; 6k to 8k judges better.',
				'Anthropic',
				'claude-haiku-5-5',
				{ tone: 'good', text: 'Working' },
				'Reports tools, structured output and a 200k context.'
			)}
			{@render job(
				'Search index',
				'Describes each film so chat can find it by what it is about.',
				'Built-in',
				'granite-embedding-small-english-r2',
				{ tone: 'good', text: '1036 of 1036 films indexed' },
				'The default. It runs inside Mithrandir, so nothing leaves your server.',
				false
			)}
		</div>
	</section>

	<section class="flex flex-col gap-3">
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div class="flex flex-col gap-1">
				<h3 class="text-xl font-semibold">Providers</h3>
				<p class="max-w-prose text-sm text-muted-fg">
					A cloud provider (Anthropic, Google, OpenAI, OpenRouter or any other hosted service)
					receives your movie titles, summaries and chat text. A local server such as Ollama keeps
					them on your network.
				</p>
			</div>
			<Button>Add provider</Button>
		</div>
		<ul aria-label="Providers" class="divide-y overflow-hidden rounded-lg border bg-surface">
			{#each providers as p, i (p.id)}
				{@const chat = p.models.filter((m) => !m.includes('embedding'))}
				{@const on = chat.filter((m) => offered.has(m)).length + (p.id === 'openai' ? 1 : 0)}
				<li class="flex flex-col">
					<div class="flex flex-wrap items-center gap-3 px-4 py-3">
						<div class="flex min-w-0 flex-1 basis-48 flex-col gap-0.5">
							<span class="flex flex-wrap items-center gap-2 font-medium">
								{p.name}
								<Badge>{p.type}</Badge>
								{#if p.key}<Badge tone="accent">Key stored</Badge>{/if}
							</span>
							{#if p.baseUrl}<span class="truncate font-mono text-xs text-muted-fg">
									{p.baseUrl}
								</span>{/if}
							{#if v === 'a'}
								<span class="text-xs text-muted-fg">
									{on}
									{on === 1 ? 'model' : 'models'} offered in chat
								</span>
							{/if}
						</div>
						<div class="flex items-center gap-2">
							<Button size="sm" variant="outline">Test</Button>
							<Button size="sm" variant="outline">Edit</Button>
							<Button size="sm" variant="ghost">Delete</Button>
						</div>
					</div>
					{#if v === 'b'}
						<button
							type="button"
							aria-expanded={i === 0}
							class="flex w-full items-center gap-2 border-t px-4 py-2.5 text-left text-sm text-muted-fg hover:bg-raised hover:text-fg"
						>
							<span class="font-medium text-fg">Chat models</span>
							<span>{on} of {p.id === 'openai' ? 41 : chat.length} switched on</span>
							<span class="ml-auto">{@render chevron(i === 0)}</span>
						</button>
						{#if i === 0}
							<div class="flex flex-col gap-1 border-t px-4 py-3">
								<Input placeholder="Find a model" aria-label="Find a model" class="mb-2 max-w-xs" />
								<ul aria-label="Anthropic chat models" class="flex flex-col divide-y">
									{#each chat as m (m)}
										{@const o = named[m]}
										<li class="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5">
											<Switch checked={!!o} label="Offer {m} in chat" onchange={() => {}} />
											<span class="min-w-44 font-mono text-sm">{m}</span>
											{#if o}
												<Input
													value={o.name}
													aria-label="Name people see"
													class="h-8 basis-full sm:max-w-48 sm:flex-1 sm:basis-auto"
												/>
												{#if o.isDefault}<Badge tone="accent">Default</Badge>{/if}
											{/if}
											<span class="ml-auto text-xs text-muted-fg">{ctx[m]}</span>
										</li>
									{/each}
								</ul>
							</div>
						{/if}
					{/if}
				</li>
			{/each}
			<li class="flex flex-wrap items-center gap-3 px-4 py-3">
				<div class="flex min-w-0 flex-1 flex-col gap-0.5">
					<span class="flex flex-wrap items-center gap-2 font-medium">
						Built-in <Badge>Built-in</Badge>
					</span>
					<span class="text-xs text-muted-fg">
						Runs inside Mithrandir, for the search index only. Nothing to test or edit.
					</span>
				</div>
			</li>
		</ul>
	</section>
</div>
