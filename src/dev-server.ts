import { spawn } from "node:child_process";
import { createServer } from "node:http";
import { Server } from "socket.io";
import { env } from "$lib/config.js";
import * as db from "$lib/db.js";
import { type DbFunctions, setupSocketHandlers } from "$lib/socket-handlers.js";
import type {
	ClientToServerEvents,
	ServerToClientEvents,
} from "$lib/socket-types.js";

const SOCKET_PORT = env.SOCKET_PORT;
const ADMIN_PASSWORD = env.ADMIN_PASSWORD;

// Start Vite dev server
const vite = spawn(
	"bun",
	["node_modules/vite/dist/node/cli.js", "dev", "--port", "5173"],
	{
		stdio: "inherit",
		shell: true,
	},
);

vite.on("error", (err) => {
	console.error("Failed to start Vite:", err);
	process.exit(1);
});

// Create Socket.io server on separate port for development
const httpServer = createServer();
const io = new Server<ClientToServerEvents, ServerToClientEvents>(httpServer, {
	cors: {
		origin: ["http://localhost:5173", "http://127.0.0.1:5173"],
		methods: ["GET", "POST"],
	},
});

// Setup socket handlers with shared module
const dbFunctions: DbFunctions = {
	getTeamByCode: db.getTeamByCode,
	getQuestion: db.getQuestion,
	getQuestions: db.getQuestions,
	getRounds: db.getRounds,
	getQuizState: db.getQuizState,
	getTeamAnswer: db.getTeamAnswer,
	upsertAnswer: db.upsertAnswer,
	updateTeam: db.updateTeam,
	getScoreboard: db.getScoreboard,
};

setupSocketHandlers(io, dbFunctions, { adminPassword: ADMIN_PASSWORD });

// Make io globally available
(globalThis as any).__socketIO = io;

httpServer.listen(SOCKET_PORT, () => {
	console.log(
		`\n🎮 Socket.io server running on http://localhost:${SOCKET_PORT}`,
	);
	console.log(`🔐 Admin password: ${ADMIN_PASSWORD}`);
});

function handleExit() {
	vite.kill();
	httpServer.close();
	process.exit();
}

process.on("SIGINT", handleExit);
process.on("SIGTERM", handleExit);
