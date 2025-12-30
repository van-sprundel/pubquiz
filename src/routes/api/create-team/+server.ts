import { json } from "@sveltejs/kit";
import { createTeam, getQuizState } from "$lib/db";
import type { RequestHandler } from "./$types";

export const POST: RequestHandler = async ({ request }) => {
	const { name } = await request.json();

	if (!name || typeof name !== "string") {
		return json({ success: false, error: "Team name is required" }, { status: 400 });
	}

	const trimmedName = name.trim();
	if (trimmedName.length === 0 || trimmedName.length > 50) {
		return json({ success: false, error: "Team name must be 1-50 characters" }, { status: 400 });
	}

	// Check if quiz has already started - no new teams allowed
	const quizState = getQuizState();
	if (quizState.quiz_started) {
		return json({ success: false, error: "Quiz has already started, cannot create new teams" }, { status: 403 });
	}

	try {
		const team = createTeam(trimmedName);
		console.log(`[API] Created team '${team.name}' with code '${team.code}'`);
		return json({ success: true, team: { id: team.id, name: team.name, code: team.code } });
	} catch (error) {
		console.error("[API] Failed to create team:", error);
		return json({ success: false, error: "Failed to create team" }, { status: 500 });
	}
};
