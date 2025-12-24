<script lang="ts">
import { onMount } from "svelte";
import { goto } from "$app/navigation";

const password = $state("");
let _error = $state("");
let _loading = $state(false);

onMount(() => {
	const isAdmin = localStorage.getItem("isAdmin");
	if (isAdmin === "true") {
		goto("/admin/dashboard");
	}
});

async function _handleSubmit(e: Event) {
	e.preventDefault();
	_error = "";
	_loading = true;

	const response = await fetch("/api/admin/auth", {
		method: "POST",
		headers: { "Content-Type": "application/json" },
		body: JSON.stringify({ password }),
	});

	const data = await response.json();

	if (data.success) {
		localStorage.setItem("isAdmin", "true");
		localStorage.setItem("adminToken", data.token);
		localStorage.setItem("adminPassword", password);
		goto("/admin/dashboard");
	} else {
		_error = "Invalid password";
		_loading = false;
	}
}
</script>

<div class="full-height">
	<div class="card" style="max-width: 400px; width: 100%;">
		<h1 class="text-center">Admin Login</h1>
		<p class="text-center text-muted mb-2">Enter the admin password</p>

		<form onsubmit={handleSubmit}>
			<div class="input-group">
				<input
					type="password"
					placeholder="Password"
					bind:value={password}
					disabled={loading}
				/>
			</div>

			{#if error}
				<p class="text-error text-center mb-2">{error}</p>
			{/if}

			<button type="submit" style="width: 100%;" disabled={loading || !password}>
				{loading ? 'Logging in...' : 'Login'}
			</button>
		</form>

		<p class="text-center text-muted mt-2" style="font-size: 0.875rem;">
			<a href="/" style="color: var(--text-muted);">Back to quiz</a>
		</p>
	</div>
</div>
