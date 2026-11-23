<script lang="ts">
	import { page } from '$app/state';
	import SignIn from '$lib/components/SignIn.svelte';
	import { safeReturnTo } from '$lib/signin';
</script>

<SignIn kind="login" returnTo={safeReturnTo(page.url.searchParams.get('returnTo'))} />
