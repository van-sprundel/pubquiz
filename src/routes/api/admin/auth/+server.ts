import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { generateToken, validatePassword } from '$lib/admin-auth';

export const POST: RequestHandler = async ({ request }) => {
	const { password } = await request.json();

	if (validatePassword(password)) {
		const token = generateToken();
		return json({ success: true, token });
	}

	return json({ success: false }, { status: 401 });
};
