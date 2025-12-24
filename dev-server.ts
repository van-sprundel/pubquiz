import { createServer } from 'http';
import { Server } from 'socket.io';
import { spawn } from 'child_process';
import { config } from 'dotenv';
import type { ServerToClientEvents, ClientToServerEvents } from './src/lib/socket-types.js';
import { setupSocketHandlers, type DbFunctions } from './src/lib/socket-handlers.js';

// Load environment variables
config();

const SOCKET_PORT = parseInt(process.env.SOCKET_PORT || '3001', 10);
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || 'admin';

// Validate required env
if (!process.env.ADMIN_PASSWORD) {
	console.warn('⚠️  ADMIN_PASSWORD not set, using default "admin"');
}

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

// Start server
initDb().then(() => {
	// Setup socket handlers with shared module
	const dbFunctions: DbFunctions = {
		getTeamByCode: db.getTeamByCode,
		getQuestion: db.getQuestion,
		getQuestions: db.getQuestions,
		getRounds: db.getRounds,
		getQuizState: db.getQuizState,
		getTeamAnswer: db.getTeamAnswer,
		upsertAnswer: db.upsertAnswer
	};

	setupSocketHandlers(io, dbFunctions, { adminPassword: ADMIN_PASSWORD });

	// Make io globally available
	(globalThis as any).__socketIO = io;

	httpServer.listen(SOCKET_PORT, () => {
		console.log(`\n🎮 Socket.io server running on http://localhost:${SOCKET_PORT}`);
		console.log(`🔐 Admin password: ${ADMIN_PASSWORD}`);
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
