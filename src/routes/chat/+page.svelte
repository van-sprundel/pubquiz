<script lang="ts">
	import type { Socket } from "socket.io-client";
	import { onDestroy, onMount } from "svelte";
	import { browser } from "$app/environment";
	import { goto } from "$app/navigation";
	import { createSocket } from "$lib/socket-client";
	import { t } from "$lib/i18n";
	import type {
		ClientToServerEvents,
		ServerToClientEvents,
		ChatMessage,
	} from "$lib/socket-types";

	let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null = null;
	let connected = $state(false);
	let teamName = $state("");
	let teamCode = $state("");

	let chatMessages = $state<ChatMessage[]>([]);
	let messageText = $state("");
	let messagesContainer = $state<HTMLDivElement>();

	onMount(() => {
		if (!browser) return;

		const savedCode = localStorage.getItem("teamCode");
		const savedName = localStorage.getItem("teamName");

		if (!savedCode) {
			goto("/");
			return;
		}

		teamCode = savedCode;
		teamName = savedName || "Team";

		socket = createSocket();
		if (!socket) return;

		socket.on("connect", () => {
			connected = true;
			socket?.emit("join-team", teamCode, (response) => {
				if (!response.success) {
					localStorage.removeItem("teamCode");
					localStorage.removeItem("teamName");
					goto("/");
				} else if (response.team) {
					teamName = response.team.name;
				}
			});
		});

		socket.on("disconnect", () => {
			connected = false;
		});

		socket.on("chat-message", (message) => {
			chatMessages = [...chatMessages, message];
		});
	});

	onDestroy(() => {
		socket?.disconnect();
	});

	function handleSend() {
		const trimmed = messageText.trim();
		if (!trimmed || !socket) return;

		socket.emit("send-message", trimmed);
		messageText = "";
	}

	function handleKeyPress(e: KeyboardEvent) {
		if (e.key === "Enter" && !e.shiftKey) {
			e.preventDefault();
			handleSend();
		}
	}

	function formatTime(timestamp: string) {
		const date = new Date(timestamp);
		const now = new Date();
		const isToday =
			date.getDate() === now.getDate() &&
			date.getMonth() === now.getMonth() &&
			date.getFullYear() === now.getFullYear();

		if (isToday) {
			return date.toLocaleTimeString("nl-NL", { hour: "2-digit", minute: "2-digit" });
		}
		return date.toLocaleString("nl-NL", {
			month: "short",
			day: "numeric",
			hour: "2-digit",
			minute: "2-digit",
		});
	}

	// Auto-scroll to bottom when new messages arrive
	$effect(() => {
		if (messagesContainer && chatMessages.length > 0) {
			messagesContainer.scrollTop = messagesContainer.scrollHeight;
		}
	});
</script>

<div class="chat-page">
	<div class="chat-header">
		<a href="/play" class="back-link">← {$t("play.leave")}</a>
		<h1>💬 Team Chat</h1>
		<div class="status">
			<span class="status-dot {connected ? 'connected' : 'disconnected'}"></span>
			{connected ? $t("common.connected") : $t("common.reconnecting")}
		</div>
	</div>

	<div class="messages" bind:this={messagesContainer}>
		{#if chatMessages.length === 0}
			<div class="empty-state">
				<p>No messages yet. Start the conversation!</p>
			</div>
		{:else}
			{#each chatMessages as message (message.id)}
				<div class="message">
					<div class="message-header">
						<span class="team-name">{message.teamName}</span>
						<span class="timestamp">{formatTime(message.timestamp)}</span>
					</div>
					<div class="message-text">{message.text}</div>
				</div>
			{/each}
		{/if}
	</div>

	<div class="chat-input">
		<input
			type="text"
			bind:value={messageText}
			onkeypress={handleKeyPress}
			placeholder="Type a message..."
			maxlength="500"
		/>
		<button onclick={handleSend} disabled={!messageText.trim()}>Send</button>
	</div>
</div>

<style>
	.chat-page {
		display: flex;
		flex-direction: column;
		height: 100vh;
		background: var(--bg);
	}

	.chat-header {
		background: var(--secondary);
		color: white;
		padding: 1rem;
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: 1rem;
		box-shadow: 0 2px 8px rgba(0, 0, 0, 0.1);
		flex-shrink: 0;
	}

	.chat-header h1 {
		margin: 0;
		font-size: 1.25rem;
		font-weight: 600;
		color: white;
		flex: 1;
		text-align: center;
	}

	.back-link {
		color: white;
		text-decoration: none;
		font-size: 0.9rem;
		padding: 0.5rem;
		border-radius: 6px;
		transition: background 0.2s;
		white-space: nowrap;
	}

	.back-link:hover {
		background: rgba(255, 255, 255, 0.1);
	}

	.status {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-size: 0.75rem;
		background: rgba(255, 255, 255, 0.1);
		padding: 0.35rem 0.75rem;
		border-radius: 12px;
	}

	.status-dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--success);
	}

	.status-dot.disconnected {
		background: var(--error);
	}

	.messages {
		flex: 1;
		overflow-y: auto;
		padding: 1rem;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.empty-state {
		flex: 1;
		display: flex;
		align-items: center;
		justify-content: center;
		color: var(--text-muted);
		text-align: center;
		padding: 2rem;
	}

	.message {
		background: var(--bg-card);
		padding: 0.75rem;
		border-radius: 8px;
		border: 1px solid var(--border);
		max-width: 600px;
		align-self: flex-start;
	}

	.message-header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		margin-bottom: 0.25rem;
		gap: 0.5rem;
	}

	.team-name {
		font-weight: 600;
		color: var(--secondary);
		font-size: 0.85rem;
	}

	.timestamp {
		font-size: 0.7rem;
		color: var(--text-muted);
	}

	.message-text {
		font-size: 0.95rem;
		line-height: 1.5;
		word-wrap: break-word;
		overflow-wrap: break-word;
	}

	.chat-input {
		display: flex;
		gap: 0.75rem;
		padding: 1rem;
		background: var(--bg-card);
		border-top: 1px solid var(--border);
		flex-shrink: 0;
	}

	.chat-input input {
		flex: 1;
		padding: 0.75rem;
		border: 2px solid var(--border);
		border-radius: 8px;
		font-size: 1rem;
		min-width: 0;
	}

	.chat-input button {
		padding: 0.75rem 1.5rem;
		white-space: nowrap;
	}

	@media (max-width: 768px) {
		.chat-header h1 {
			font-size: 1.1rem;
		}

		.status {
			display: none;
		}

		.messages {
			padding: 0.75rem;
		}

		.message {
			max-width: 100%;
		}

		.chat-input {
			padding: 0.75rem;
		}
	}
</style>
