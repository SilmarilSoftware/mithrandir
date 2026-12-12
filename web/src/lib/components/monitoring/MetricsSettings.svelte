<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Switch from '../ui/Switch.svelte';

	type Settings = components['schemas']['MetricsSettings'];

	let {
		settings,
		origin = typeof location === 'undefined' ? '' : location.origin
	}: {
		/** The settings as the page loaded them. */
		settings: Settings;
		/** The address this page is open at, which the scrape URL uses. */
		origin?: string;
	} = $props();

	let current = $state<Settings | null>(null);
	/** A token just made: shown until the page is left, never again. */
	let token = $state('');
	let copied = $state('');
	let busy = $state(false);
	let failure = $state('');

	const shown = $derived(current ?? settings);
	const scrapeURL = $derived(origin + '/metrics');
	const snippet = $derived.by(() => {
		const url = new URL(scrapeURL);
		const lines = [
			'scrape_configs:',
			'  - job_name: mithrandir',
			`    scheme: ${url.protocol.replace(':', '')}`
		];
		if (shown.hasToken) {
			lines.push('    authorization:', `      credentials: ${token || '<your token>'}`);
		}
		lines.push('    static_configs:', `      - targets: ["${url.host}"]`);
		return lines.join('\n');
	});

	async function run(
		call: () => Promise<{ data?: Settings & { token?: string }; error?: unknown }>,
		fallback: string
	) {
		busy = true;
		failure = '';
		const { data, error } = await call();
		busy = false;
		if (!data) return (failure = problemDetail(error, fallback));
		current = { enabled: data.enabled, hasToken: data.hasToken };
		token = data.token ?? '';
		copied = '';
	}

	const turn = (enabled: boolean) =>
		run(
			() => api.PUT('/api/v1/admin/metrics-settings', { body: { enabled } }),
			'Could not change the setting.'
		);
	const makeToken = () =>
		run(() => api.POST('/api/v1/admin/metrics-settings/token'), 'Could not make a token.');
	const removeToken = () =>
		run(() => api.DELETE('/api/v1/admin/metrics-settings/token'), 'Could not remove the token.');

	async function copy(what: string, value: string) {
		try {
			await navigator.clipboard.writeText(value);
			copied = what;
		} catch {
			// No clipboard (an insecure origin, or the browser refused): the
			// value stays on screen to copy by hand.
		}
	}
</script>

<div class="flex flex-col gap-6">
	<Card
		title="Prometheus metrics"
		description="Serve Mithrandir's metrics at /metrics for Prometheus to scrape. A change applies at once."
	>
		<div class="flex items-center justify-between gap-4 text-sm">
			<span>{shown.enabled ? 'On' : 'Off'}</span>
			<Switch
				label="Serve metrics at /metrics"
				checked={shown.enabled}
				disabled={busy}
				onchange={turn}
			/>
		</div>
	</Card>

	<Card
		title="Token"
		description="With a token, Prometheus must send it to read /metrics, from anywhere. Without one, only this machine and your trusted proxies can read it."
	>
		{#if token}
			<div class="flex flex-col gap-2">
				<p class="text-sm font-medium">Copy this token now. It won't be shown again.</p>
				<div class="flex flex-wrap items-center gap-2">
					<code
						data-testid="metrics-token"
						class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all"
					>
						{token}
					</code>
					<Button
						variant="outline"
						size="sm"
						aria-label="Copy token"
						onclick={() => copy('token', token)}
					>
						{copied === 'token' ? 'Copied' : 'Copy'}
					</Button>
				</div>
			</div>
		{:else if shown.hasToken}
			<p class="text-sm">A token is set. Only Prometheus jobs that send it can read /metrics.</p>
		{:else}
			<p class="text-sm">No token.</p>
		{/if}
		<div class="flex flex-wrap gap-2">
			{#if shown.hasToken}
				<Button variant="outline" size="sm" disabled={busy} onclick={makeToken}>
					Replace token
				</Button>
				<Button variant="outline" size="sm" disabled={busy} onclick={removeToken}>
					Remove token
				</Button>
			{:else}
				<Button size="sm" disabled={busy} onclick={makeToken}>Make token</Button>
			{/if}
		</div>
		{#if shown.hasToken}
			<p class="text-sm text-muted-fg">
				Replacing or removing the token stops the old one at once.
			</p>
		{/if}
	</Card>

	<Card title="Scrape it" description="Add this job to your Prometheus configuration.">
		<div class="flex flex-wrap items-center gap-2">
			<code
				data-testid="scrape-url"
				class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all"
			>
				{scrapeURL}
			</code>
		</div>
		<pre
			data-testid="prometheus-snippet"
			class="overflow-x-auto rounded-md bg-muted px-3 py-2 text-sm"><code>{snippet}</code></pre>
		<div>
			<Button variant="outline" size="sm" onclick={() => copy('snippet', snippet)}>
				{copied === 'snippet' ? 'Copied' : 'Copy configuration'}
			</Button>
		</div>
	</Card>

	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
</div>
