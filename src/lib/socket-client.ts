import { io, type Socket } from "socket.io-client";
import { browser } from "$app/environment";
import type {
	ClientToServerEvents,
	ServerToClientEvents,
} from "./socket-types.js";

export function createSocket(): Socket<
	ServerToClientEvents,
	ClientToServerEvents
> | null {
	if (!browser) return null;

	// In development, connect to the separate socket server
	// In production, connect to the same origin
	const isDev = import.meta.env.DEV;
	const url = isDev ? "http://localhost:3001" : undefined;

	return io(url, {
		transports: ["websocket", "polling"],
		reconnection: true,
		reconnectionAttempts: Infinity,
		reconnectionDelay: 1000,
		reconnectionDelayMax: 5000,
	});
}
