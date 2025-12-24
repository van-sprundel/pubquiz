import { json } from "@sveltejs/kit";
import { getTeamByCode } from "$lib/db";
import type { RequestHandler } from "./$types";

export const POST: RequestHandler = async ({ request }) => {
	const { code } = await request.json();

	if (!code || typeof code !== "string") {
		return json({ valid: false, error: "Code is required" }, { status: 400 });
	}

	const team = getTeamByCode(code);

	console.log(
		`[API] Validating code '${code}': ${team ? `Found team '${team.name}'` : "Not found"}`,
	);

	if (team) {
		return json({ valid: true, teamName: team.name });
	} else {
		return json({ valid: false, error: "Invalid team code" }, { status: 404 });
	}
};
