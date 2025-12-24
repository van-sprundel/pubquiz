<script lang="ts">
	import { locale, setLocale, supportedLocales } from '$lib/i18n';
	import { browser } from '$app/environment';

	async function changeLocale(newLocale: string) {
		await setLocale(newLocale);
		if (browser) {
			localStorage.setItem('locale', newLocale);
		}
	}
</script>

<div class="language-switcher">
	{#each supportedLocales as loc}
		<button
			class="lang-btn"
			class:active={$locale === loc.code}
			onclick={() => changeLocale(loc.code)}
		>
			{loc.code.toUpperCase()}
		</button>
	{/each}
</div>

<style>
	.language-switcher {
		display: flex;
		gap: 0.25rem;
	}

	.lang-btn {
		padding: 0.25rem 0.5rem;
		font-size: 0.75rem;
		background: transparent;
		border: 1px solid var(--border);
		color: var(--text-muted);
		min-width: auto;
	}

	.lang-btn:hover {
		background: var(--bg-light);
		transform: none;
	}

	.lang-btn.active {
		background: var(--secondary);
		color: white;
		border-color: var(--secondary);
	}
</style>
