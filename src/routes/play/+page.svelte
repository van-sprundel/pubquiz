<script lang="ts">
	import type { Socket } from "socket.io-client";
	import { onDestroy, onMount } from "svelte";
	import { browser } from "$app/environment";
	import { goto } from "$app/navigation";
	import { createSocket } from "$lib/socket-client";
	import { t } from "$lib/i18n";
	import type {
		ClientToServerEvents,
		QuizStatePayload,
		ServerToClientEvents,
	} from "$lib/socket-types";

	let messageText = $state("");

	let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null = null;
	let connected = $state(false);
	let teamName = $state("");
	let teamCode = $state("");

	let quizState = $state<QuizStatePayload>({
		activeQuestion: null,
		myAnswer: null,
		questionLocked: false,
		quizStarted: false,
	});

	let answer = $state("");
	let submittedAnswer = $state("");
	let saving = $state(false);
	let lastSaved = $state("");
	let hasUnsavedChanges = $state(false);

	// Team name editing
	let editingTeamName = $state(false);
	let editedTeamName = $state("");
	let savingTeamName = $state(false);
	let teamNameError = $state("");


	// Track answers per question in localStorage
	function getStorageKey(questionId: number): string {
		return `answer_${teamCode}_${questionId}`;
	}

	function saveAnswerLocally(questionId: number, text: string) {
		if (browser && questionId) {
			localStorage.setItem(getStorageKey(questionId), text);
		}
	}

	function loadAnswerLocally(questionId: number): string {
		if (browser && questionId) {
			return localStorage.getItem(getStorageKey(questionId)) || "";
		}
		return "";
	}

	function clearLocalAnswer(questionId: number) {
		if (browser && questionId) {
			localStorage.removeItem(getStorageKey(questionId));
		}
	}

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

		// Connect to socket
		socket = createSocket();
		if (!socket) return;

		socket.on("connect", () => {
			connected = true;
			// Authenticate with team code
			socket?.emit("join-team", teamCode, (response) => {
				if (!response.success) {
					localStorage.removeItem("teamCode");
					localStorage.removeItem("teamName");
					goto("/");
				} else if (response.team) {
					teamName = response.team.name;
					localStorage.setItem("teamName", teamName);
				}
			});
		});

		socket.on("disconnect", () => {
			connected = false;
		});

		socket.on("quiz-state", (state) => {
			quizState = state;
			// Load answer: prioritize server-saved answer, then local draft
			if (state.myAnswer !== null) {
				answer = state.myAnswer;
				submittedAnswer = state.myAnswer;
				lastSaved = "Submitted";
			} else if (state.activeQuestion) {
				const localAnswer = loadAnswerLocally(state.activeQuestion.id);
				answer = localAnswer;
				submittedAnswer = "";
			}
		});

		socket.on("question-active", (question) => {
			quizState = {
				activeQuestion: question,
				myAnswer: null,
				questionLocked: false,
				quizStarted: true, // Quiz is now started when a question becomes active
			};
			// Close any team name editing when quiz starts
			editingTeamName = false;
			// Load any locally saved draft for this question
			const localAnswer = loadAnswerLocally(question.id);
			answer = localAnswer;
			submittedAnswer = "";
			lastSaved = "";
		});

		socket.on("question-closed", (questionId) => {
			if (quizState.activeQuestion?.id === questionId) {
				quizState = { ...quizState, questionLocked: true };
			}
		});

		socket.on("error", (message) => {
			console.error("Socket error:", message);
		});

		// Handle visibility change - request fresh state when tab becomes visible
		const handleVisibilityChange = () => {
			if (document.visibilityState === "visible" && socket?.connected) {
				socket.emit("get-state");
			}
		};
		document.addEventListener("visibilitychange", handleVisibilityChange);

		return () => {
			document.removeEventListener("visibilitychange", handleVisibilityChange);
		};
	});

	onDestroy(() => {
		socket?.disconnect();
	});

	function submitAnswer() {
		if (!quizState.activeQuestion || quizState.questionLocked || !socket) return;

		saving = true;
		const questionId = quizState.activeQuestion.id;
		const submittedText = answer;

		socket.emit(
			"submit-answer",
			{
				questionId,
				text: submittedText,
			},
			(response) => {
				saving = false;
				if (response?.success) {
					lastSaved = new Date().toLocaleTimeString();
					submittedAnswer = submittedText;
					hasUnsavedChanges = false;
					// Clear local draft since it's now submitted
					clearLocalAnswer(questionId);
				} else {
					// Show error - answer wasn't saved
					console.error("Failed to submit answer:", response?.error);
					// Keep hasUnsavedChanges true so user knows to retry
				}
			},
		);

		// Fallback timeout in case server doesn't respond
		setTimeout(() => {
			if (saving) {
				saving = false;
				console.warn("Answer submission timed out");
			}
		}, 5000);
	}

	function leaveQuiz() {
		localStorage.removeItem("teamCode");
		localStorage.removeItem("teamName");
		socket?.disconnect();
		goto("/");
	}

	function startEditingTeamName() {
		if (quizState.quizStarted) return;
		editedTeamName = teamName;
		editingTeamName = true;
		teamNameError = "";
	}

	function cancelEditingTeamName() {
		editingTeamName = false;
		editedTeamName = "";
		teamNameError = "";
	}

	function saveTeamName() {
		if (!socket || savingTeamName) return;

		if (!socket.connected) {
			teamNameError = "Not connected to server";
			return;
		}

		const trimmedName = editedTeamName.trim();
		if (!trimmedName) {
			teamNameError = "Team name cannot be empty";
			return;
		}
		if (trimmedName.length > 50) {
			teamNameError = "Team name is too long";
			return;
		}

		savingTeamName = true;
		teamNameError = "";

		// Timeout fallback in case server doesn't respond
		const timeout = setTimeout(() => {
			if (savingTeamName) {
				savingTeamName = false;
				teamNameError = "Request timed out. Please try again.";
			}
		}, 5000);

		socket.emit("update-team-name", trimmedName, (response) => {
			clearTimeout(timeout);
			savingTeamName = false;
			if (response.success && response.name) {
				teamName = response.name;
				localStorage.setItem("teamName", response.name);
				editingTeamName = false;
			} else {
				teamNameError = response.error || "Failed to update team name";
			}
		});
	}

	// Auto-save to localStorage only (not to server)
	$effect(() => {
		if (quizState.activeQuestion && !quizState.questionLocked) {
			saveAnswerLocally(quizState.activeQuestion.id, answer);
			// Mark as having unsaved changes if answer differs from last submitted
			hasUnsavedChanges = answer !== submittedAnswer;
		}
	});

	function sendMessage() {
		const trimmed = messageText.trim();
		if (!trimmed || !socket) return;

		socket.emit("send-message", trimmed);
		messageText = "";
	}

	function handleMessageKeyPress(e: KeyboardEvent) {
		if (e.key === "Enter" && !e.shiftKey) {
			e.preventDefault();
			sendMessage();
		}
	}
</script>

<div class="play-container">
	<div class="play-header">
		<div class="play-header-left">
			{#if editingTeamName}
			<div class="team-name-edit">
				<input
					type="text"
					bind:value={editedTeamName}
					maxlength="50"
					placeholder={$t("play.teamName.placeholder")}
					onkeydown={(e) => e.key === "Enter" && saveTeamName()}
				/>
				<div class="team-name-edit-buttons">
					<button class="small" onclick={saveTeamName} disabled={savingTeamName}>
						{savingTeamName ? $t("common.loading") : $t("common.save")}
					</button>
					<button class="small secondary" onclick={cancelEditingTeamName} disabled={savingTeamName}>
						{$t("common.cancel")}
					</button>
				</div>
				{#if teamNameError}
					<p class="error-text">{teamNameError}</p>
				{/if}
			</div>
		{:else}
				<div class="team-name-display">
					<h2>{teamName}</h2>
					{#if !quizState.quizStarted}
						<button class="small secondary edit-btn" onclick={startEditingTeamName} title={$t("play.teamName.edit")}>
							✏️
						</button>
					{/if}
				</div>
			{/if}
		</div>
		<div class="play-header-right">
			<button class="small secondary" onclick={leaveQuiz}>{$t("play.leave")}</button>
		</div>
	</div>

	{#if !quizState.activeQuestion}
		<div class="card waiting-screen">
			<h2>{$t("play.waiting.title")}</h2>
			<p class="text-muted pulse">{$t("play.waiting.subtitle")}</p>
			{#if !quizState.quizStarted}
				<p class="text-muted mt-2" style="font-size: 0.9rem;">
					{$t("play.waiting.editTeamName")}
				</p>
				<div class="team-code-display mt-2">
					<p class="text-muted" style="font-size: 0.8rem; margin-bottom: 0.25rem;">{$t("play.waiting.shareCode")}</p>
					<span class="team-code">{teamCode}</span>
				</div>
			{/if}
		</div>
	{:else}
		<div class="card">
			<div class="flex justify-between items-center mb-1">
				<span class="badge {quizState.questionLocked ? 'closed' : 'active'}">
					{quizState.questionLocked ? $t("play.question.locked") : $t("play.question.active")}
				</span>
				<span class="text-muted">
					{quizState.activeQuestion.roundName} - Q{quizState.activeQuestion.questionNumber}
				</span>
			</div>

			<p class="text-muted mb-1" style="font-size: 0.875rem;">
				{quizState.activeQuestion.maxPoints} {quizState.activeQuestion.maxPoints !== 1 ? $t("common.points_plural") : $t("common.point")}
			</p>

			<div class="question-display">
				{quizState.activeQuestion.text}
			</div>
		</div>

		<div class="card">
			<h3>{$t("play.answer.title")}</h3>

			{#if quizState.questionLocked}
				<div class="locked-overlay">
					<p class="text-warning">{$t("play.answer.questionClosed")}</p>
					<p class="text-muted mt-1">{answer || $t("play.answer.noAnswer")}</p>
				</div>
			{:else}
				<textarea
					class="answer-textarea"
					placeholder={$t("play.answer.placeholder")}
					bind:value={answer}
					disabled={quizState.questionLocked}
				></textarea>

				<div class="flex justify-between items-center mt-1">
					<span class="text-muted" style="font-size: 0.875rem;">
						{#if saving}
							{$t("play.answer.submitting")}
						{:else if lastSaved}
							{lastSaved === 'Submitted' ? $t("play.answer.submitted") : `${$t("play.answer.submittedAt")} ${lastSaved}`}
							{#if hasUnsavedChanges}
								<span style="color: var(--warning);">{$t("play.answer.unsavedChanges")}</span>
							{/if}
						{:else if hasUnsavedChanges}
							<span style="color: var(--warning);">{$t("play.answer.draftSaved")}</span>
						{:else}
							{$t("play.answer.typeBelow")}
						{/if}
					</span>
					<button onclick={submitAnswer} disabled={quizState.questionLocked || saving || !answer.trim()}>
						{$t("play.answer.submit")}
					</button>
				</div>
			{/if}
		</div>
	{/if}

	<!-- Message Input at Bottom -->
	<div class="message-input-container">
		<input
			type="text"
			bind:value={messageText}
			onkeypress={handleMessageKeyPress}
			placeholder={$t("play.message.placeholder")}
			maxlength="500"
		/>
		<button onclick={sendMessage} disabled={!messageText.trim()}>{$t("play.message.send")}</button>
	</div>
</div>
