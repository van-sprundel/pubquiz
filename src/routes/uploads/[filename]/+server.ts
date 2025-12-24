import type { RequestHandler } from "./$types";
import { readFile } from "fs/promises";
import { existsSync } from "fs";
import path from "path";

const UPLOAD_DIR = process.env.UPLOAD_DIR ?? "/usr/src/app/data/uploads";

const MIME_TYPES: Record<string, string> = {
	".jpg": "image/jpeg",
	".jpeg": "image/jpeg",
	".png": "image/png",
	".gif": "image/gif",
	".webp": "image/webp",
	".mp4": "video/mp4",
	".webm": "video/webm",
	".mp3": "audio/mpeg",
	".wav": "audio/wav",
	".ogg": "audio/ogg",
};

export const GET: RequestHandler = async ({ params }) => {
	const { filename } = params;

	// Sanitize filename to prevent directory traversal
	const sanitizedFilename = path.basename(filename);
	const filepath = path.join(UPLOAD_DIR, sanitizedFilename);

	if (!existsSync(filepath)) {
		return new Response("Not found", { status: 404 });
	}

	try {
		const data = await readFile(filepath);
		const ext = path.extname(sanitizedFilename).toLowerCase();
		const contentType = MIME_TYPES[ext] || "application/octet-stream";

		return new Response(data, {
			headers: {
				"Content-Type": contentType,
				"Cache-Control": "public, max-age=31536000",
			},
		});
	} catch {
		return new Response("Error reading file", { status: 500 });
	}
};
