import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { getTokenFromRequest, isValidToken } from '$lib/admin-auth';
import {
	getQuizState,
	setActiveQuestion,
	getQuestion,
	setQuestionStatus,
	getAnswers,
	gradeAnswer,
	getScoreboard,
	setScoreboardVisible,
	getRounds,
	getQuestions
} from '$lib/db';
import { getIO } from '$lib/socket-server';

function getQuestionPayload(questionId: number) {
	const question = getQuestion(questionId);
	if (!question) return null;

	const rounds = getRounds();
	const round = rounds.find(r => r.id === question.round_id);
	const questions = getQuestions(question.round_id);
	const questionIndex = questions.findIndex(q => q.id === questionId);

	return {
		id: question.id,
		text: question.text,
		roundName: round?.name || 'Unknown Round',
		questionNumber: questionIndex + 1,
		maxPoints: question.max_points
	};
}

// GET current state
export const GET: RequestHandler = async ({ request, url }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	const action = url.searchParams.get('action');

	if (action === 'answers') {
		const questionId = parseInt(url.searchParams.get('questionId') || '0');
		if (!questionId) {
			return json({ error: 'Question ID required' }, { status: 400 });
		}
		const answers = getAnswers(questionId);
		return json(answers);
	}

	if (action === 'scoreboard') {
		const scoreboard = getScoreboard();
		return json(scoreboard);
	}

	const state = getQuizState();
	return json(state);
};

// POST for quiz actions
export const POST: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	const { action, questionId, answerId, grading, points, visible } = await request.json();
	const io = getIO();

	switch (action) {
		case 'start-question': {
			if (!questionId) {
				return json({ error: 'Question ID required' }, { status: 400 });
			}

			// Set question to active
			setQuestionStatus(questionId, 'active');
			setActiveQuestion(questionId);

			const questionPayload = getQuestionPayload(questionId);

			// Broadcast to all participants
			if (io) {
				io.emit('question-active', questionPayload!);
			}

			return json({ success: true, question: questionPayload });
		}

		case 'close-question': {
			if (!questionId) {
				return json({ error: 'Question ID required' }, { status: 400 });
			}

			setQuestionStatus(questionId, 'closed');

			// Broadcast to all participants
			if (io) {
				io.emit('question-closed', questionId);
			}

			return json({ success: true });
		}

		case 'end-quiz': {
			setActiveQuestion(null);

			// Broadcast empty state
			if (io) {
				io.emit('quiz-state', {
					activeQuestion: null,
					myAnswer: null,
					questionLocked: false
				});
			}

			return json({ success: true });
		}

		case 'grade-answer': {
			if (!answerId || !grading) {
				return json({ error: 'Answer ID and grading required' }, { status: 400 });
			}

			const answer = gradeAnswer(answerId, grading, points);
			return json({ success: true, answer });
		}

		case 'toggle-scoreboard': {
			setScoreboardVisible(visible);

			if (io) {
				io.emit('scoreboard-visible', visible);
				if (visible) {
					const scoreboard = getScoreboard();
					io.emit('scoreboard-data', scoreboard.map(s => ({
						teamId: s.team_id,
						teamName: s.team_name,
						totalPoints: s.total_points
					})));
				}
			}

			return json({ success: true });
		}

		default:
			return json({ error: 'Unknown action' }, { status: 400 });
	}
};
