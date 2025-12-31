<script lang="ts">
	import type { ChatMessage } from "$lib/socket-types";
	import { onMount } from "svelte";

	interface Props {
		messages: ChatMessage[];
		onSendMessage: (text: string) => void;
		isOpen: boolean;
		onToggle: () => void;
	}

	let { messages = [], onSendMessage, isOpen = false, onToggle }: Props = $props();

	let messageText = $state("");
	let messagesContainer = $state<HTMLDivElement>();

	function handleSend() {
		const trimmed = messageText.trim();
		if (!trimmed) return;

		onSendMessage(trimmed);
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
		if (messagesContainer && messages.length > 0) {
			messagesContainer.scrollTop = messagesContainer.scrollHeight;
		}
	});
</script>

<!-- Mobile: backdrop when drawer is open -->
{#if isOpen}
	<div class="chat-backdrop mobile-only" onclick={onToggle}></div>
{/if}

<!-- Mobile: toggle button -->
<button class="chat-toggle mobile-only" onclick={onToggle} aria-label="Toggle chat">
	<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor">
		<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"></path>
	</svg>
	{#if !isOpen && messages.length > 0}
		<span class="unread-badge">{messages.length > 99 ? "99+" : messages.length}</span>
	{/if}
</button>

<!-- Chat panel: sidebar on desktop, drawer on mobile -->
<div class="chat-panel" class:open={isOpen}>
			<div class="chat-header">
				<h3>Team Chat</h3>
				<button class="close-btn" onclick={onToggle} aria-label="Close chat">×</button>
			</div>

			<div class="messages" bind:this={messagesContainer}>
				{#if messages.length === 0}
					<div class="empty-state">No messages yet. Say hi!</div>
				{:else}
					{#each messages as message (message.id)}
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
	/* Desktop: Always-visible sidebar */
	.chat-panel {
		position: fixed;
		top: 0;
		right: 0;
		width: 320px;
		height: 100vh;
		background: var(--bg-card);
		border-left: 1px solid var(--border);
		display: flex;
		flex-direction: column;
		z-index: 100;
		transition: transform 0.3s ease-out;
		box-shadow: -2px 0 8px rgba(0, 0, 0, 0.05);
	}

	/* Mobile: Hidden by default, slides up from bottom */
	@media (max-width: 768px) {
		.chat-panel {
			top: auto;
			bottom: 0;
			left: 0;
			width: 100%;
			height: 70vh;
			max-height: 600px;
			border-left: none;
			border-top: 1px solid var(--border);
			border-radius: 16px 16px 0 0;
			box-shadow: 0 -4px 24px rgba(0, 0, 0, 0.2);
			transform: translateY(100%);
			z-index: 1001;
		}

		.chat-panel.open {
			transform: translateY(0);
		}
	}

	/* Mobile-only elements */
	.mobile-only {
		display: none;
	}

	@media (max-width: 768px) {
		.mobile-only {
			display: flex;
		}
	}

	/* Mobile: Floating toggle button */
	.chat-toggle {
		position: fixed;
		bottom: 1rem;
		right: 1rem;
		width: 56px;
		height: 56px;
		border-radius: 50%;
		background: var(--accent);
		color: white;
		border: none;
		box-shadow: 0 4px 16px rgba(0, 0, 0, 0.3);
		cursor: pointer;
		align-items: center;
		justify-content: center;
		transition: all 0.2s;
		z-index: 1002;
		padding: 0;
	}

	.chat-toggle:hover {
		background: var(--accent-hover);
		transform: scale(1.05);
	}

	.chat-toggle svg {
		width: 28px;
		height: 28px;
	}

	.unread-badge {
		position: absolute;
		top: -4px;
		right: -4px;
		background: var(--error);
		color: white;
		font-size: 0.7rem;
		font-weight: 600;
		padding: 2px 6px;
		border-radius: 10px;
		min-width: 20px;
		text-align: center;
	}

	/* Mobile: Backdrop overlay */
	.chat-backdrop {
		position: fixed;
		inset: 0;
		background: rgba(0, 0, 0, 0.4);
		z-index: 1000;
		animation: fadeIn 0.2s ease-out;
	}

	@keyframes fadeIn {
		from {
			opacity: 0;
		}
		to {
			opacity: 1;
		}
	}

	.chat-header {
		background: var(--secondary);
		color: white;
		padding: 1rem;
		display: flex;
		justify-content: space-between;
		align-items: center;
		flex-shrink: 0;
	}

	.chat-header h3 {
		margin: 0;
		font-size: 1rem;
		font-weight: 600;
	}

	.close-btn {
		background: transparent;
		border: none;
		color: white;
		font-size: 1.5rem;
		cursor: pointer;
		padding: 0;
		width: 30px;
		height: 30px;
		display: none;
		align-items: center;
		justify-content: center;
		border-radius: 4px;
		transition: background 0.2s;
	}

	@media (max-width: 768px) {
		.close-btn {
			display: flex;
		}
	}

	.close-btn:hover {
		background: rgba(255, 255, 255, 0.1);
	}

	.messages {
		flex: 1;
		overflow-y: auto;
		padding: 1rem;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		background: var(--bg-light);
	}

	.empty-state {
		text-align: center;
		color: var(--text-muted);
		padding: 2rem 1rem;
		font-size: 0.9rem;
	}

	.message {
		background: var(--bg-card);
		padding: 0.75rem;
		border-radius: 8px;
		border: 1px solid var(--border);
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
		flex-shrink: 0;
	}

	.timestamp {
		font-size: 0.7rem;
		color: var(--text-muted);
		flex-shrink: 0;
	}

	.message-text {
		font-size: 0.9rem;
		line-height: 1.4;
		word-wrap: break-word;
		overflow-wrap: break-word;
	}

	.chat-input {
		display: flex;
		gap: 0.5rem;
		padding: 0.75rem;
		background: var(--bg-card);
		border-top: 1px solid var(--border);
		flex-shrink: 0;
	}

	.chat-input input {
		flex: 1;
		padding: 0.5rem;
		border: 1px solid var(--border);
		border-radius: 6px;
		font-size: 0.9rem;
		min-width: 0;
	}

	.chat-input button {
		padding: 0.5rem 1rem;
		white-space: nowrap;
		font-size: 0.9rem;
	}

	@media (max-width: 480px) {
		.chat-toggle {
			width: 52px;
			height: 52px;
			bottom: 0.75rem;
			right: 0.75rem;
		}

		.chat-toggle svg {
			width: 24px;
			height: 24px;
		}

		.chat-panel {
			height: 65vh;
			max-height: 65vh;
		}
	}
</style>
