<script lang="ts">
	import type { Socket } from "socket.io-client";
	import { onDestroy, onMount } from "svelte";
	import { browser } from "$app/environment";
	import { createSocket } from "$lib/socket-client";
	import { t } from "$lib/i18n";
	import type {
		ClientToServerEvents,
		ServerToClientEvents,
		ScoreboardEntry,
	} from "$lib/socket-types";

	let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null = null;
	let connected = $state(false);
	let authenticated = $state(false);

	let scoreboard = $state<ScoreboardEntry[]>([]);
	let revealedCount = $state(0);
	let isRevealing = $state(false);
	let autoReveal = $state(false);

	// Reveal animation timing
	const REVEAL_DELAY = 1500; // ms between each reveal

	onMount(() => {
		if (!browser) return;

		socket = createSocket();
		if (!socket) return;

		socket.on("connect", () => {
			connected = true;
			// Try to authenticate as admin to receive scoreboard updates
			const savedPassword = localStorage.getItem("adminPassword");
			if (savedPassword) {
				socket?.emit("admin-auth", savedPassword, (success) => {
					authenticated = success;
				});
			}
		});

		socket.on("disconnect", () => {
			connected = false;
		});

		socket.on("scoreboard-data", (data) => {
			// Sort by total points descending
			scoreboard = data.sort((a, b) => b.totalPoints - a.totalPoints);
		});

		// Request initial scoreboard
		loadScoreboard();
	});

	onDestroy(() => {
		socket?.disconnect();
	});

	async function loadScoreboard() {
		const token = localStorage.getItem("adminToken");
		if (!token) return;

		try {
			const response = await fetch("/api/admin/scoreboard", {
				headers: { Authorization: `Bearer ${token}` },
			});
			const data = await response.json();
			if (data.scoreboard) {
				scoreboard = data.scoreboard.sort(
					(a: ScoreboardEntry, b: ScoreboardEntry) => b.totalPoints - a.totalPoints
				);
			}
		} catch (err) {
			console.error("Failed to load scoreboard:", err);
		}
	}

	function startReveal() {
		if (scoreboard.length === 0) return;

		isRevealing = true;
		revealedCount = 0;

		// Reveal from bottom to top (lowest scores first)
		revealNext();
	}

	function revealNext() {
		if (revealedCount >= scoreboard.length) {
			isRevealing = false;
			return;
		}

		revealedCount++;

		if (autoReveal && revealedCount < scoreboard.length) {
			setTimeout(revealNext, REVEAL_DELAY);
		}
	}

	function revealAll() {
		revealedCount = scoreboard.length;
		isRevealing = false;
	}

	function resetReveal() {
		revealedCount = 0;
		isRevealing = false;
	}

	function toggleAutoReveal() {
		autoReveal = !autoReveal;
		if (autoReveal && isRevealing) {
			setTimeout(revealNext, REVEAL_DELAY);
		}
	}

	// Get display order (reversed for reveal from bottom)
	function getDisplayIndex(index: number): number {
		return scoreboard.length - 1 - index;
	}

	function isRevealed(index: number): boolean {
		const displayIndex = getDisplayIndex(index);
		return displayIndex < revealedCount;
	}

	function getRankClass(index: number): string {
		if (index === 0) return "gold";
		if (index === 1) return "silver";
		if (index === 2) return "bronze";
		return "";
	}
</script>

<svelte:head>
	<title>{$t("scoreboard.title")} - Pub Quiz</title>
</svelte:head>

<div class="scoreboard-page">
	<div class="scoreboard-header">
		<h1>{$t("scoreboard.title")}</h1>
		<div class="controls">
			{#if revealedCount === 0}
				<button class="accent" onclick={startReveal}>
					{$t("scoreboard.startReveal")}
				</button>
			{:else if revealedCount < scoreboard.length}
				<button onclick={revealNext} disabled={autoReveal}>
					{$t("scoreboard.revealNext")} ({scoreboard.length - revealedCount} {$t("scoreboard.remaining")})
				</button>
				<button class="secondary" onclick={toggleAutoReveal}>
					{autoReveal ? $t("scoreboard.pauseAuto") : $t("scoreboard.autoReveal")}
				</button>
				<button class="secondary" onclick={revealAll}>
					{$t("scoreboard.revealAll")}
				</button>
			{:else}
				<button class="secondary" onclick={resetReveal}>
					{$t("scoreboard.reset")}
				</button>
			{/if}
			<button class="small secondary" onclick={loadScoreboard}>
				{$t("common.refresh")}
			</button>
		</div>
	</div>

	<div class="scoreboard-list">
		{#each scoreboard as entry, i}
			<div
				class="scoreboard-entry {getRankClass(i)}"
				class:revealed={isRevealed(i)}
				class:hidden={!isRevealed(i)}
				style="--delay: {getDisplayIndex(i) * 50}ms"
			>
				<span class="rank">#{i + 1}</span>
				<span class="team-name">{entry.teamName}</span>
				<span class="points">{entry.totalPoints}</span>
			</div>
		{/each}

		{#if scoreboard.length === 0}
			<p class="no-scores">{$t("scoreboard.noScores")}</p>
		{/if}
	</div>
</div>

<style>
	.scoreboard-page {
		min-height: 100vh;
		background: linear-gradient(135deg, var(--secondary) 0%, #0a3040 100%);
		padding: 2rem;
		color: white;
	}

	.scoreboard-header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		margin-bottom: 2rem;
		flex-wrap: wrap;
		gap: 1rem;
	}

	.scoreboard-header h1 {
		color: white;
		font-size: 2.5rem;
		margin: 0;
	}

	.controls {
		display: flex;
		gap: 0.75rem;
		flex-wrap: wrap;
	}

	.scoreboard-list {
		max-width: 800px;
		margin: 0 auto;
	}

	.scoreboard-entry {
		display: flex;
		align-items: center;
		background: rgba(255, 255, 255, 0.1);
		backdrop-filter: blur(10px);
		border-radius: 12px;
		padding: 1.25rem 1.5rem;
		margin-bottom: 0.75rem;
		transform: translateX(0);
		opacity: 1;
		transition: all 0.5s cubic-bezier(0.34, 1.56, 0.64, 1);
		transition-delay: var(--delay);
	}

	.scoreboard-entry.hidden {
		transform: translateX(100px);
		opacity: 0;
	}

	.scoreboard-entry.revealed {
		animation: slideIn 0.6s cubic-bezier(0.34, 1.56, 0.64, 1) forwards;
	}

	@keyframes slideIn {
		from {
			transform: translateX(100px);
			opacity: 0;
		}
		to {
			transform: translateX(0);
			opacity: 1;
		}
	}

	.scoreboard-entry.gold {
		background: linear-gradient(135deg, #ffd700 0%, #ffb300 100%);
		color: #1a1a1a;
		font-size: 1.4rem;
		padding: 1.5rem 2rem;
	}

	.scoreboard-entry.silver {
		background: linear-gradient(135deg, #c0c0c0 0%, #a0a0a0 100%);
		color: #1a1a1a;
		font-size: 1.25rem;
		padding: 1.4rem 1.75rem;
	}

	.scoreboard-entry.bronze {
		background: linear-gradient(135deg, #cd7f32 0%, #a56028 100%);
		color: white;
		font-size: 1.15rem;
		padding: 1.35rem 1.6rem;
	}

	.rank {
		font-weight: 700;
		min-width: 60px;
		font-size: inherit;
	}

	.team-name {
		flex: 1;
		font-weight: 500;
	}

	.points {
		font-weight: 700;
		font-size: 1.25em;
	}

	.scoreboard-entry.gold .points,
	.scoreboard-entry.silver .points {
		color: inherit;
	}

	.scoreboard-entry:not(.gold):not(.silver):not(.bronze) .points {
		color: var(--accent);
	}

	.no-scores {
		text-align: center;
		color: rgba(255, 255, 255, 0.6);
		font-size: 1.25rem;
		padding: 3rem;
	}
</style>
