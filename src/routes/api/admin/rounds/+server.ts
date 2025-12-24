import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import {
	createRound,
	deleteRound,
	getQuestions,
	getRounds,
	updateRound,
} from "$lib/db";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const rounds = getRounds();
	// Include questions for each round
	const roundsWithQuestions = rounds.map((round) => ({
		...round,
		questions: getQuestions(round.id),
	}));
	return json(roundsWithQuestions);
};

export const POST: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const { name } = await request.json();
	if (!name || typeof name !== "string") {
		return json({ error: "Name is required" }, { status: 400 });
	}

	const round = createRound(name);
	return json({ ...round, questions: [] });
};

export const PUT: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const { id, name } = await request.json();
	if (!id || !name) {
		return json({ error: "ID and name are required" }, { status: 400 });
	}

	const round = updateRound(id, name);
	return json(round);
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

	deleteRound(id);
	return json({ success: true });
};
