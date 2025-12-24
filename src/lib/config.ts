import crypto from "node:crypto";
import { config } from "dotenv";
import { z } from "zod";

// Load .env file
config();

const envSchema = z.object({
	ADMIN_PASSWORD: z.string().min(1, "ADMIN_PASSWORD is required"),
	JWT_SECRET: z
		.string()
		.min(32, "JWT_SECRET must be at least 32 characters")
		.optional()
		.default(() => {
			// Generate a random secret if not provided (dev only - warn in production)
			if (process.env.NODE_ENV === "production") {
				throw new Error("JWT_SECRET must be set in production");
			}
			console.warn(
				"⚠️  JWT_SECRET not set, using random secret (sessions will not persist across restarts)",
			);
			return crypto.randomBytes(32).toString("hex");
		}),
	NODE_ENV: z
		.enum(["development", "production", "test"])
		.default("development"),
	SOCKET_PORT: z.coerce.number().default(3001),
	JWT_EXPIRY: z.string().default("24h"),
});

export type Env = z.infer<typeof envSchema>;

function validateEnv(): Env {
	const result = envSchema.safeParse(process.env);

	if (!result.success) {
		console.error("❌ Invalid environment variables:");
		for (const issue of result.error.issues) {
			console.error(`   ${issue.path.join(".")}: ${issue.message}`);
		}
		process.exit(1);
	}

	return result.data;
}

export const env = validateEnv();
