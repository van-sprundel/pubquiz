import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import { createQuestion, deleteQuestion, updateQuestion, reorderQuestions } from "$lib/db";
import type { RequestHandler } from "./$types";

export const POST: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const { roundId, text, maxPoints } = await request.json();
	if (!roundId || !text) {
		return json({ error: "Round ID and text are required" }, { status: 400 });
	}

	const question = createQuestion(roundId, text, maxPoints || 1);
	return json(question);
};

export const PUT: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const body = await request.json();

	// Handle reordering
	if (body.action === "reorder") {
		const { roundId, questionIds } = body;
		if (!roundId || !Array.isArray(questionIds)) {
			return json({ error: "roundId and questionIds array are required" }, { status: 400 });
		}
		reorderQuestions(roundId, questionIds);
		return json({ success: true });
	}

	// Handle regular update
	const { id, text, maxPoints, mediaUrl, mediaType } = body;
	if (!id || !text) {
		return json({ error: "ID and text are required" }, { status: 400 });
	}

	const question = updateQuestion(id, text, maxPoints || 1, mediaUrl, mediaType);
	return json(question);
};

export const DELETE: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const { id } = await request.json();
	if (!id) {
		return json({ error: "ID is required" }, { status: 400 });
	}

	deleteQuestion(id);
	return json({ success: true });
};
