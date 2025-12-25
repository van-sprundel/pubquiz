<script lang="ts">
	import { onMount } from "svelte";
	import { goto } from "$app/navigation";
	import { browser } from "$app/environment";

	onMount(() => {
		if (browser) {
			goto("/display", { replaceState: true });
		}
	});
</script>

<div style="display: flex; justify-content: center; align-items: center; height: 100vh;">
	<p>Redirecting to display...</p>
</div>
