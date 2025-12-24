import { createServer } from 'http';
import { Server } from 'socket.io';
import { spawn } from 'child_process';
import { config } from 'dotenv';
import type { ServerToClientEvents, ClientToServerEvents, QuestionPayload } from './src/lib/socket-types.js';

// Load environment variables
config();

const SOCKET_PORT = 3001;
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || 'admin';

// Start Vite dev server
const vite = spawn('npx', ['vite', 'dev', '--port', '5173'], {
	stdio: 'inherit',
	shell: true
});

vite.on('error', (err) => {
	console.error('Failed to start Vite:', err);
	process.exit(1);
});

// Create Socket.io server on separate port for development
const httpServer = createServer();
const io = new Server<ClientToServerEvents, ServerToClientEvents>(httpServer, {
	cors: {
		origin: ['http://localhost:5173', 'http://127.0.0.1:5173'],
		methods: ['GET', 'POST']
	}
});

// Import database functions dynamically
let db: typeof import('./src/lib/db.js');

async function initDb() {
	db = await import('./src/lib/db.js');
}

// Track connected teams
const connectedTeams = new Map<string, { teamId: number; teamName: string }>();

function getQuestionPayload(questionId: number): QuestionPayload | null {
	const question = db.getQuestion(questionId);
	if (!question) return null;

	const rounds = db.getRounds();
	const round = rounds.find(r => r.id === question.round_id);
	const questions = db.getQuestions(question.round_id);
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
		const team = db.getTeamByCode(code);
		if (!team) {
			callback({ success: false, error: 'Invalid team code' });
			return;
		}

		connectedTeams.set(socket.id, { teamId: team.id, teamName: team.name });
		socket.join(`team-${team.id}`);
		io.to('admins').emit('team-joined', { id: team.id, name: team.name });

		callback({ success: true, team: { id: team.id, name: team.name } });

		const state = db.getQuizState();
		if (state.active_question_id) {
			const question = db.getQuestion(state.active_question_id);
			const questionPayload = getQuestionPayload(state.active_question_id);
			const answer = db.getTeamAnswer(state.active_question_id, team.id);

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

		const question = db.getQuestion(questionId);
		if (!question || question.status === 'closed') {
			socket.emit('error', 'Question is closed or not found');
			return;
		}

		const state = db.getQuizState();
		if (state.active_question_id !== questionId) {
			socket.emit('error', 'Question is not active');
			return;
		}

		db.upsertAnswer(questionId, teamData.teamId, text);
		io.to('admins').emit('answers-updated', questionId);
	});

	socket.on('admin-auth', (password, callback) => {
		if (password === ADMIN_PASSWORD) {
			socket.join('admins');
			callback(true);
		} else {
			callback(false);
		}
	});

	socket.on('get-state', () => {
		const teamData = connectedTeams.get(socket.id);
		const state = db.getQuizState();

		if (state.active_question_id) {
			const question = db.getQuestion(state.active_question_id);
			const questionPayload = getQuestionPayload(state.active_question_id);
			const answer = teamData ? db.getTeamAnswer(state.active_question_id, teamData.teamId) : null;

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
		console.log('Client disconnected:', socket.id);
	});
});

// Make io globally available
(globalThis as any).__socketIO = io;

// Start server
initDb().then(() => {
	httpServer.listen(SOCKET_PORT, () => {
		console.log(`\n🎮 Socket.io server running on http://localhost:${SOCKET_PORT}`);
		console.log(`🔐 Admin password: ${ADMIN_PASSWORD}`);
		console.log(`\n📱 Open http://localhost:5173 in your browser\n`);
	});
});

// Clean up on exit
process.on('SIGINT', () => {
	vite.kill();
	httpServer.close();
	process.exit();
});

process.on('SIGTERM', () => {
	vite.kill();
	httpServer.close();
	process.exit();
});
