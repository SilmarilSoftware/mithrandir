<script lang="ts">
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import {
		capabilitySummary,
		isEmbedding,
		suggestedEmbedModel,
		type ModelList,
		type ModelSettings
	} from './settings.svelte';

	// Picks one of the models a provider's host lists, or a typed name when the
	// host cannot list them. onpick runs when a choice is made: a pick from the
	// list, or a typed name once the field is left or Enter is pressed.
	// suggestion replaces the default embedding model as the one to suggest
	// for Embed, such as a cloud provider's own.
	let {
		settings,
		providerId,
		value = $bindable(''),
		embed = false,
		hint = '',
		suggestion = '',
		disabled = false,
		onpick
	}: {
		settings: ModelSettings;
		providerId: string;
		value?: string;
		embed?: boolean;
		hint?: string;
		suggestion?: string;
		// A demo instance's fixed settings: the model shows but cannot change.
		disabled?: boolean;
		onpick?: (model: string) => void;
	} = $props();

	const other = '\u0000other';
	let list = $state<ModelList | null>(null);
	let typing = $state(false);

	$effect(() => {
		const id = providerId;
		list = null;
		typing = false;
		if (!id) return;
		settings.models(id).then((l) => {
			if (id === providerId) list = l;
		});
	});

	const listed = $derived(list?.listable && list.models?.length ? list.models : null);
	// The models that fit the job first: embedding models for Embed, the rest otherwise.
	const groups = $derived.by(() => {
		if (!listed) return [];
		const fit = listed.filter((m) => isEmbedding(m) === embed);
		const rest = listed.filter((m) => isEmbedding(m) !== embed);
		const label = (e: boolean) => (e ? 'Embedding models' : 'Chat models');
		return [
			{ label: label(embed), models: fit },
			{ label: label(!embed), models: rest }
		].filter((g) => g.models.length > 0);
	});
	const unlisted = $derived(Boolean(listed && value && !listed.includes(value)));
	const reported = $derived(list?.capabilities?.[value]);
	const embedModel = $derived(suggestion || suggestedEmbedModel);
	// The host's own suggestion (voyage-4-lite for Voyage AI), else the
	// embedding model to suggest for Embed.
	const suggested = $derived(list?.suggested || (embed ? embedModel : ''));
	const status = $derived(
		!providerId
			? 'Pick a provider first.'
			: !list
				? 'Loading models…'
				: list.error
					? `Could not list models: ${list.error} Type a model name.`
					: !listed
						? `This provider does not list its models. Type a model name${list.suggested ? `, such as ${list.suggested}` : ''}.`
						: reported
							? `Reports ${capabilitySummary(reported)}.`
							: hint
	);

	const name = (m: string) => (embed && m === embedModel ? `${m} (suggested)` : m);

	function choose(v: string) {
		if (v === other) {
			typing = true;
			return;
		}
		value = v;
		onpick?.(v);
	}
</script>

<Field label="Model" hint={status}>
	{#if listed && !typing}
		<Select {value} onchange={(e) => choose(e.currentTarget.value)} required {disabled}>
			<option value="" disabled>Pick a model</option>
			{#if unlisted}<option {value}>{value} (not listed)</option>{/if}
			{#each groups as g (g.label)}
				{#if groups.length > 1}
					<optgroup label={g.label}>
						{#each g.models as m (m)}<option value={m}>{name(m)}</option>{/each}
					</optgroup>
				{:else}
					{#each g.models as m (m)}<option value={m}>{name(m)}</option>{/each}
				{/if}
			{/each}
			<option value={other}>Type another name…</option>
		</Select>
	{:else}
		<Input
			bind:value
			required
			disabled={disabled || !providerId}
			placeholder={suggested}
			onchange={() => value && onpick?.(value)}
		/>
	{/if}
</Field>
