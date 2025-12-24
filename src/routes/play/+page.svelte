<script lang="ts">
	import { goto } from '$app/navigation';
	import { browser } from '$app/environment';
	import { onMount, onDestroy } from 'svelte';
	import type { Socket } from 'socket.io-client';
	import type { ServerToClientEvents, ClientToServerEvents, QuizStatePayload } from '$lib/socket-types';
	import { createSocket } from '$lib/socket-client';

	let socket: Socket<ServerToClientEvents, ClientToServerEvents> | null = null;
	let connected = $state(false);
	let teamName = $state('');
	let teamCode = $state('');

	let quizState = $state<QuizStatePayload>({
		activeQuestion: null,
		myAnswer: null,
		questionLocked: false
	});

	let answer = $state('');
	let submittedAnswer = $state('');
	let saving = $state(false);
	let lastSaved = $state('');
	let hasUnsavedChanges = $state(false);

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
			return localStorage.getItem(getStorageKey(questionId)) || '';
		}
		return '';
	}

	function clearLocalAnswer(questionId: number) {
		if (browser && questionId) {
			localStorage.removeItem(getStorageKey(questionId));
		}
	}

	onMount(() => {
		if (!browser) return;

		const savedCode = localStorage.getItem('teamCode');
		const savedName = localStorage.getItem('teamName');

		if (!savedCode) {
			goto('/');
			return;
		}

		teamCode = savedCode;
		teamName = savedName || 'Team';

		// Connect to socket
		socket = createSocket();
		if (!socket) return;

		socket.on('connect', () => {
			connected = true;
			// Authenticate with team code
			socket?.emit('join-team', teamCode, (response) => {
				if (!response.success) {
					localStorage.removeItem('teamCode');
					localStorage.removeItem('teamName');
					goto('/');
				} else if (response.team) {
					teamName = response.team.name;
					localStorage.setItem('teamName', teamName);
				}
			});
		});

		socket.on('disconnect', () => {
			connected = false;
		});

		socket.on('quiz-state', (state) => {
			quizState = state;
			// Load answer: prioritize server-saved answer, then local draft
			if (state.myAnswer !== null) {
				answer = state.myAnswer;
				submittedAnswer = state.myAnswer;
				lastSaved = 'Submitted';
			} else if (state.activeQuestion) {
				const localAnswer = loadAnswerLocally(state.activeQuestion.id);
				answer = localAnswer;
				submittedAnswer = '';
			}
		});

		socket.on('question-active', (question) => {
			quizState = {
				activeQuestion: question,
				myAnswer: null,
				questionLocked: false
			};
			// Load any locally saved draft for this question
			const localAnswer = loadAnswerLocally(question.id);
			answer = localAnswer;
			submittedAnswer = '';
			lastSaved = '';
		});

		socket.on('question-closed', (questionId) => {
			if (quizState.activeQuestion?.id === questionId) {
				quizState = { ...quizState, questionLocked: true };
			}
		});

		socket.on('error', (message) => {
			console.error('Socket error:', message);
		});

		// Handle visibility change - request fresh state when tab becomes visible
		const handleVisibilityChange = () => {
			if (document.visibilityState === 'visible' && socket?.connected) {
				socket.emit('get-state');
			}
		};
		document.addEventListener('visibilitychange', handleVisibilityChange);

		return () => {
			document.removeEventListener('visibilitychange', handleVisibilityChange);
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

		socket.emit('submit-answer', {
			questionId,
			text: submittedText
		}, (response) => {
			saving = false;
			if (response?.success) {
				lastSaved = new Date().toLocaleTimeString();
				submittedAnswer = submittedText;
				hasUnsavedChanges = false;
				// Clear local draft since it's now submitted
				clearLocalAnswer(questionId);
			} else {
				// Show error - answer wasn't saved
				console.error('Failed to submit answer:', response?.error);
				// Keep hasUnsavedChanges true so user knows to retry
			}
		});

		// Fallback timeout in case server doesn't respond
		setTimeout(() => {
			if (saving) {
				saving = false;
				console.warn('Answer submission timed out');
			}
		}, 5000);
	}

	function leaveQuiz() {
		localStorage.removeItem('teamCode');
		localStorage.removeItem('teamName');
		socket?.disconnect();
		goto('/');
	}

	// Auto-save to localStorage only (not to server)
	$effect(() => {
		if (quizState.activeQuestion && !quizState.questionLocked) {
			saveAnswerLocally(quizState.activeQuestion.id, answer);
			// Mark as having unsaved changes if answer differs from last submitted
			hasUnsavedChanges = answer !== submittedAnswer;
		}
	});
</script>

<div class="container" style="max-width: 600px; padding-top: 2rem;">
	<div class="flex justify-between items-center mb-2">
		<h2>{teamName}</h2>
		<button class="small secondary" onclick={leaveQuiz}>Leave</button>
	</div>

	{#if !quizState.activeQuestion}
		<div class="card waiting-screen">
			<h2>Waiting for question...</h2>
			<p class="text-muted pulse">The quiz master will start the next question soon</p>
		</div>
	{:else}
		<div class="card">
			<div class="flex justify-between items-center mb-1">
				<span class="badge {quizState.questionLocked ? 'closed' : 'active'}">
					{quizState.questionLocked ? 'Locked' : 'Active'}
				</span>
				<span class="text-muted">
					{quizState.activeQuestion.roundName} - Q{quizState.activeQuestion.questionNumber}
				</span>
			</div>

			<p class="text-muted mb-1" style="font-size: 0.875rem;">
				{quizState.activeQuestion.maxPoints} point{quizState.activeQuestion.maxPoints !== 1 ? 's' : ''}
			</p>

			<div class="question-display">
				{quizState.activeQuestion.text}
			</div>
		</div>

		<div class="card">
			<h3>Your Answer</h3>

			{#if quizState.questionLocked}
				<div class="locked-overlay">
					<p class="text-warning">Question is closed</p>
					<p class="text-muted mt-1">Your answer: {answer || '(no answer submitted)'}</p>
				</div>
			{:else}
				<textarea
					class="answer-textarea"
					placeholder="Type your answer here..."
					bind:value={answer}
					disabled={quizState.questionLocked}
				></textarea>

				<div class="flex justify-between items-center mt-1">
					<span class="text-muted" style="font-size: 0.875rem;">
						{#if saving}
							Submitting...
						{:else if lastSaved}
							{lastSaved === 'Submitted' ? 'Submitted' : `Submitted at ${lastSaved}`}
							{#if hasUnsavedChanges}
								<span style="color: var(--warning);">(unsaved changes)</span>
							{/if}
						{:else if hasUnsavedChanges}
							<span style="color: var(--warning);">Draft saved locally</span>
						{:else}
							Type your answer below
						{/if}
					</span>
					<button onclick={submitAnswer} disabled={quizState.questionLocked || saving || !answer.trim()}>
						{hasUnsavedChanges ? 'Submit Answer' : 'Submit Answer'}
					</button>
				</div>
			{/if}
		</div>
	{/if}
</div>

<div class="connection-status">
	<span class="status-dot {connected ? 'connected' : 'disconnected'}"></span>
	{connected ? 'Connected' : 'Reconnecting...'}
</div>
