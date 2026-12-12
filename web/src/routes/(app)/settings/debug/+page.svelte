<script lang="ts">
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
</script>

<PageHeader
	title="Debug"
	description="See what Mithrandir sent to the model when an answer looks wrong."
/>
<p class="max-w-prose text-sm text-muted-fg">
	Each answer in a chat you started has a Debug link. It opens the prompt, the tools offered and
	what the model sent back for that turn. Only your last few turns are kept.
</p>
