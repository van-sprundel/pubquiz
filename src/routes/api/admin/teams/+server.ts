import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import { createTeam, deleteTeam, getTeams, updateTeam } from "$lib/db";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const teams = getTeams();
	return json(teams);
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

	const team = createTeam(name);
	return json(team);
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

	const team = updateTeam(id, name);
	return json(team);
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

	deleteTeam(id);
	return json({ success: true });
};
