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
	"team-joined": (team: { id: number; name: string }) => void;
	"team-left": (teamId: number) => void;
	"team-name-updated": (team: { id: number; name: string }) => void;
	"answers-updated": (questionId: number) => void;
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
