<script lang="ts">
	import { page } from '$app/state';
	import SignIn from '#lib/components/signin/SignIn.svelte';
	import { capabilityFrom } from '#lib/signin.ts';
</script>

<!-- An invitation link is /invite#<capability>; the fragment never reaches the server. -->
<SignIn kind="member" capability={capabilityFrom(page.url.hash)} />
