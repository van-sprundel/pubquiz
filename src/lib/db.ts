import { Database } from "bun:sqlite";

const dbPath = process.env.DB_PATH ?? "/usr/src/app/data/quiz.db";
const db = new Database(dbPath, { create: true });

db.exec(`
	CREATE TABLE IF NOT EXISTS rounds (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		order_num INTEGER NOT NULL DEFAULT 0,
		created_at TEXT DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS questions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		round_id INTEGER NOT NULL,
		text TEXT NOT NULL,
		max_points REAL NOT NULL DEFAULT 1,
		order_num INTEGER NOT NULL DEFAULT 0,
		status TEXT NOT NULL DEFAULT 'pending',
		media_url TEXT,
		media_type TEXT,
		created_at TEXT DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (round_id) REFERENCES rounds(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS teams (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		code TEXT NOT NULL UNIQUE,
		created_at TEXT DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS answers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		question_id INTEGER NOT NULL,
		team_id INTEGER NOT NULL,
		text TEXT NOT NULL DEFAULT '',
		points REAL,
		grading TEXT,
		created_at TEXT DEFAULT CURRENT_TIMESTAMP,
		updated_at TEXT DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (question_id) REFERENCES questions(id) ON DELETE CASCADE,
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE,
		UNIQUE(question_id, team_id)
	);

	CREATE TABLE IF NOT EXISTS quiz_state (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		active_question_id INTEGER,
		scoreboard_visible INTEGER NOT NULL DEFAULT 0,
		quiz_started INTEGER NOT NULL DEFAULT 0
	);

	CREATE TABLE IF NOT EXISTS messages (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		team_id INTEGER NOT NULL,
		text TEXT NOT NULL,
		created_at TEXT DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (team_id) REFERENCES teams(id) ON DELETE CASCADE
	);
`);

// Migrations for existing databases (run BEFORE initial insert)
try {
	db.exec(`ALTER TABLE questions ADD COLUMN media_url TEXT`);
} catch {
	// Column already exists
}
try {
	db.exec(`ALTER TABLE questions ADD COLUMN media_type TEXT`);
} catch {
	// Column already exists
}
try {
	db.exec(`ALTER TABLE quiz_state ADD COLUMN quiz_started INTEGER NOT NULL DEFAULT 0`);
} catch {
	// Column already exists
}

// Insert initial quiz state (after migrations)
db.exec(`INSERT OR IGNORE INTO quiz_state (id, active_question_id, scoreboard_visible, quiz_started) VALUES (1, NULL, 0, 0);`);

// Types
export interface Round {
	id: number;
	name: string;
	order_num: number;
	created_at: string;
}

export interface Question {
	id: number;
	round_id: number;
	text: string;
	max_points: number;
	order_num: number;
	status: "pending" | "active" | "closed";
	media_url: string | null;
	media_type: "image" | "video" | "audio" | null;
	created_at: string;
}

export interface Team {
	id: number;
	name: string;
	code: string;
	created_at: string;
}

export interface Answer {
	id: number;
	question_id: number;
	team_id: number;
	text: string;
	points: number | null;
	grading: "correct" | "wrong" | "partial" | null;
	created_at: string;
	updated_at: string;
}

export interface QuizState {
	active_question_id: number | null;
	scoreboard_visible: boolean;
	quiz_started: boolean;
}

// Rounds
export function getRounds(): Round[] {
	return db.query("SELECT * FROM rounds ORDER BY order_num").all() as Round[];
}

export function createRound(name: string): Round {
	const maxOrder = db
		.query("SELECT COALESCE(MAX(order_num), -1) + 1 as next FROM rounds")
		.get() as { next: number };
	const result = db.query("INSERT INTO rounds (name, order_num) VALUES (?, ?) RETURNING *").get(
		name,
		maxOrder.next,
	);
	return result as Round;
}

export function updateRound(id: number, name: string): Round | null {
	db.query("UPDATE rounds SET name = ? WHERE id = ?").run(name, id);
	return db.query("SELECT * FROM rounds WHERE id = ?").get(id) as Round | null;
}

export function deleteRound(id: number): void {
	db.query("DELETE FROM rounds WHERE id = ?").run(id);
}

// Questions
export function getQuestions(roundId?: number): Question[] {
	if (roundId) {
		return db
			.query("SELECT * FROM questions WHERE round_id = ? ORDER BY order_num")
			.all(roundId) as Question[];
	}
	return db
		.query("SELECT * FROM questions ORDER BY round_id, order_num")
		.all() as Question[];
}

export function getQuestion(id: number): Question | null {
	return db
		.query("SELECT * FROM questions WHERE id = ?")
		.get(id) as Question | null;
}

export function createQuestion(
	roundId: number,
	text: string,
	maxPoints: number = 1,
): Question {
	const maxOrder = db
		.query(
			"SELECT COALESCE(MAX(order_num), -1) + 1 as next FROM questions WHERE round_id = ?",
		)
		.get(roundId) as { next: number };
	const result = db.query(
		"INSERT INTO questions (round_id, text, max_points, order_num) VALUES (?, ?, ?, ?) RETURNING *",
	).get(roundId, text, maxPoints, maxOrder.next);
	return result as Question;
}

export function updateQuestion(
	id: number,
	text: string,
	maxPoints: number,
	mediaUrl?: string | null,
	mediaType?: "image" | "video" | "audio" | null,
): Question | null {
	db.query("UPDATE questions SET text = ?, max_points = ?, media_url = ?, media_type = ? WHERE id = ?").run(
		text,
		maxPoints,
		mediaUrl ?? null,
		mediaType ?? null,
		id,
	);
	return db
		.query("SELECT * FROM questions WHERE id = ?")
		.get(id) as Question | null;
}

export function deleteQuestion(id: number): void {
	db.query("DELETE FROM questions WHERE id = ?").run(id);
}

export function reorderQuestions(roundId: number, questionIds: number[]): void {
	const stmt = db.prepare("UPDATE questions SET order_num = ? WHERE id = ? AND round_id = ?");
	for (let i = 0; i < questionIds.length; i++) {
		stmt.run(i, questionIds[i], roundId);
	}
}

export function setQuestionStatus(
	id: number,
	status: "pending" | "active" | "closed",
): Question | null {
	db.query("UPDATE questions SET status = ? WHERE id = ?").run(status, id);
	return db
		.query("SELECT * FROM questions WHERE id = ?")
		.get(id) as Question | null;
}

// Teams
export function getTeams(): Team[] {
	return db.query("SELECT * FROM teams ORDER BY name").all() as Team[];
}

export function getTeamByCode(code: string): Team | null {
	return db
		.query("SELECT * FROM teams WHERE code = ?")
		.get(code) as Team | null;
}

export function createTeam(name: string): Team {
	// Generate unique 4-digit code
	let code: string;
	let attempts = 0;
	do {
		code = String(Math.floor(1000 + Math.random() * 9000));
		attempts++;
		if (attempts > 100) throw new Error("Could not generate unique code");
	} while (db.query("SELECT 1 FROM teams WHERE code = ?").get(code));

	const result = db.query("INSERT INTO teams (name, code) VALUES (?, ?) RETURNING *").get(name, code);
	return result as Team;
}

export function updateTeam(id: number, name: string): Team | null {
	db.query("UPDATE teams SET name = ? WHERE id = ?").run(name, id);
	return db.query("SELECT * FROM teams WHERE id = ?").get(id) as Team | null;
}

export function deleteTeam(id: number): void {
	db.query("DELETE FROM teams WHERE id = ?").run(id);
}

// Answers
export function getAnswers(
	questionId: number,
): (Partial<Answer> & { team_id: number; team_name: string })[] {
	// Return all teams with their answers (or null if they haven't answered)
	return db
		.query(`
		SELECT
			t.id as team_id,
			t.name as team_name,
			a.id,
			a.question_id,
			a.text,
			a.points,
			a.grading,
			a.created_at,
			a.updated_at
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.question_id = ?
		ORDER BY t.name
	`)
		.all(questionId) as (Partial<Answer> & { team_id: number; team_name: string })[];
}

export function getTeamAnswer(
	questionId: number,
	teamId: number,
): Answer | null {
	return db
		.query("SELECT * FROM answers WHERE question_id = ? AND team_id = ?")
		.get(questionId, teamId) as Answer | null;
}

export function upsertAnswer(
	questionId: number,
	teamId: number,
	text: string,
): Answer {
	// Reset points and grading when answer is updated
	db.query(`
		INSERT INTO answers (question_id, team_id, text, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(question_id, team_id)
		DO UPDATE SET text = ?, points = NULL, grading = NULL, updated_at = CURRENT_TIMESTAMP
	`).run(questionId, teamId, text, text);
	return db
		.query("SELECT * FROM answers WHERE question_id = ? AND team_id = ?")
		.get(questionId, teamId) as Answer;
}

export function gradeAnswer(
	answerId: number,
	grading: "correct" | "wrong" | "partial",
	points: number,
): Answer | null {
	db.query(
		"UPDATE answers SET grading = ?, points = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?",
	).run(grading, points, answerId);
	return db
		.query("SELECT * FROM answers WHERE id = ?")
		.get(answerId) as Answer | null;
}

// Quiz State
export function getQuizState(): QuizState {
	const state = db.query("SELECT * FROM quiz_state WHERE id = 1").get() as {
		active_question_id: number | null;
		scoreboard_visible: number;
		quiz_started: number;
	};
	return {
		active_question_id: state.active_question_id,
		scoreboard_visible: state.scoreboard_visible === 1,
		quiz_started: state.quiz_started === 1,
	};
}

export function setActiveQuestion(questionId: number | null): void {
	db.query("UPDATE quiz_state SET active_question_id = ? WHERE id = 1").run(
		questionId,
	);
}

export function setScoreboardVisible(visible: boolean): void {
	db.query("UPDATE quiz_state SET scoreboard_visible = ? WHERE id = 1").run(
		visible ? 1 : 0,
	);
}

export function setQuizStarted(started: boolean): void {
	db.query("UPDATE quiz_state SET quiz_started = ? WHERE id = 1").run(
		started ? 1 : 0,
	);
}

export function resetQuizState(): void {
	db.query("UPDATE quiz_state SET active_question_id = NULL, scoreboard_visible = 0, quiz_started = 0 WHERE id = 1").run();
	// Reset all question statuses back to pending
	db.query("UPDATE questions SET status = 'pending'").run();
}

// Scoreboard
export function getScoreboard(): {
	team_id: number;
	team_name: string;
	total_points: number;
}[] {
	return db
		.query(`
		SELECT t.id as team_id, t.name as team_name, COALESCE(SUM(a.points), 0) as total_points
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.points IS NOT NULL
		GROUP BY t.id, t.name
		ORDER BY total_points DESC, t.name
	`)
		.all() as { team_id: number; team_name: string; total_points: number }[];
}

// Messages
export interface Message {
	id: number;
	team_id: number;
	text: string;
	created_at: string;
}

export function createMessage(teamId: number, text: string): Message {
	const result = db.query(
		"INSERT INTO messages (team_id, text) VALUES (?, ?) RETURNING *"
	).get(teamId, text);
	return result as Message;
}

export function getRecentMessages(limit: number = 50): (Message & { team_name: string })[] {
	return db
		.query(`
		SELECT m.*, t.name as team_name
		FROM messages m
		JOIN teams t ON m.team_id = t.id
		ORDER BY m.created_at DESC
		LIMIT ?
	`)
		.all(limit) as (Message & { team_name: string })[];
}

export default db;
