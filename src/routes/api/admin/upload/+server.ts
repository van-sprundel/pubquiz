import { json } from "@sveltejs/kit";
import { getTokenFromRequest, isValidToken } from "$lib/admin-auth";
import type { RequestHandler } from "./$types";
import { writeFile, mkdir } from "fs/promises";
import { existsSync } from "fs";
import path from "path";

const UPLOAD_DIR = process.env.UPLOAD_DIR ?? "/usr/src/app/data/uploads";

export const POST: RequestHandler = async ({ request }) => {
	const token = getTokenFromRequest(request);
	if (!isValidToken(token)) {
		return json({ error: "Unauthorized" }, { status: 401 });
	}

	try {
		const formData = await request.formData();
		const file = formData.get("file") as File | null;

		if (!file) {
			return json({ error: "No file provided" }, { status: 400 });
		}

		// Determine media type
		let mediaType: "image" | "video" | "audio";
		if (file.type.startsWith("image/")) {
			mediaType = "image";
		} else if (file.type.startsWith("video/")) {
			mediaType = "video";
		} else if (file.type.startsWith("audio/")) {
			mediaType = "audio";
		} else {
			return json({ error: "Unsupported file type. Please upload an image, video, or audio file." }, { status: 400 });
		}

		// Create upload directory if it doesn't exist
		if (!existsSync(UPLOAD_DIR)) {
			await mkdir(UPLOAD_DIR, { recursive: true });
		}

		// Generate unique filename
		const ext = path.extname(file.name) || getExtensionFromMime(file.type);
		const filename = `${Date.now()}-${Math.random().toString(36).substring(2, 8)}${ext}`;
		const filepath = path.join(UPLOAD_DIR, filename);

		// Write file
		const buffer = Buffer.from(await file.arrayBuffer());
		await writeFile(filepath, buffer);

		// Return the URL path (relative to be served by static handler)
		const url = `/uploads/${filename}`;

		return json({ url, mediaType });
	} catch (error) {
		console.error("Upload error:", error);
		return json({ error: "Failed to upload file" }, { status: 500 });
	}
};

function getExtensionFromMime(mimeType: string): string {
	const mimeToExt: Record<string, string> = {
		"image/jpeg": ".jpg",
		"image/png": ".png",
		"image/gif": ".gif",
		"image/webp": ".webp",
		"video/mp4": ".mp4",
		"video/webm": ".webm",
		"audio/mpeg": ".mp3",
		"audio/wav": ".wav",
		"audio/ogg": ".ogg",
	};
	return mimeToExt[mimeType] || "";
}
