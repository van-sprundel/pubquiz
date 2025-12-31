<script lang="ts">
	import type { Socket } from "socket.io-client";
	import { onDestroy, onMount } from "svelte";
	import { browser } from "$app/environment";
	import { createSocket } from "$lib/socket-client";
	import { t } from "$lib/i18n";
	import type {
		ClientToServerEvents,
		ServerToClientEvents,
		QuestionPayload,
		ScoreboardEntry,
		ChatMessage,
	} from "$lib/socket-types";

	type DisplayMode = "waiting" | "question" | "scoreboard";

	let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null = null;
	let connected = $state(false);

	let displayMode = $state<DisplayMode>("waiting");
	let currentQuestion = $state<QuestionPayload | null>(null);
	let questionLocked = $state(false);
	let scoreboard = $state<ScoreboardEntry[]>([]);

	// Scoreboard reveal state
	let revealedCount = $state(0);
	let isRevealing = $state(false);

	// Chat
	let chatMessages = $state<ChatMessage[]>([]);
	let chatContainer = $state<HTMLDivElement>();

	onMount(() => {
		if (!browser) return;

		socket = createSocket();
		if (!socket) return;

		socket.on("connect", () => {
			connected = true;
			// Authenticate as admin to receive all events
			const savedPassword = localStorage.getItem("adminPassword");
			if (savedPassword) {
				socket?.emit("admin-auth", savedPassword, (success) => {
					if (success) {
						socket?.emit("get-state");
					}
				});
			}
		});

		socket.on("disconnect", () => {
			connected = false;
		});

		// Question events
		socket.on("question-active", (question) => {
			currentQuestion = question;
			questionLocked = false;
			displayMode = "question";
		});

		socket.on("question-closed", () => {
			questionLocked = true;
		});

		socket.on("quiz-state", (state) => {
			if (state.activeQuestion) {
				currentQuestion = state.activeQuestion;
				questionLocked = state.questionLocked;
				displayMode = "question";
			} else {
				currentQuestion = null;
				displayMode = "waiting";
			}
		});

		// Scoreboard events
		socket.on("scoreboard-visible", (visible) => {
			if (visible) {
				displayMode = "scoreboard";
				loadScoreboard();
			} else {
				displayMode = currentQuestion ? "question" : "waiting";
			}
		});

		socket.on("scoreboard-data", (data) => {
			scoreboard = data.sort((a, b) => b.totalPoints - a.totalPoints);
		});

		socket.on("chat-message", (message) => {
			chatMessages = [...chatMessages, message];
		});

		socket.on("scoreboard-reveal-command", (command) => {
			if (command === "start") startReveal();
			else if (command === "next") revealNext();
			else if (command === "all") revealAll();
			else if (command === "reset") resetReveal();
		});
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

	// Reveal functions for scoreboard
	function startReveal() {
		if (scoreboard.length === 0) return;
		isRevealing = true;
		revealedCount = 0;
		revealNext();
	}

	function revealNext() {
		if (revealedCount >= scoreboard.length) {
			isRevealing = false;
			return;
		}
		revealedCount++;
	}

	function revealAll() {
		revealedCount = scoreboard.length;
		isRevealing = false;
	}

	function resetReveal() {
		revealedCount = 0;
		isRevealing = false;
	}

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

	function formatTime(timestamp: string) {
		const date = new Date(timestamp);
		return date.toLocaleTimeString("nl-NL", { hour: "2-digit", minute: "2-digit" });
	}

	// Auto-scroll chat to bottom
	$effect(() => {
		if (chatContainer && chatMessages.length > 0) {
			chatContainer.scrollTop = chatContainer.scrollHeight;
		}
	});
</script>

<svelte:head>
	<title>{$t("display.title")} - Pub Quiz</title>
</svelte:head>

<div class="display-page">
	<!-- Waiting Screen -->
	{#if displayMode === "waiting"}
		<div class="waiting-display">
			<div class="logo-area">
				<h1>🎉 Pub Quiz 🎉</h1>
			</div>
			<p class="waiting-text">{$t("display.waitingForQuestion")}</p>
		</div>
	{/if}

	<!-- Question Display -->
	{#if displayMode === "question" && currentQuestion}
		<div class="question-display-full">
			<div class="question-header">
				<span class="round-info">{currentQuestion.roundName}</span>
				<span class="question-number">Q{currentQuestion.questionNumber}</span>
				{#if questionLocked}
					<span class="status-badge locked">{$t("display.closed")}</span>
				{:else}
					<span class="status-badge active">{$t("display.active")}</span>
				{/if}
			</div>

			<div class="question-content">
				<h2 class="question-text">{currentQuestion.text}</h2>

				{#if currentQuestion.mediaUrl}
					<div class="media-display">
						{#if currentQuestion.mediaType === "image"}
							<img src={currentQuestion.mediaUrl} alt="Question media" />
						{:else if currentQuestion.mediaType === "video"}
							<video src={currentQuestion.mediaUrl} controls autoplay></video>
						{:else if currentQuestion.mediaType === "audio"}
							<div class="audio-container">
								<div class="audio-icon">🎵</div>
								<audio src={currentQuestion.mediaUrl} controls autoplay></audio>
							</div>
						{/if}
					</div>
				{/if}
			</div>

			<div class="question-footer">
				<span class="points-badge">{currentQuestion.maxPoints} {currentQuestion.maxPoints === 1 ? $t("common.point") : $t("common.points_plural")}</span>
			</div>
		</div>
	{/if}

	<!-- Scoreboard Display -->
	{#if displayMode === "scoreboard"}
		<div class="scoreboard-display">
			<h1 class="scoreboard-title">{$t("scoreboard.title")}</h1>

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
	{/if}

	<!-- Connection indicator -->
	<div class="connection-indicator" class:connected>
		{connected ? "●" : "○"}
	</div>

	<!-- Chat Messages Bottom Bar -->
	{#if chatMessages.length > 0}
		<div class="chat-bottom-bar" bind:this={chatContainer}>
			<div class="chat-messages-scroll">
				{#each chatMessages as message (message.id)}
					<div class="chat-bubble">
						<strong>{message.teamName}:</strong> {message.text}
					</div>
				{/each}
			</div>
		</div>
	{/if}
</div>

<style>
	.display-page {
		min-height: 100vh;
		background: linear-gradient(135deg, var(--secondary) 0%, #0a3040 100%);
		color: white;
		display: flex;
		flex-direction: column;
		position: relative;
	}

	/* Waiting Screen */
	.waiting-display {
		flex: 1;
		display: flex;
		flex-direction: column;
		justify-content: center;
		align-items: center;
		text-align: center;
		padding: 2rem;
	}

	.logo-area h1 {
		font-size: 4rem;
		color: white;
		margin-bottom: 2rem;
	}

	.waiting-text {
		font-size: 2rem;
		color: rgba(255, 255, 255, 0.7);
		animation: pulse 2s infinite;
	}

	@keyframes pulse {
		0%, 100% { opacity: 1; }
		50% { opacity: 0.5; }
	}

	/* Question Display */
	.question-display-full {
		flex: 1;
		display: flex;
		flex-direction: column;
		padding: 2rem;
	}

	.question-header {
		display: flex;
		align-items: center;
		gap: 1rem;
		margin-bottom: 2rem;
	}

	.round-info {
		background: rgba(255, 255, 255, 0.2);
		padding: 0.5rem 1.5rem;
		border-radius: 50px;
		font-size: 1.25rem;
	}

	.question-number {
		background: var(--accent);
		padding: 0.5rem 1.5rem;
		border-radius: 50px;
		font-size: 1.25rem;
		font-weight: 700;
	}

	.status-badge {
		margin-left: auto;
		padding: 0.5rem 1.5rem;
		border-radius: 50px;
		font-size: 1rem;
		font-weight: 600;
		text-transform: uppercase;
	}

	.status-badge.active {
		background: var(--success);
	}

	.status-badge.locked {
		background: var(--warning);
	}

	.question-content {
		flex: 1;
		display: flex;
		flex-direction: column;
		justify-content: center;
		align-items: center;
		text-align: center;
	}

	.question-text {
		font-size: 3rem;
		line-height: 1.4;
		margin-bottom: 2rem;
		max-width: 90%;
	}

	.media-display {
		max-width: 80%;
		max-height: 50vh;
	}

	.media-display img {
		max-width: 100%;
		max-height: 50vh;
		border-radius: 12px;
		box-shadow: 0 8px 32px rgba(0, 0, 0, 0.3);
	}

	.media-display video {
		max-width: 100%;
		max-height: 50vh;
		border-radius: 12px;
		box-shadow: 0 8px 32px rgba(0, 0, 0, 0.3);
	}

	.audio-container {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 1rem;
		background: rgba(255, 255, 255, 0.1);
		padding: 3rem;
		border-radius: 16px;
	}

	.audio-icon {
		font-size: 5rem;
		animation: bounce 1s infinite;
	}

	@keyframes bounce {
		0%, 100% { transform: translateY(0); }
		50% { transform: translateY(-10px); }
	}

	.audio-container audio {
		width: 400px;
	}

	.question-footer {
		display: flex;
		justify-content: center;
		padding-top: 2rem;
	}

	.points-badge {
		background: var(--accent);
		padding: 1rem 2rem;
		border-radius: 50px;
		font-size: 1.5rem;
		font-weight: 700;
	}

	/* Scoreboard Display */
	.scoreboard-display {
		flex: 1;
		padding: 2rem;
		display: flex;
		flex-direction: column;
	}

	.scoreboard-title {
		text-align: center;
		font-size: 3rem;
		color: white;
		margin-bottom: 1rem;
	}

	.scoreboard-controls {
		display: flex;
		justify-content: center;
		gap: 1rem;
		margin-bottom: 2rem;
	}

	.scoreboard-list {
		max-width: 800px;
		margin: 0 auto;
		width: 100%;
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
	}

	.team-name {
		flex: 1;
		font-weight: 500;
	}

	.scoreboard-entry .points {
		font-weight: 700;
		font-size: 1.25em;
	}

	.scoreboard-entry:not(.gold):not(.silver):not(.bronze) .points {
		color: var(--accent);
	}

	.no-scores {
		text-align: center;
		color: rgba(255, 255, 255, 0.6);
		font-size: 1.5rem;
		padding: 3rem;
	}

	/* Connection indicator */
	.connection-indicator {
		position: fixed;
		bottom: 1rem;
		right: 1rem;
		font-size: 1.5rem;
		color: var(--error);
		opacity: 0.5;
	}

	.connection-indicator.connected {
		color: var(--success);
	}

	.chat-bottom-bar {
		position: fixed;
		bottom: 0;
		left: 0;
		right: 0;
		background: rgba(0, 0, 0, 0.85);
		backdrop-filter: blur(10px);
		padding: 1.5rem 2rem;
		z-index: 100;
		max-height: 30vh;
		overflow-y: auto;
		scrollbar-width: thin;
		scrollbar-color: rgba(255, 255, 255, 0.3) transparent;
	}

	.chat-bottom-bar::-webkit-scrollbar {
		width: 6px;
	}

	.chat-bottom-bar::-webkit-scrollbar-thumb {
		background: rgba(255, 255, 255, 0.3);
		border-radius: 3px;
	}

	.chat-messages-scroll {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.chat-bubble {
		background: rgba(255, 255, 255, 0.15);
		color: white;
		padding: 0.75rem 1rem;
		border-radius: 12px;
		font-size: 1.1rem;
		line-height: 1.4;
		animation: slideIn 0.3s ease-out;
		word-wrap: break-word;
	}

	.chat-bubble strong {
		color: var(--accent);
		margin-right: 0.5rem;
	}

	@keyframes slideIn {
		from {
			opacity: 0;
			transform: translateY(20px);
		}
		to {
			opacity: 1;
			transform: translateY(0);
		}
	}
</style>
