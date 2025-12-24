import { createServer } from 'http';
import { Server } from 'socket.io';
import { config } from 'dotenv';
import { handler } from './build/handler.js';
import type { ServerToClientEvents, ClientToServerEvents } from './src/lib/socket-types.js';
import { setupSocketHandlers, type DbFunctions } from './src/lib/socket-handlers.js';
import {
	getTeamByCode,
	getQuestion,
	getQuestions,
	getRounds,
	getQuizState,
	getTeamAnswer,
	upsertAnswer
} from './src/lib/db.js';

// Load environment variables
config();

const PORT = parseInt(process.env.PORT || '3000', 10);
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || 'admin';

// Validate required env
if (!process.env.ADMIN_PASSWORD) {
	console.warn('⚠️  ADMIN_PASSWORD not set, using default "admin"');
}

const server = createServer(handler);

const io = new Server<ClientToServerEvents, ServerToClientEvents>(server, {
	cors: {
		origin: '*',
		methods: ['GET', 'POST']
	}
});

// Setup socket handlers with shared module
const dbFunctions: DbFunctions = {
	getTeamByCode,
	getQuestion,
	getQuestions,
	getRounds,
	getQuizState,
	getTeamAnswer,
	upsertAnswer
};

setupSocketHandlers(io, dbFunctions, { adminPassword: ADMIN_PASSWORD });

// Export io for use in API routes
export { io };

// Make io globally available for API routes
(globalThis as any).__socketIO = io;

server.listen(PORT, () => {
	console.log(`Server running on http://localhost:${PORT}`);
	console.log(`Admin password: ${ADMIN_PASSWORD}`);
});
