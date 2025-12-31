import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import {
	getAnswers,
	getQuestion,
	getQuestions,
	getQuizState,
	getRounds,
	getScoreboard,
	getTeamAnswer,
	getTeamByCode,
	gradeAnswer,
	resetQuizState,
	setActiveQuestion,
	setQuestionStatus,
	setQuizStarted,
	setScoreboardVisible,
	updateTeam,
	upsertAnswer,
	createMessage,
	getRecentMessages,
} from "$lib/db";
import { type DbFunctions, getQuestionPayload } from "$lib/socket-handlers";
import { getIO } from "$lib/socket-server";
import type { RequestHandler } from "./$types";

// Create db functions object for the centralized helper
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

// GET current state
export const GET: RequestHandler = async ({ request, url }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const action = url.searchParams.get("action");

	if (action === "answers") {
		const questionId = parseInt(url.searchParams.get("questionId") || "0", 10);
		if (!questionId) {
			return json({ error: "Question ID required" }, { status: 400 });
		}
		const answers = getAnswers(questionId);
		return json(answers);
	}

	if (action === "scoreboard") {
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
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const { action, questionId, answerId, grading, points, visible } =
		await request.json();
	const io = getIO();

	switch (action) {
		case "start-question": {
			if (!questionId) {
				return json({ error: "Question ID required" }, { status: 400 });
			}

			// Set question to active
			setQuestionStatus(questionId, "active");
			setActiveQuestion(questionId);

			// Mark quiz as started (locks team names)
			setQuizStarted(true);

			const questionPayload = getQuestionPayload(dbFunctions, questionId);

			// Broadcast to all participants
			if (io) {
				if (!questionPayload) {
					return json(
						{ error: "Could not find question data" },
						{ status: 404 },
					);
				}
				io.emit("question-active", questionPayload);
			}

			return json({ success: true, question: questionPayload });
		}

		case "close-question": {
			if (!questionId) {
				return json({ error: "Question ID required" }, { status: 400 });
			}

			setQuestionStatus(questionId, "closed");

			// Broadcast to all participants
			if (io) {
				io.emit("question-closed", questionId);
			}

			return json({ success: true });
		}

		case "end-quiz": {
			setActiveQuestion(null);

			// Get current quiz_started state (remains true until reset)
			const state = getQuizState();

			// Broadcast empty state
			if (io) {
				io.emit("quiz-state", {
					activeQuestion: null,
					myAnswer: null,
					questionLocked: false,
					quizStarted: state.quiz_started,
				});
			}

			return json({ success: true });
		}

		case "reset-quiz": {
			// Full reset: clears active question, scoreboard, and unlocks team names
			resetQuizState();

			// Broadcast empty state with quiz unlocked
			if (io) {
				io.emit("quiz-state", {
					activeQuestion: null,
					myAnswer: null,
					questionLocked: false,
					quizStarted: false,
				});
			}

			return json({ success: true });
		}

		case "grade-answer": {
			if (!answerId || !grading) {
				return json(
					{ error: "Answer ID and grading required" },
					{ status: 400 },
				);
			}

			const answer = gradeAnswer(answerId, grading, points);
			return json({ success: true, answer });
		}

		case "toggle-scoreboard": {
			setScoreboardVisible(visible);

			if (io) {
				io.emit("scoreboard-visible", visible);
				if (visible) {
					const scoreboard = getScoreboard();
					io.emit(
						"scoreboard-data",
						scoreboard.map((s) => ({
							teamId: s.team_id,
							teamName: s.team_name,
							totalPoints: s.total_points,
						})),
					);
				}
			}

			return json({ success: true });
		}

		default:
			return json({ error: "Unknown action" }, { status: 400 });
	}
};
