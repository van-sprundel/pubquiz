import { createServer } from 'http';
import { Server } from 'socket.io';
import { config } from 'dotenv';
import { handler } from './build/handler.js';
import type { ServerToClientEvents, ClientToServerEvents, QuestionPayload } from './src/lib/socket-types.js';
import {
	getTeamByCode,
	getQuestion,
	getQuestions,
	getRounds,
	getQuizState,
	getTeamAnswer,
	upsertAnswer,
	getScoreboard
} from './src/lib/db.js';

// Load environment variables
config();

const PORT = parseInt(process.env.PORT || '3000', 10);
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || 'admin';

const server = createServer(handler);

const io = new Server<ClientToServerEvents, ServerToClientEvents>(server, {
	cors: {
		origin: '*',
		methods: ['GET', 'POST']
	}
});

// Track connected teams
const connectedTeams = new Map<string, { teamId: number; teamName: string }>();
const adminSockets = new Set<string>();

function getQuestionPayload(questionId: number): QuestionPayload | null {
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

io.on('connection', (socket) => {
	console.log('Client connected:', socket.id);

	socket.on('join-team', (code, callback) => {
		const team = getTeamByCode(code);
		if (!team) {
			callback({ success: false, error: 'Invalid team code' });
			return;
		}

		// Store team association
		connectedTeams.set(socket.id, { teamId: team.id, teamName: team.name });
		socket.join(`team-${team.id}`);

		// Notify admins
		io.to('admins').emit('team-joined', { id: team.id, name: team.name });

		callback({ success: true, team: { id: team.id, name: team.name } });

		// Send current state
		const state = getQuizState();
		if (state.active_question_id) {
			const question = getQuestion(state.active_question_id);
			const questionPayload = getQuestionPayload(state.active_question_id);
			const answer = getTeamAnswer(state.active_question_id, team.id);

			socket.emit('quiz-state', {
				activeQuestion: questionPayload,
				myAnswer: answer?.text || null,
				questionLocked: question?.status === 'closed'
			});
		} else {
			socket.emit('quiz-state', {
				activeQuestion: null,
				myAnswer: null,
				questionLocked: false
			});
		}
	});

	socket.on('submit-answer', ({ questionId, text }) => {
		const teamData = connectedTeams.get(socket.id);
		if (!teamData) {
			socket.emit('error', 'Not authenticated');
			return;
		}

		const question = getQuestion(questionId);
		if (!question) {
			socket.emit('error', 'Question not found');
			return;
		}

		if (question.status === 'closed') {
			socket.emit('error', 'Question is closed');
			return;
		}

		const state = getQuizState();
		if (state.active_question_id !== questionId) {
			socket.emit('error', 'Question is not active');
			return;
		}

		upsertAnswer(questionId, teamData.teamId, text);

		// Notify admins of answer update
		io.to('admins').emit('answers-updated', questionId);
	});

	socket.on('admin-auth', (password, callback) => {
		if (password === ADMIN_PASSWORD) {
			adminSockets.add(socket.id);
			socket.join('admins');
			callback(true);
		} else {
			callback(false);
		}
	});

	socket.on('get-state', () => {
		const teamData = connectedTeams.get(socket.id);
		const state = getQuizState();

		if (state.active_question_id) {
			const question = getQuestion(state.active_question_id);
			const questionPayload = getQuestionPayload(state.active_question_id);
			const answer = teamData ? getTeamAnswer(state.active_question_id, teamData.teamId) : null;

			socket.emit('quiz-state', {
				activeQuestion: questionPayload,
				myAnswer: answer?.text || null,
				questionLocked: question?.status === 'closed'
			});
		} else {
			socket.emit('quiz-state', {
				activeQuestion: null,
				myAnswer: null,
				questionLocked: false
			});
		}
	});

	socket.on('disconnect', () => {
		const teamData = connectedTeams.get(socket.id);
		if (teamData) {
			io.to('admins').emit('team-left', teamData.teamId);
			connectedTeams.delete(socket.id);
		}
		adminSockets.delete(socket.id);
		console.log('Client disconnected:', socket.id);
	});
});

// Export io for use in API routes
export { io };

// Make io globally available for API routes
(globalThis as any).__socketIO = io;

server.listen(PORT, () => {
	console.log(`Server running on http://localhost:${PORT}`);
	console.log(`Admin password: ${ADMIN_PASSWORD}`);
});
