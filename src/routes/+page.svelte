<script lang="ts">
	import { goto } from '$app/navigation';
	import { browser } from '$app/environment';
	import { onMount } from 'svelte';

	let code = $state('');
	let error = $state('');
	let loading = $state(false);

	onMount(() => {
		// Check if already joined
		const savedCode = localStorage.getItem('teamCode');
		if (savedCode) {
			goto('/play');
		}
	});

	async function handleSubmit(e: Event) {
		e.preventDefault();
		error = '';
		loading = true;

		if (code.length !== 4 || !/^\d+$/.test(code)) {
			error = 'Please enter a valid 4-digit code';
			loading = false;
			return;
		}

		// Validate code with server
		const response = await fetch('/api/validate-code', {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ code })
		});

		const data = await response.json();

		if (data.valid) {
			localStorage.setItem('teamCode', code);
			localStorage.setItem('teamName', data.teamName);
			goto('/play');
		} else {
			error = data.error || 'Invalid team code';
			loading = false;
		}
	}

	function handleInput(e: Event) {
		const input = e.target as HTMLInputElement;
		// Only allow digits
		input.value = input.value.replace(/\D/g, '').slice(0, 4);
		code = input.value;
	}
</script>

<div class="full-height">
	<div class="card" style="max-width: 400px; width: 100%;">
		<h1 class="text-center">Pub Quiz</h1>
		<p class="text-center text-muted mb-2">Enter your team code to join</p>

		<form onsubmit={handleSubmit}>
			<div class="input-group">
				<input
					type="text"
					class="code-input"
					placeholder="0000"
					maxlength="4"
					value={code}
					oninput={handleInput}
					style="margin: 0 auto; display: block;"
					disabled={loading}
				/>
			</div>

			{#if error}
				<p class="text-error text-center mb-2">{error}</p>
			{/if}

			<button type="submit" style="width: 100%;" disabled={loading || code.length !== 4}>
				{loading ? 'Joining...' : 'Join Quiz'}
			</button>
		</form>

		<p class="text-center text-muted mt-2" style="font-size: 0.875rem;">
			<a href="/admin" style="color: var(--text-muted);">Admin access</a>
		</p>
	</div>
</div>
