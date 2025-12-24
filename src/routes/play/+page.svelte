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
	let saving = $state(false);
	let lastSaved = $state('');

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
			if (state.myAnswer !== null) {
				answer = state.myAnswer;
			}
		});

		socket.on('question-active', (question) => {
			quizState = {
				activeQuestion: question,
				myAnswer: null,
				questionLocked: false
			};
			answer = '';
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
		socket.emit('submit-answer', {
			questionId: quizState.activeQuestion.id,
			text: answer
		});

		// Optimistic update
		setTimeout(() => {
			saving = false;
			lastSaved = new Date().toLocaleTimeString();
		}, 300);
	}

	function leaveQuiz() {
		localStorage.removeItem('teamCode');
		localStorage.removeItem('teamName');
		socket?.disconnect();
		goto('/');
	}

	// Auto-save with debounce
	let saveTimeout: ReturnType<typeof setTimeout>;
	$effect(() => {
		if (answer && quizState.activeQuestion && !quizState.questionLocked) {
			clearTimeout(saveTimeout);
			saveTimeout = setTimeout(submitAnswer, 500);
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
							Saving...
						{:else if lastSaved}
							Last saved: {lastSaved}
						{:else}
							Auto-saves as you type
						{/if}
					</span>
					<button onclick={submitAnswer} disabled={quizState.questionLocked || saving}>
						Save Answer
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
