<script lang="ts">
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
</script>

<!-- Holds the menu's place until the on/off switches land (issue #208). -->
<PageHeader title="Libraries" description="Choose which libraries Mithrandir organises." />
<EmptyState title="Library switches are on their way">
	Soon you will turn each library on or off here.
</EmptyState>
