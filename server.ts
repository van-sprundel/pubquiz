import { createServer } from "node:http";
import { config } from "dotenv";
import { Server } from "socket.io";
import { handler } from "./build/handler.js";
import {
	getQuestion,
	getQuestions,
	getQuizState,
	getRounds,
	getScoreboard,
	getTeamAnswer,
	getTeamByCode,
	updateTeam,
	upsertAnswer,
} from "./src/lib/db.js";
import {
	type DbFunctions,
	setupSocketHandlers,
} from "./src/lib/socket-handlers.js";
import type {
	ClientToServerEvents,
	ServerToClientEvents,
} from "./src/lib/socket-types.js";

// Load environment variables
config();

const PORT = parseInt(process.env.PORT || "3000", 10);
const ADMIN_PASSWORD = process.env.ADMIN_PASSWORD || "admin";

// Validate required env
if (!process.env.ADMIN_PASSWORD) {
	console.warn('⚠️  ADMIN_PASSWORD not set, using default "admin"');
}

const server = createServer(handler);

const io = new Server<ClientToServerEvents, ServerToClientEvents>(server, {
	cors: {
		origin: "*",
		methods: ["GET", "POST"],
	},
});

// Setup socket handlers with shared module
const dbFunctions: DbFunctions = {
	getTeamByCode,
	getQuestion,
	getQuestions,
	getRounds,
	getQuizState,
	getTeamAnswer,
	upsertAnswer,
	updateTeam,
	getScoreboard,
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
