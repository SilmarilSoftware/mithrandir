<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import Badge from '../ui/Badge.svelte';
	import Card from '../ui/Card.svelte';
	import BarChart from './BarChart.svelte';
	import ChatReplies from './ChatReplies.svelte';
	import Housekeeping from './Housekeeping.svelte';
	import PlexHealth from './PlexHealth.svelte';
	import ProposalsByModel from './ProposalsByModel.svelte';
	import Stat from './Stat.svelte';
	import { count, foldSeries, percent, plural, size } from './format.ts';

	type Report = components['schemas']['UsageOutputBody'];

	// Settings › Usage: what this instance has now and what people did in
	// the period, from its own database.
	let { report }: { report: Report } = $props();

	const t = $derived(report.totals);
	const buckets = $derived(report.buckets ?? []);
	const models = $derived(report.models ?? []);
	const users = $derived(report.users ?? []);
	const sum = (xs: number[] | null) => (xs ?? []).reduce((a, b) => a + b, 0);

	const starts = $derived([
		{ name: 'New chat', values: report.chats.new ?? [] },
		{ name: 'From a collection', values: report.chats.fromCollection ?? [] },
		{ name: 'From a movie or show', values: report.chats.fromFilm ?? [] }
	]);
	const messages = $derived([{ name: 'Messages', values: report.chats.messages ?? [] }]);
	const active = $derived([
		{ name: 'Server owners', values: report.activity.owners ?? [] },
		{ name: 'Shared users', values: report.activity.shared ?? [] }
	]);
	// A model two providers serve is named with its provider, so each
	// series keeps its own name.
	const tokens = $derived(
		foldSeries(
			models.map((m) => ({
				name:
					models.filter((o) => o.model === m.model).length > 1
						? `${m.model} (${m.provider})`
						: m.model,
				values: m.tokens ?? []
			}))
		)
	);
	const tokenTotal = $derived(models.reduce((n, m) => n + m.inputTokens + m.outputTokens, 0));
	const v = $derived(report.vectors);
</script>

<div class="flex flex-col gap-6">
	<dl class="grid grid-cols-2 gap-3 lg:grid-cols-4">
		<Stat
			label="People"
			value={count(t.users)}
			note="{count(t.owners)} own a server · {count(t.sharedUsers)} shared"
		/>
		<Stat
			label="Plex servers"
			value={count(t.servers)}
			note={plural(t.libraries, 'library', 'libraries')}
		/>
		<Stat label="Titles" value={count(t.films)} note="{count(t.searchable)} searchable" />
		<Stat
			label="Collections"
			value={count(t.collections)}
			note="{count(t.autoApply)} with auto-add on"
		/>
		<Stat label="Playlists" value={count(t.playlists)} />
		<Stat
			label="Chats"
			value={count(t.chats)}
			note="{plural(sum(report.chats.messages), 'message')} in this period"
		/>
		<Stat label="Model tokens" value={count(tokenTotal)} note="in this period" />
		<Stat
			label="Search vectors"
			value={count(v.stored)}
			note={v.stored
				? `${v.dimensions ? `${v.dimensions} dimensions · ` : ''}${size(v.bytes)}`
				: undefined}
		/>
	</dl>

	<div class="grid gap-6 lg:grid-cols-2">
		<Card
			class="min-w-0"
			title="Active people"
			description="People who used Mithrandir, each counted once a {report.bucketDays > 1
				? 'week'
				: 'day'}."
		>
			<BarChart
				label="Active people"
				unit="people"
				{buckets}
				bucketDays={report.bucketDays}
				series={active}
			/>
			<p class="text-sm text-muted-fg">
				{plural(report.activity.people, 'person', 'people')} in this period, {count(
					report.activity.lastWeek
				)} in the last 7 days.
			</p>
		</Card>
		<Card
			class="min-w-0"
			title="Chats started"
			description="New conversations, and where people started them. Deleted chats are not counted."
		>
			<BarChart
				label="Chats started"
				unit="chats"
				{buckets}
				bucketDays={report.bucketDays}
				series={starts}
			/>
		</Card>
		<Card class="min-w-0" title="Messages sent" description="What people asked in chat.">
			<BarChart
				label="Messages sent"
				unit="messages"
				{buckets}
				bucketDays={report.bucketDays}
				series={messages}
			/>
		</Card>
		<ChatReplies replies={report.replies} />
	</div>

	<Card
		title="Model tokens"
		description="Input and output tokens of every model call, by model: chat, categorizing, search and provider tests. From cache is the input a host read from its prompt cache, which it bills for less."
	>
		<BarChart
			label="Model tokens"
			unit="tokens"
			{buckets}
			bucketDays={report.bucketDays}
			series={tokens}
		/>
		{#if models.length}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm tabular-nums">
					<caption class="sr-only">Model calls in this period</caption>
					<thead class="text-muted-fg">
						<tr>
							<th class="py-2 pr-4 font-medium">Model</th>
							<th class="py-2 pr-4 text-right font-medium">Calls</th>
							<th class="py-2 pr-4 text-right font-medium">Input</th>
							<th class="py-2 pr-4 text-right font-medium">Output</th>
							<th class="py-2 pr-4 text-right font-medium">From cache</th>
							<th class="py-2 text-right font-medium">Failed</th>
						</tr>
					</thead>
					<tbody>
						{#each models as m (m.provider + '\u0000' + m.model)}
							<tr class="border-t">
								<th class="py-2 pr-4 font-normal">
									<span class="block font-medium whitespace-nowrap">{m.model}</span>
									<span class="block text-xs text-muted-fg">{m.provider}</span>
								</th>
								<td class="py-2 pr-4 text-right">{count(m.calls)}</td>
								<td class="py-2 pr-4 text-right">{count(m.inputTokens)}</td>
								<td class="py-2 pr-4 text-right">{count(m.outputTokens)}</td>
								<td class="py-2 pr-4 text-right whitespace-nowrap">
									{count(m.cacheReadTokens)}
									{#if m.cacheReadTokens}<span class="text-xs text-muted-fg">
											{percent(m.cacheReadTokens, m.inputTokens)}
										</span>{/if}
								</td>
								<td class="py-2 text-right whitespace-nowrap">
									{count(m.failedCalls)}
									{#if m.timedOut}<span class="text-xs text-muted-fg">
											{m.timedOut} timed out
										</span>{/if}
								</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</Card>

	<ProposalsByModel proposals={report.proposals ?? []} />

	<PlexHealth plex={report.plex} {buckets} bucketDays={report.bucketDays} />

	<Card title="People" description="What each person has connected and made. Counts only.">
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm tabular-nums">
				<caption class="sr-only">People</caption>
				<thead class="text-muted-fg">
					<tr>
						<th class="py-2 pr-4 font-medium">Name</th>
						<th class="py-2 pr-4 text-right font-medium">Servers</th>
						<th class="py-2 pr-4 text-right font-medium">Libraries</th>
						<th class="py-2 pr-4 text-right font-medium">Titles</th>
						<th class="py-2 pr-4 text-right font-medium">Chats</th>
						<th class="py-2 pr-4 text-right font-medium">Collections</th>
						<th class="py-2 text-right font-medium">Playlists</th>
					</tr>
				</thead>
				<tbody>
					{#each users as u (u.id)}
						<tr class="border-t">
							<th class="py-2 pr-4 font-normal whitespace-nowrap">
								<span class="font-medium">{u.name}</span>
								{#if u.role === 'admin'}<Badge>Admin</Badge>{/if}
								{#if u.disabled}<Badge tone="danger">Disabled</Badge>{/if}
							</th>
							<td class="py-2 pr-4 text-right whitespace-nowrap">
								{u.ownedServers + u.sharedServers}
								{#if u.ownedServers + u.sharedServers}
									<span class="text-xs text-muted-fg">
										{u.ownedServers && u.sharedServers
											? `${u.ownedServers} owned`
											: u.ownedServers
												? 'owner'
												: 'shared'}
									</span>
								{/if}
							</td>
							<td class="py-2 pr-4 text-right">{count(u.libraries)}</td>
							<td class="py-2 pr-4 text-right">{count(u.films)}</td>
							<td class="py-2 pr-4 text-right">{count(u.chats)}</td>
							<td class="py-2 pr-4 text-right">
								{count(u.collections)}
								{#if u.autoApply}<span class="text-xs text-muted-fg">
										{u.autoApply} auto-add
									</span>{/if}
							</td>
							<td class="py-2 text-right">{count(u.playlists)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	</Card>

	<div class="grid gap-6 lg:grid-cols-2">
		<Card
			class="min-w-0"
			title="Search index"
			description="The vectors that let chat search movies and shows by meaning. Each title's vector is stored once, however many people have it."
		>
			<dl class="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
				<dt class="text-muted-fg">Searchable titles</dt>
				<dd>{count(t.searchable)} of {count(t.films)}</dd>
				<dt class="text-muted-fg">Vectors</dt>
				<dd>{count(v.stored)}{v.dimensions ? `, ${v.dimensions} dimensions each` : ''}</dd>
				<dt class="text-muted-fg">Size</dt>
				<dd>{size(v.bytes)}</dd>
				{#if v.earlier}
					<dt class="text-muted-fg">From earlier models</dt>
					<dd>{count(v.earlier)} vectors, {size(v.earlierBytes)}, from models no index uses now</dd>
				{/if}
			</dl>
		</Card>
		<Housekeeping housekeeping={report.housekeeping} films={t.films} searchable={t.searchable} />
	</div>
</div>
