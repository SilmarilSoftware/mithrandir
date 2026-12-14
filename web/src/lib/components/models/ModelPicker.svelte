<script lang="ts">
	import Field from '#lib/components/ui/Field.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Dropdown from '#lib/components/ui/Dropdown.svelte';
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
	// The embedding model to suggest for Embed.
	const suggested = $derived(embed ? embedModel : '');
	const status = $derived(
		!providerId
			? 'Pick a provider first.'
			: !list
				? 'Loading models…'
				: list.error
					? `${list.error} Type a model name.`
					: !listed
						? `This provider does not list its models. Type a model name${suggested ? `, such as ${suggested}` : ''}.`
						: reported
							? `Reports ${capabilitySummary(reported)}.`
							: hint
	);

	const name = (m: string) => (embed && m === embedModel ? `${m} (suggested)` : m);
	const option = (m: string) => ({ value: m, label: name(m) });
	// A stored name the host no longer lists stays first, and typing another
	// name is always last.
	const extra = $derived([
		...(unlisted ? [{ value, label: `${value} (not listed)` }] : []),
		...(groups.length > 1 ? [] : (groups[0]?.models ?? []).map(option))
	]);
	const typed = { value: other, label: 'Type another name…' };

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
		<Dropdown
			label="Model"
			{value}
			placeholder="Pick a model"
			options={groups.length > 1 ? extra : [...extra, typed]}
			groups={groups.length > 1
				? [
						...groups.map((g) => ({ heading: g.label, options: g.models.map(option) })),
						{ heading: 'Other', options: [typed] }
					]
				: []}
			onpick={choose}
			{disabled}
		/>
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
