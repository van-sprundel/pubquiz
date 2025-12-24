import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import { getScoreboard } from "$lib/db";
import type { RequestHandler } from "./$types";

export const GET: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	const scoreboard = getScoreboard().map((entry) => ({
		teamId: entry.team_id,
		teamName: entry.team_name,
		totalPoints: entry.total_points,
	}));

	return json({ scoreboard });
};
