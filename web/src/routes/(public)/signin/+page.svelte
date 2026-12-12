<script lang="ts">
	import { page } from '$app/state';
	import SignIn from '#lib/components/signin/SignIn.svelte';
	import UnknownAddress from '#lib/components/signin/UnknownAddress.svelte';
	import { safeReturnTo } from '#lib/signin.ts';
</script>

<UnknownAddress />
<SignIn kind="login" returnTo={safeReturnTo(page.url.searchParams.get('returnTo'))} />
