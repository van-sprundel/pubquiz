import { json } from '@sveltejs/kit';
import type { RequestHandler } from './$types';
import { getTokenFromRequest, isValidToken } from '$lib/admin-auth';
import { createQuestion, updateQuestion, deleteQuestion, getAnswers } from '$lib/db';

export const POST: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	const { roundId, text, maxPoints } = await request.json();
	if (!roundId || !text) {
		return json({ error: 'Round ID and text are required' }, { status: 400 });
	}

	const question = createQuestion(roundId, text, maxPoints || 1);
	return json(question);
};

export const PUT: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	const { id, text, maxPoints } = await request.json();
	if (!id || !text) {
		return json({ error: 'ID and text are required' }, { status: 400 });
	}

	const question = updateQuestion(id, text, maxPoints || 1);
	return json(question);
};

export const DELETE: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: 'Unauthorized' }, { status: 401 });
	}

	const { id } = await request.json();
	if (!id) {
		return json({ error: 'ID is required' }, { status: 400 });
	}

	deleteQuestion(id);
	return json({ success: true });
};
