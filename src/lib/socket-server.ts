import type { Server } from 'socket.io';
import type { ServerToClientEvents, ClientToServerEvents } from './socket-types.js';

export function getIO(): Server<ClientToServerEvents, ServerToClientEvents> | null {
	return (globalThis as any).__socketIO || null;
}
