import { env } from '$env/dynamic/private';

const ADMIN_PASSWORD = env.ADMIN_PASSWORD || 'admin';
const validTokens = new Set<string>();

export function generateToken(): string {
	const token = Math.random().toString(36).substring(2) + Date.now().toString(36);
	validTokens.add(token);
	return token;
}

export function isValidToken(token: string | null): boolean {
	if (!token) return false;
	return validTokens.has(token);
}

export function validatePassword(password: string): boolean {
	return password === ADMIN_PASSWORD;
}

export function getTokenFromRequest(request: Request): string | null {
	return request.headers.get('Authorization')?.replace('Bearer ', '') || null;
}
