import crypto from "node:crypto";
import jwt from "jsonwebtoken";
import { env } from "$env/dynamic/private";

// Get config - use SvelteKit's env for API routes
const ADMIN_PASSWORD = env.ADMIN_PASSWORD || "admin";
const JWT_SECRET = env.JWT_SECRET || crypto.randomBytes(32).toString("hex");
const JWT_EXPIRY = env.JWT_EXPIRY || "24h";

export interface JWTPayload {
	role: "admin";
	iat: number;
	exp: number;
}

/**
 * Timing-safe password comparison to prevent timing attacks
 */
export function validatePassword(password: string): boolean {
	if (!password || !ADMIN_PASSWORD) return false;

	// Ensure both strings are the same length for timingSafeEqual
	const passwordBuffer = Buffer.from(password.padEnd(256, "\0"));
	const adminPasswordBuffer = Buffer.from(ADMIN_PASSWORD.padEnd(256, "\0"));

	// Length check (constant time by padding above)
	const lengthMatch = password.length === ADMIN_PASSWORD.length;

	// Timing-safe comparison
	const contentMatch = crypto.timingSafeEqual(
		passwordBuffer,
		adminPasswordBuffer,
	);

	return lengthMatch && contentMatch;
}

/**
 * Generate a cryptographically secure JWT token
 */
export function generateToken(): string {
	const payload: Omit<JWTPayload, "iat" | "exp"> = {
		role: "admin",
	};

	return jwt.sign(payload, JWT_SECRET, {
		expiresIn: JWT_EXPIRY as jwt.SignOptions["expiresIn"],
	});
}

/**
 * Validate a JWT token
 */
export function isValidToken(token: string | null): boolean {
	if (!token) return false;

	try {
		const decoded = jwt.verify(token, JWT_SECRET) as JWTPayload;
		return decoded.role === "admin";
	} catch {
		// Token is invalid or expired
		return false;
	}
}

/**
 * Extract token from Authorization header
 */
export function getTokenFromRequest(request: Request): string | null {
	const authHeader = request.headers.get("Authorization");
	if (!authHeader?.startsWith("Bearer ")) return null;
	return authHeader.slice(7);
}

// Export for use in socket servers (non-SvelteKit context)
export function getAuthConfig() {
	return {
		ADMIN_PASSWORD,
		JWT_SECRET,
		JWT_EXPIRY,
	};
}
