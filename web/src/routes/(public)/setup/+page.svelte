<script lang="ts">
	import { page } from '$app/state';
	import SignIn from '$lib/components/signin/SignIn.svelte';
	import { capabilityFrom } from '$lib/signin';
</script>

<!-- The setup link is /setup#<capability>; the fragment never reaches the server. -->
<SignIn kind="setup" capability={capabilityFrom(page.url.hash)} />
