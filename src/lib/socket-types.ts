// Socket.io event types
export interface ServerToClientEvents {
	"quiz-state": (state: QuizStatePayload) => void;
	"question-active": (question: QuestionPayload) => void;
	"question-closed": (questionId: number) => void;
	"answer-updated": (data: {
		questionId: number;
		teamId: number;
		text: string;
	}) => void;
	"scoreboard-visible": (visible: boolean) => void;
	"scoreboard-data": (data: ScoreboardEntry[]) => void;
	"scoreboard-reveal-command": (command: "start" | "next" | "all" | "reset") => void;
	"team-joined": (team: { id: number; name: string }) => void;
	"team-left": (teamId: number) => void;
	"team-name-updated": (team: { id: number; name: string }) => void;
	"answers-updated": (questionId: number) => void;
	"chat-message": (message: ChatMessage) => void;
	error: (message: string) => void;
}

export interface SubmitAnswerResponse {
	success: boolean;
	error?: string;
}

export interface UpdateTeamNameResponse {
	success: boolean;
	name?: string;
	error?: string;
}

export interface ClientToServerEvents {
	"join-team": (
		code: string,
		callback: (response: JoinResponse) => void,
	) => void;
	"submit-answer": (
		data: { questionId: number; text: string },
		callback?: (response: SubmitAnswerResponse) => void,
	) => void;
	"update-team-name": (
		name: string,
		callback: (response: UpdateTeamNameResponse) => void,
	) => void;
	"admin-auth": (
		password: string,
		callback: (success: boolean) => void,
	) => void;
	"get-state": () => void;
	"send-message": (
		text: string,
		callback?: (response: SendMessageResponse) => void,
	) => void;
	"scoreboard-reveal-start": () => void;
	"scoreboard-reveal-next": () => void;
	"scoreboard-reveal-all": () => void;
	"scoreboard-reveal-reset": () => void;
	"admin-start-question": (questionId: number) => void;
	"admin-close-question": (questionId: number) => void;
	"admin-end-quiz": () => void;
	"admin-toggle-scoreboard": (visible: boolean) => void;
}

export interface QuizStatePayload {
	activeQuestion: QuestionPayload | null;
	myAnswer: string | null;
	questionLocked: boolean;
	quizStarted: boolean;
}

export interface QuestionPayload {
	id: number;
	text: string;
	roundName: string;
	questionNumber: number;
	maxPoints: number;
	mediaUrl: string | null;
	mediaType: "image" | "video" | "audio" | null;
}

export interface JoinResponse {
	success: boolean;
	team?: { id: number; name: string };
	error?: string;
}

export interface ScoreboardEntry {
	teamId: number;
	teamName: string;
	totalPoints: number;
}

export interface ChatMessage {
	id: string;
	teamId: number;
	teamName: string;
	text: string;
	timestamp: string;
}

export interface SendMessageResponse {
	success: boolean;
	error?: string;
}
