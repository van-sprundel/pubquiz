import Database from 'better-sqlite3';
import { fileURLToPath } from 'url';
import { dirname, join } from 'path';

const __filename = fileURLToPath(import.meta.url);
const __dirname = dirname(__filename);

const dbPath = join(__dirname, '../../data/quiz.db');

// Ensure data directory exists
import { mkdirSync } from 'fs';
try {
	mkdirSync(join(__dirname, '../../data'), { recursive: true });
} catch {}

const db = new Database(dbPath);

// Initialize schema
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
		scoreboard_visible INTEGER NOT NULL DEFAULT 0
	);

	INSERT OR IGNORE INTO quiz_state (id, active_question_id, scoreboard_visible) VALUES (1, NULL, 0);
`);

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
	status: 'pending' | 'active' | 'closed';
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
	grading: 'correct' | 'wrong' | 'partial' | null;
	created_at: string;
	updated_at: string;
}

export interface QuizState {
	active_question_id: number | null;
	scoreboard_visible: boolean;
}

// Rounds
export function getRounds(): Round[] {
	return db.prepare('SELECT * FROM rounds ORDER BY order_num').all() as Round[];
}

export function createRound(name: string): Round {
	const maxOrder = db.prepare('SELECT COALESCE(MAX(order_num), -1) + 1 as next FROM rounds').get() as { next: number };
	const result = db.prepare('INSERT INTO rounds (name, order_num) VALUES (?, ?)').run(name, maxOrder.next);
	return db.prepare('SELECT * FROM rounds WHERE id = ?').get(result.lastInsertRowid) as Round;
}

export function updateRound(id: number, name: string): Round | null {
	db.prepare('UPDATE rounds SET name = ? WHERE id = ?').run(name, id);
	return db.prepare('SELECT * FROM rounds WHERE id = ?').get(id) as Round | null;
}

export function deleteRound(id: number): void {
	db.prepare('DELETE FROM rounds WHERE id = ?').run(id);
}

// Questions
export function getQuestions(roundId?: number): Question[] {
	if (roundId) {
		return db.prepare('SELECT * FROM questions WHERE round_id = ? ORDER BY order_num').all(roundId) as Question[];
	}
	return db.prepare('SELECT * FROM questions ORDER BY round_id, order_num').all() as Question[];
}

export function getQuestion(id: number): Question | null {
	return db.prepare('SELECT * FROM questions WHERE id = ?').get(id) as Question | null;
}

export function createQuestion(roundId: number, text: string, maxPoints: number = 1): Question {
	const maxOrder = db.prepare('SELECT COALESCE(MAX(order_num), -1) + 1 as next FROM questions WHERE round_id = ?').get(roundId) as { next: number };
	const result = db.prepare('INSERT INTO questions (round_id, text, max_points, order_num) VALUES (?, ?, ?, ?)').run(roundId, text, maxPoints, maxOrder.next);
	return db.prepare('SELECT * FROM questions WHERE id = ?').get(result.lastInsertRowid) as Question;
}

export function updateQuestion(id: number, text: string, maxPoints: number): Question | null {
	db.prepare('UPDATE questions SET text = ?, max_points = ? WHERE id = ?').run(text, maxPoints, id);
	return db.prepare('SELECT * FROM questions WHERE id = ?').get(id) as Question | null;
}

export function deleteQuestion(id: number): void {
	db.prepare('DELETE FROM questions WHERE id = ?').run(id);
}

export function setQuestionStatus(id: number, status: 'pending' | 'active' | 'closed'): Question | null {
	db.prepare('UPDATE questions SET status = ? WHERE id = ?').run(status, id);
	return db.prepare('SELECT * FROM questions WHERE id = ?').get(id) as Question | null;
}

// Teams
export function getTeams(): Team[] {
	return db.prepare('SELECT * FROM teams ORDER BY name').all() as Team[];
}

export function getTeamByCode(code: string): Team | null {
	return db.prepare('SELECT * FROM teams WHERE code = ?').get(code) as Team | null;
}

export function createTeam(name: string): Team {
	// Generate unique 4-digit code
	let code: string;
	let attempts = 0;
	do {
		code = String(Math.floor(1000 + Math.random() * 9000));
		attempts++;
		if (attempts > 100) throw new Error('Could not generate unique code');
	} while (db.prepare('SELECT 1 FROM teams WHERE code = ?').get(code));

	const result = db.prepare('INSERT INTO teams (name, code) VALUES (?, ?)').run(name, code);
	return db.prepare('SELECT * FROM teams WHERE id = ?').get(result.lastInsertRowid) as Team;
}

export function updateTeam(id: number, name: string): Team | null {
	db.prepare('UPDATE teams SET name = ? WHERE id = ?').run(name, id);
	return db.prepare('SELECT * FROM teams WHERE id = ?').get(id) as Team | null;
}

export function deleteTeam(id: number): void {
	db.prepare('DELETE FROM teams WHERE id = ?').run(id);
}

// Answers
export function getAnswers(questionId: number): (Answer & { team_name: string })[] {
	return db.prepare(`
		SELECT a.*, t.name as team_name
		FROM answers a
		JOIN teams t ON a.team_id = t.id
		WHERE a.question_id = ?
		ORDER BY t.name
	`).all(questionId) as (Answer & { team_name: string })[];
}

export function getTeamAnswer(questionId: number, teamId: number): Answer | null {
	return db.prepare('SELECT * FROM answers WHERE question_id = ? AND team_id = ?').get(questionId, teamId) as Answer | null;
}

export function upsertAnswer(questionId: number, teamId: number, text: string): Answer {
	db.prepare(`
		INSERT INTO answers (question_id, team_id, text, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(question_id, team_id)
		DO UPDATE SET text = ?, updated_at = CURRENT_TIMESTAMP
	`).run(questionId, teamId, text, text);
	return db.prepare('SELECT * FROM answers WHERE question_id = ? AND team_id = ?').get(questionId, teamId) as Answer;
}

export function gradeAnswer(answerId: number, grading: 'correct' | 'wrong' | 'partial', points: number): Answer | null {
	db.prepare('UPDATE answers SET grading = ?, points = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?').run(grading, points, answerId);
	return db.prepare('SELECT * FROM answers WHERE id = ?').get(answerId) as Answer | null;
}

// Quiz State
export function getQuizState(): QuizState {
	const state = db.prepare('SELECT * FROM quiz_state WHERE id = 1').get() as { active_question_id: number | null; scoreboard_visible: number };
	return {
		active_question_id: state.active_question_id,
		scoreboard_visible: state.scoreboard_visible === 1
	};
}

export function setActiveQuestion(questionId: number | null): void {
	db.prepare('UPDATE quiz_state SET active_question_id = ? WHERE id = 1').run(questionId);
}

export function setScoreboardVisible(visible: boolean): void {
	db.prepare('UPDATE quiz_state SET scoreboard_visible = ? WHERE id = 1').run(visible ? 1 : 0);
}

// Scoreboard
export function getScoreboard(): { team_id: number; team_name: string; total_points: number }[] {
	return db.prepare(`
		SELECT t.id as team_id, t.name as team_name, COALESCE(SUM(a.points), 0) as total_points
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.points IS NOT NULL
		GROUP BY t.id, t.name
		ORDER BY total_points DESC, t.name
	`).all() as { team_id: number; team_name: string; total_points: number }[];
}

export default db;
