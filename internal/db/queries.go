package db

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
)

type Round struct {
	ID        int64
	Name      string
	OrderNum  int
	CreatedAt string
	Questions []Question
}

type RoundView struct {
	Round
	RoundNumber   int
	QuestionCount int
}

type Question struct {
	ID              int64
	RoundID         int64
	Text            string
	MaxPoints       float64
	OrderNum        int
	Status          string // "pending", "active", "closed"
	MediaURL        string
	MediaType       string // "", "image", "video", "audio"
	CorrectAnswer   string
	ShowMediaOnPlay bool
	CreatedAt       string
}

// ActiveQuestionView is a Question enriched with its round name and 1-based position.
type ActiveQuestionView struct {
	Question
	RoundName      string
	QuestionNumber int
}

type Team struct {
	ID        int64
	Name      string
	Code      string
	CreatedAt string
}

type Answer struct {
	ID         int64
	QuestionID int64
	TeamID     int64
	Text       string
	Points     *float64
	Grading    string // "", "correct", "wrong", "partial"
	CreatedAt  string
	UpdatedAt  string
}

type TeamAnswerRow struct {
	TeamID   int64
	TeamName string
	AnswerID *int64
	Text     string
	Points   *float64
	Grading  string
}

type QuizState struct {
	ActiveQuestionID        *int64
	ActiveRoundID           *int64
	ScoreboardVisible       bool
	ScoreboardRevealedCount int
	QuizStarted             bool
	ChatVisible             bool
}

type ScoreboardEntry struct {
	TeamID      int64
	TeamName    string
	TotalPoints float64
}

type ChatMessage struct {
	ID        int64
	TeamID    int64
	TeamName  string
	Text      string
	CreatedAt string
}

type ExportQuestion struct {
	Text            string  `json:"text"`
	MaxPoints       float64 `json:"maxPoints"`
	CorrectAnswer   string  `json:"correctAnswer,omitempty"`
	ShowMediaOnPlay bool    `json:"showMediaOnPlay,omitempty"`
}

type ExportRound struct {
	Name      string           `json:"name"`
	Questions []ExportQuestion `json:"questions"`
}

type QuizExport struct {
	Version int           `json:"version"`
	Rounds  []ExportRound `json:"rounds"`
}

// --- Rounds ---

func (s *Store) GetRounds() ([]Round, error) {
	rows, err := s.db.Query(`SELECT id, name, order_num, created_at FROM rounds ORDER BY order_num, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rounds []Round
	for rows.Next() {
		var r Round
		if err := rows.Scan(&r.ID, &r.Name, &r.OrderNum, &r.CreatedAt); err != nil {
			return nil, err
		}
		rounds = append(rounds, r)
	}
	return rounds, rows.Err()
}

func (s *Store) GetRoundView(id int64) (*RoundView, error) {
	var r Round
	err := s.db.QueryRow(`SELECT id, name, order_num, created_at FROM rounds WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.OrderNum, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var roundNum int
	if err := s.db.QueryRow(`
		SELECT COUNT(*) + 1 FROM rounds
		WHERE order_num < ? OR (order_num = ? AND id < ?)
	`, r.OrderNum, r.OrderNum, r.ID).Scan(&roundNum); err != nil {
		return nil, err
	}
	var qCount int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM questions WHERE round_id = ?`, r.ID).Scan(&qCount); err != nil {
		return nil, err
	}
	return &RoundView{
		Round:         r,
		RoundNumber:   roundNum,
		QuestionCount: qCount,
	}, nil
}

func (s *Store) GetRoundsWithQuestions() ([]Round, error) {
	rounds, err := s.GetRounds()
	if err != nil {
		return nil, err
	}
	questions, err := s.GetAllQuestions()
	if err != nil {
		return nil, err
	}

	byRound := make(map[int64][]Question, len(rounds))
	for _, q := range questions {
		byRound[q.RoundID] = append(byRound[q.RoundID], q)
	}
	for i := range rounds {
		rounds[i].Questions = byRound[rounds[i].ID]
	}
	return rounds, nil
}

func (s *Store) CreateRound(name string) (Round, error) {
	var next int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(order_num), -1) + 1 FROM rounds`).Scan(&next); err != nil {
		return Round{}, err
	}
	var r Round
	err := s.db.QueryRow(
		`INSERT INTO rounds (name, order_num) VALUES (?, ?) RETURNING id, name, order_num, created_at`,
		name, next,
	).Scan(&r.ID, &r.Name, &r.OrderNum, &r.CreatedAt)
	return r, err
}

func (s *Store) UpdateRound(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE rounds SET name = ? WHERE id = ?`, name, id)
	return err
}

func (s *Store) GetMediaURLsForRound(roundID int64) ([]string, error) {
	rows, err := s.db.Query(`SELECT media_url FROM questions WHERE round_id = ? AND media_url IS NOT NULL AND media_url != ''`, roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var urls []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		urls = append(urls, u)
	}
	return urls, rows.Err()
}

func (s *Store) DeleteRound(id int64) error {
	_, err := s.db.Exec(`
		UPDATE quiz_state
		SET active_question_id = CASE
			WHEN active_question_id IN (SELECT id FROM questions WHERE round_id = ?) THEN NULL
			ELSE active_question_id
		END,
		active_round_id = CASE
			WHEN active_round_id = ? THEN NULL
			ELSE active_round_id
		END
		WHERE id = 1
	`, id, id)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM rounds WHERE id = ?`, id)
	return err
}

func (s *Store) ExportQuiz() (QuizExport, error) {
	rounds, err := s.GetRoundsWithQuestions()
	if err != nil {
		return QuizExport{}, err
	}
	out := QuizExport{
		Version: 1,
		Rounds:  make([]ExportRound, 0, len(rounds)),
	}
	for _, r := range rounds {
		er := ExportRound{
			Name:      r.Name,
			Questions: make([]ExportQuestion, 0, len(r.Questions)),
		}
		for _, q := range r.Questions {
			er.Questions = append(er.Questions, ExportQuestion{
				Text:            q.Text,
				MaxPoints:       q.MaxPoints,
				CorrectAnswer:   q.CorrectAnswer,
				ShowMediaOnPlay: q.ShowMediaOnPlay,
			})
		}
		out.Rounds = append(out.Rounds, er)
	}
	return out, nil
}

func (s *Store) ImportQuiz(data QuizExport) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var nextRoundOrder int
	if err := tx.QueryRow(`SELECT COALESCE(MAX(order_num), -1) + 1 FROM rounds`).Scan(&nextRoundOrder); err != nil {
		return err
	}

	for _, r := range data.Rounds {
		if r.Name == "" {
			continue
		}
		var roundID int64
		if err := tx.QueryRow(
			`INSERT INTO rounds (name, order_num) VALUES (?, ?) RETURNING id`,
			r.Name, nextRoundOrder,
		).Scan(&roundID); err != nil {
			return err
		}
		nextRoundOrder++

		for qIdx, q := range r.Questions {
			if q.Text == "" {
				continue
			}
			pts := q.MaxPoints
			if pts <= 0 {
				pts = 1
			}
			showMedia := 0
			if q.ShowMediaOnPlay {
				showMedia = 1
			}
			if _, err := tx.Exec(`
				INSERT INTO questions (round_id, text, max_points, order_num, correct_answer, show_media_on_play)
				VALUES (?, ?, ?, ?, ?, ?)
			`, roundID, q.Text, pts, qIdx, q.CorrectAnswer, showMedia); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// --- Questions ---

func scanQuestion(scan func(dest ...any) error) (Question, error) {
	var q Question
	var mediaURL, mediaType sql.NullString
	var showMedia int
	err := scan(
		&q.ID, &q.RoundID, &q.Text, &q.MaxPoints, &q.OrderNum, &q.Status,
		&mediaURL, &mediaType, &q.CorrectAnswer, &showMedia, &q.CreatedAt,
	)
	if err != nil {
		return Question{}, err
	}
	q.MediaURL = mediaURL.String
	q.MediaType = mediaType.String
	q.ShowMediaOnPlay = showMedia == 1
	return q, nil
}

func (s *Store) GetAllQuestions() ([]Question, error) {
	rows, err := s.db.Query(`
		SELECT id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, show_media_on_play, created_at
		FROM questions
		ORDER BY round_id, order_num, id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Question
	for rows.Next() {
		q, err := scanQuestion(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (s *Store) GetQuestion(id int64) (*Question, error) {
	row := s.db.QueryRow(`
		SELECT id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, show_media_on_play, created_at
		FROM questions WHERE id = ?
	`, id)
	q, err := scanQuestion(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (s *Store) GetQuestionView(id int64) (*ActiveQuestionView, error) {
	q, err := s.GetQuestion(id)
	if err != nil || q == nil {
		return nil, err
	}
	var roundName string
	if err := s.db.QueryRow(`SELECT name FROM rounds WHERE id = ?`, q.RoundID).Scan(&roundName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			roundName = "Unknown Round"
		} else {
			return nil, err
		}
	}
	var pos int
	err = s.db.QueryRow(`
		SELECT COUNT(*) + 1 FROM questions
		WHERE round_id = ? AND (order_num < ? OR (order_num = ? AND id < ?))
	`, q.RoundID, q.OrderNum, q.OrderNum, q.ID).Scan(&pos)
	if err != nil {
		return nil, err
	}
	return &ActiveQuestionView{
		Question:       *q,
		RoundName:      roundName,
		QuestionNumber: pos,
	}, nil
}

// GetNextQuestion returns the next question in quiz order after currentID (or
// the first question overall if currentID is nil).
func (s *Store) GetNextQuestion(currentID *int64) (*ActiveQuestionView, error) {
	rounds, err := s.GetRoundsWithQuestions()
	if err != nil {
		return nil, err
	}
	foundCurrent := currentID == nil
	for _, r := range rounds {
		for i, q := range r.Questions {
			if foundCurrent {
				return &ActiveQuestionView{
					Question:       q,
					RoundName:      r.Name,
					QuestionNumber: i + 1,
				}, nil
			}
			if currentID != nil && q.ID == *currentID {
				foundCurrent = true
			}
		}
	}
	return nil, nil
}

func (s *Store) CreateQuestion(roundID int64, text string, maxPoints float64, correctAnswer string) (Question, error) {
	if maxPoints <= 0 {
		maxPoints = 1
	}
	var next int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(order_num), -1) + 1 FROM questions WHERE round_id = ?`, roundID).Scan(&next); err != nil {
		return Question{}, err
	}
	row := s.db.QueryRow(`
		INSERT INTO questions (round_id, text, max_points, order_num, correct_answer)
		VALUES (?, ?, ?, ?, ?)
		RETURNING id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, show_media_on_play, created_at
	`, roundID, text, maxPoints, next, correctAnswer)
	return scanQuestion(row.Scan)
}

func (s *Store) UpdateQuestion(id int64, text string, maxPoints float64, correctAnswer, mediaURL, mediaType string, showMediaOnPlay bool) error {
	if maxPoints <= 0 {
		maxPoints = 1
	}
	var mURL, mType any
	if mediaURL != "" {
		mURL = mediaURL
		mType = mediaType
	}
	showMedia := 0
	if showMediaOnPlay && mediaURL != "" {
		showMedia = 1
	}
	_, err := s.db.Exec(
		`UPDATE questions SET text = ?, max_points = ?, correct_answer = ?, media_url = ?, media_type = ?, show_media_on_play = ? WHERE id = ?`,
		text, maxPoints, correctAnswer, mURL, mType, showMedia, id,
	)
	return err
}

func (s *Store) DeleteQuestion(id int64) error {
	_, err := s.db.Exec(`UPDATE quiz_state SET active_question_id = NULL WHERE id = 1 AND active_question_id = ?`, id)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`DELETE FROM questions WHERE id = ?`, id)
	return err
}

func (s *Store) CountMediaReferences(mediaURL string) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM questions WHERE media_url = ?`, mediaURL).Scan(&count)
	return count, err
}

func (s *Store) ReorderQuestions(roundID int64, questionIDs []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`UPDATE questions SET order_num = ? WHERE id = ? AND round_id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for i, qid := range questionIDs {
		if _, err := stmt.Exec(i, qid, roundID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) SetQuestionStatus(id int64, status string) error {
	_, err := s.db.Exec(`UPDATE questions SET status = ? WHERE id = ?`, status, id)
	return err
}

// --- Teams ---

func (s *Store) GetTeams() ([]Team, error) {
	rows, err := s.db.Query(`SELECT id, name, code, created_at FROM teams ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var teams []Team
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.ID, &t.Name, &t.Code, &t.CreatedAt); err != nil {
			return nil, err
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

func (s *Store) GetTeamByCode(code string) (*Team, error) {
	var t Team
	err := s.db.QueryRow(`SELECT id, name, code, created_at FROM teams WHERE code = ?`, code).
		Scan(&t.ID, &t.Name, &t.Code, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) GetTeamByID(id int64) (*Team, error) {
	var t Team
	err := s.db.QueryRow(`SELECT id, name, code, created_at FROM teams WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Code, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) CreateTeam(name string) (Team, error) {
	var code string
	for attempts := 0; attempts < 100; attempts++ {
		n, err := rand.Int(rand.Reader, big.NewInt(9000))
		if err != nil {
			return Team{}, err
		}
		candidate := fmt.Sprintf("%04d", 1000+n.Int64())
		var exists int
		err = s.db.QueryRow(`SELECT 1 FROM teams WHERE code = ?`, candidate).Scan(&exists)
		if errors.Is(err, sql.ErrNoRows) {
			code = candidate
			break
		}
		if err != nil {
			return Team{}, err
		}
	}
	if code == "" {
		return Team{}, errors.New("could not generate unique team code")
	}

	var t Team
	err := s.db.QueryRow(
		`INSERT INTO teams (name, code) VALUES (?, ?) RETURNING id, name, code, created_at`,
		name, code,
	).Scan(&t.ID, &t.Name, &t.Code, &t.CreatedAt)
	return t, err
}

func (s *Store) UpdateTeam(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE teams SET name = ? WHERE id = ?`, name, id)
	return err
}

func (s *Store) DeleteTeam(id int64) error {
	_, err := s.db.Exec(`DELETE FROM teams WHERE id = ?`, id)
	return err
}

// --- Answers ---

// GetAnswersForQuestion returns all teams with their answer for questionID,
// ordered with submitted-but-ungraded first, then graded, then waiting.
func (s *Store) GetAnswersForQuestion(questionID int64) ([]TeamAnswerRow, error) {
	rows, err := s.db.Query(`
		SELECT
			t.id,
			t.name,
			a.id,
			COALESCE(a.text, ''),
			a.points,
			COALESCE(a.grading, '')
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.question_id = ?
		ORDER BY
			CASE
				WHEN a.id IS NOT NULL AND (a.grading IS NULL OR a.grading = '') THEN 0
				WHEN a.id IS NOT NULL THEN 1
				ELSE 2
			END,
			t.name COLLATE NOCASE
	`, questionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TeamAnswerRow
	for rows.Next() {
		var r TeamAnswerRow
		var ansID sql.NullInt64
		var pts sql.NullFloat64
		if err := rows.Scan(&r.TeamID, &r.TeamName, &ansID, &r.Text, &pts, &r.Grading); err != nil {
			return nil, err
		}
		if ansID.Valid {
			v := ansID.Int64
			r.AnswerID = &v
		}
		if pts.Valid {
			v := pts.Float64
			r.Points = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CountSubmittedAnswers(questionID int64) (submitted int, totalTeams int, err error) {
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM teams`).Scan(&totalTeams); err != nil {
		return 0, 0, err
	}
	if err = s.db.QueryRow(`SELECT COUNT(*) FROM answers WHERE question_id = ?`, questionID).Scan(&submitted); err != nil {
		return 0, 0, err
	}
	return submitted, totalTeams, nil
}

func (s *Store) GetTeamAnswer(questionID, teamID int64) (*Answer, error) {
	var a Answer
	var pts sql.NullFloat64
	var grading sql.NullString
	err := s.db.QueryRow(`
		SELECT id, question_id, team_id, text, points, grading, created_at, updated_at
		FROM answers WHERE question_id = ? AND team_id = ?
	`, questionID, teamID).Scan(&a.ID, &a.QuestionID, &a.TeamID, &a.Text, &pts, &grading, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if pts.Valid {
		v := pts.Float64
		a.Points = &v
	}
	a.Grading = grading.String
	return &a, nil
}

// UpsertAnswer saves or updates a team's answer and clears any prior grading.
func (s *Store) UpsertAnswer(questionID, teamID int64, text string) error {
	_, err := s.db.Exec(`
		INSERT INTO answers (question_id, team_id, text, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(question_id, team_id)
		DO UPDATE SET text = excluded.text, points = NULL, grading = NULL, updated_at = CURRENT_TIMESTAMP
	`, questionID, teamID, text)
	return err
}

func (s *Store) GradeAnswer(answerID int64, grading string, points float64) (int64, error) {
	var questionID int64
	err := s.db.QueryRow(`
		UPDATE answers
		SET grading = ?, points = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
		RETURNING question_id
	`, grading, points, answerID).Scan(&questionID)
	return questionID, err
}

// --- Quiz State ---

func (s *Store) GetQuizState() (QuizState, error) {
	var activeQ, activeR sql.NullInt64
	var sbVis, sbRev, started, chatVis int
	err := s.db.QueryRow(`
		SELECT active_question_id, active_round_id, scoreboard_visible, scoreboard_revealed_count, quiz_started, chat_visible
		FROM quiz_state WHERE id = 1
	`).Scan(&activeQ, &activeR, &sbVis, &sbRev, &started, &chatVis)
	if err != nil {
		return QuizState{}, err
	}
	st := QuizState{
		ScoreboardVisible:       sbVis == 1,
		ScoreboardRevealedCount: sbRev,
		QuizStarted:             started == 1,
		ChatVisible:             chatVis == 1,
	}
	if activeQ.Valid {
		v := activeQ.Int64
		st.ActiveQuestionID = &v
	}
	if activeR.Valid {
		v := activeR.Int64
		st.ActiveRoundID = &v
	}
	return st, nil
}

func (s *Store) StartQuestion(questionID int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`UPDATE questions SET status = 'active' WHERE id = ?`, questionID); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quiz_state
		SET active_question_id = ?, active_round_id = NULL, quiz_started = 1, scoreboard_visible = 0, scoreboard_revealed_count = 0
		WHERE id = 1
	`, questionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetActiveRound(roundID int64) error {
	_, err := s.db.Exec(`
		UPDATE quiz_state
		SET active_round_id = ?, active_question_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0
		WHERE id = 1
	`, roundID)
	return err
}

func (s *Store) ClearActiveQuestion() error {
	_, err := s.db.Exec(`UPDATE quiz_state SET active_question_id = NULL, active_round_id = NULL WHERE id = 1`)
	return err
}

func (s *Store) SetScoreboardVisible(visible bool) error {
	v := 0
	if visible {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE quiz_state SET scoreboard_visible = ?, scoreboard_revealed_count = 0 WHERE id = 1`, v)
	return err
}

func (s *Store) SetScoreboardRevealedCount(count int) error {
	if count < 0 {
		count = 0
	}
	_, err := s.db.Exec(`UPDATE quiz_state SET scoreboard_revealed_count = ? WHERE id = 1`, count)
	return err
}

func (s *Store) SetChatVisible(visible bool) error {
	v := 0
	if visible {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE quiz_state SET chat_visible = ? WHERE id = 1`, v)
	return err
}

func (s *Store) ResetQuizState() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`
		UPDATE quiz_state
		SET active_question_id = NULL, active_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0, quiz_started = 0
		WHERE id = 1
	`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE questions SET status = 'pending'`); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) WipeAnswersAndMessages() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM answers`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM messages`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quiz_state
		SET active_question_id = NULL, active_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0, quiz_started = 0
		WHERE id = 1
	`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE questions SET status = 'pending'`); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Scoreboard ---

func (s *Store) GetScoreboard() ([]ScoreboardEntry, error) {
	rows, err := s.db.Query(`
		SELECT t.id, t.name, COALESCE(SUM(a.points), 0) AS total_points
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.points IS NOT NULL
		GROUP BY t.id, t.name
		ORDER BY total_points DESC, t.name COLLATE NOCASE
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScoreboardEntry
	for rows.Next() {
		var e ScoreboardEntry
		if err := rows.Scan(&e.TeamID, &e.TeamName, &e.TotalPoints); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// --- Messages ---

func (s *Store) CreateMessage(teamID int64, text string) (ChatMessage, error) {
	var id int64
	var createdAt string
	err := s.db.QueryRow(
		`INSERT INTO messages (team_id, text) VALUES (?, ?) RETURNING id, created_at`,
		teamID, text,
	).Scan(&id, &createdAt)
	if err != nil {
		return ChatMessage{}, err
	}

	var teamName string
	_ = s.db.QueryRow(`SELECT name FROM teams WHERE id = ?`, teamID).Scan(&teamName)

	return ChatMessage{
		ID:        id,
		TeamID:    teamID,
		TeamName:  teamName,
		Text:      text,
		CreatedAt: createdAt,
	}, nil
}

func (s *Store) DeleteMessage(id int64) error {
	_, err := s.db.Exec(`DELETE FROM messages WHERE id = ?`, id)
	return err
}

func (s *Store) GetRecentMessages(limit int) ([]ChatMessage, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT id, team_id, team_name, text, created_at FROM (
			SELECT m.id, m.team_id, t.name AS team_name, m.text, m.created_at
			FROM messages m
			JOIN teams t ON m.team_id = t.id
			ORDER BY m.id DESC
			LIMIT ?
		) ORDER BY id ASC
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ChatMessage
	for rows.Next() {
		var m ChatMessage
		if err := rows.Scan(&m.ID, &m.TeamID, &m.TeamName, &m.Text, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
