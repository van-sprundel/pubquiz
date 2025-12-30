import crypto from "node:crypto";
import type { Server, Socket } from "socket.io";
import type {
	ClientToServerEvents,
	QuestionPayload,
	ServerToClientEvents,
} from "./socket-types.js";

// Database functions - will be injected
export interface DbFunctions {
	getTeamByCode: (
		code: string,
	) => { id: number; name: string; code: string } | null;
	getQuestion: (id: number) => {
		id: number;
		round_id: number;
		text: string;
		max_points: number;
		status: string;
		media_url: string | null;
		media_type: "image" | "video" | "audio" | null;
	} | null;
	getQuestions: (roundId: number) => { id: number }[];
	getRounds: () => { id: number; name: string }[];
	getQuizState: () => { active_question_id: number | null; quiz_started: boolean };
	getTeamAnswer: (
		questionId: number,
		teamId: number,
	) => { text: string } | null;
	upsertAnswer: (questionId: number, teamId: number, text: string) => void;
	updateTeam: (id: number, name: string) => { id: number; name: string } | null;
}

export interface SocketConfig {
	adminPassword: string;
}

// Track connected teams (shared across all connections)
const connectedTeams = new Map<string, { teamId: number; teamName: string }>();
const adminSockets = new Set<string>();

/**
 * Get question payload for sending to clients
 * Centralized helper to avoid duplication
 */
export function getQuestionPayload(
	db: DbFunctions,
	questionId: number,
): QuestionPayload | null {
	const question = db.getQuestion(questionId);
	if (!question) return null;

	const rounds = db.getRounds();
	const round = rounds.find((r) => r.id === question.round_id);
	const questions = db.getQuestions(question.round_id);
	const questionIndex = questions.findIndex((q) => q.id === questionId);

	return {
		id: question.id,
		text: question.text,
		roundName: round?.name || "Unknown Round",
		questionNumber: questionIndex + 1,
		maxPoints: question.max_points,
		mediaUrl: question.media_url,
		mediaType: question.media_type,
	};
}

/**
 * Timing-safe password comparison
 */
export function timingSafeCompare(a: string, b: string): boolean {
	if (!a || !b) return false;

	// Pad to same length for constant-time comparison
	const aBuffer = Buffer.from(a.padEnd(256, "\0"));
	const bBuffer = Buffer.from(b.padEnd(256, "\0"));

	const lengthMatch = a.length === b.length;
	const contentMatch = crypto.timingSafeEqual(aBuffer, bBuffer);

	return lengthMatch && contentMatch;
}

/**
 * Send current quiz state to a socket
 */
function sendQuizState(
	socket: Socket<ClientToServerEvents, ServerToClientEvents>,
	db: DbFunctions,
	teamId?: number,
) {
	const state = db.getQuizState();

	if (state.active_question_id) {
		const question = db.getQuestion(state.active_question_id);
		const questionPayload = getQuestionPayload(db, state.active_question_id);
		const answer = teamId
			? db.getTeamAnswer(state.active_question_id, teamId)
			: null;

		socket.emit("quiz-state", {
			activeQuestion: questionPayload,
			myAnswer: answer?.text || null,
			questionLocked: question?.status === "closed",
			quizStarted: state.quiz_started,
		});
	} else {
		socket.emit("quiz-state", {
			activeQuestion: null,
			myAnswer: null,
			questionLocked: false,
			quizStarted: state.quiz_started,
		});
	}
}

/**
 * Setup all socket event handlers
 */
export function setupSocketHandlers(
	io: Server<ClientToServerEvents, ServerToClientEvents>,
	db: DbFunctions,
	config: SocketConfig,
) {
	io.on("connection", (socket) => {
		console.log("Client connected:", socket.id);

		socket.on("join-team", (code, callback) => {
			const team = db.getTeamByCode(code);
			console.log(
				`[Socket] Validating code '${code}': ${team ? `Found team '${team.name}'` : "Not found"}`,
			);
			if (!team) {
				callback({ success: false, error: "Invalid team code" });
				return;
			}

			connectedTeams.set(socket.id, { teamId: team.id, teamName: team.name });
			socket.join(`team-${team.id}`);
			io.to("admins").emit("team-joined", { id: team.id, name: team.name });

			callback({ success: true, team: { id: team.id, name: team.name } });
			sendQuizState(socket, db, team.id);
		});

		socket.on("submit-answer", ({ questionId, text }, callback) => {
			const teamData = connectedTeams.get(socket.id);
			if (!teamData) {
				socket.emit("error", "Not authenticated");
				return;
			}

			const question = db.getQuestion(questionId);
			if (!question) {
				socket.emit("error", "Question not found");
				return;
			}

			if (question.status === "closed") {
				socket.emit("error", "Question is closed");
				return;
			}

			const state = db.getQuizState();
			if (state.active_question_id !== questionId) {
				socket.emit("error", "Question is not active");
				return;
			}

			db.upsertAnswer(questionId, teamData.teamId, text);
			io.to("admins").emit("answers-updated", questionId);

			// Acknowledge the answer was saved
			if (typeof callback === "function") {
				callback({ success: true });
			}
		});

		socket.on("update-team-name", (name, callback) => {
			const teamData = connectedTeams.get(socket.id);
			if (!teamData) {
				callback({ success: false, error: "Not authenticated" });
				return;
			}

			// Check if quiz has started - team names are locked
			const state = db.getQuizState();
			if (state.quiz_started) {
				callback({ success: false, error: "Quiz has started, team names are locked" });
				return;
			}

			// Validate name
			const trimmedName = name.trim();
			if (!trimmedName || trimmedName.length > 50) {
				callback({ success: false, error: "Invalid team name" });
				return;
			}

			// Update team name
			const updatedTeam = db.updateTeam(teamData.teamId, trimmedName);
			if (!updatedTeam) {
				callback({ success: false, error: "Failed to update team name" });
				return;
			}

			// Update local tracking
			connectedTeams.set(socket.id, { teamId: teamData.teamId, teamName: trimmedName });

			// Notify admins
			io.to("admins").emit("team-name-updated", { id: teamData.teamId, name: trimmedName });

			callback({ success: true, name: trimmedName });
		});

		socket.on("admin-auth", (password, callback) => {
			if (timingSafeCompare(password, config.adminPassword)) {
				adminSockets.add(socket.id);
				socket.join("admins");
				callback(true);
			} else {
				callback(false);
			}
		});

		socket.on("get-state", () => {
			const teamData = connectedTeams.get(socket.id);
			sendQuizState(socket, db, teamData?.teamId);
		});

		socket.on("disconnect", () => {
			const teamData = connectedTeams.get(socket.id);
			if (teamData) {
				io.to("admins").emit("team-left", teamData.teamId);
				connectedTeams.delete(socket.id);
			}
			adminSockets.delete(socket.id);
			console.log("Client disconnected:", socket.id);
		});
	});

	return io;
}

/**
 * Get connected teams (for external use)
 */
export function getConnectedTeams() {
	return connectedTeams;
}

/**
 * Check if a socket is an admin
 */
export function isAdminSocket(socketId: string): boolean {
	return adminSockets.has(socketId);
}
