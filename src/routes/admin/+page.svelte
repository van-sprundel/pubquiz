<script lang="ts">
	import { onMount } from "svelte";
	import { goto } from "$app/navigation";
	import { t } from "$lib/i18n";
	import LanguageSwitcher from "$lib/components/LanguageSwitcher.svelte";

	let password = $state("");
	let error = $state("");
	let loading = $state(false);

	onMount(() => {
		const isAdmin = localStorage.getItem("isAdmin");
		if (isAdmin === "true") {
			goto("/admin/dashboard");
		}
	});

	async function handleSubmit(e: Event) {
		e.preventDefault();
		error = "";
		loading = true;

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
			error = $t("admin.login.invalidPassword");
			loading = false;
		}
	}
</script>

<div class="full-height">
	<div class="card" style="max-width: 400px; width: 100%;">
		<div class="flex justify-between items-center mb-2">
			<h1 class="text-center" style="margin-bottom: 0;">{$t("admin.login.title")}</h1>
			<LanguageSwitcher />
		</div>
		<p class="text-center text-muted mb-2">{$t("admin.login.subtitle")}</p>

		<form onsubmit={handleSubmit}>
			<div class="input-group">
				<input
					type="password"
					placeholder={$t("admin.login.passwordPlaceholder")}
					bind:value={password}
					disabled={loading}
				/>
			</div>

			{#if error}
				<p class="text-error text-center mb-2">{error}</p>
			{/if}

			<button type="submit" style="width: 100%;" disabled={loading || !password}>
				{loading ? $t("admin.login.loggingIn") : $t("admin.login.loginButton")}
			</button>
		</form>

		<p class="text-center text-muted mt-2" style="font-size: 0.875rem;">
			<a href="/" style="color: var(--text-muted);">{$t("admin.login.backToQuiz")}</a>
		</p>
	</div>
</div>
