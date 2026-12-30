package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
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
	AcceptedAnswers []string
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
	AvatarURL string
	CreatedAt string
}

type Answer struct {
	ID           int64
	QuestionID   int64
	TeamID       int64
	Text         string
	Points       *float64
	Grading      string // "", "correct", "wrong", "partial"
	AISuggestion string // "", "correct", "wrong"
	AIConfidence *float64
	AISource     string // "", "exact", "typesafe"
	CreatedAt    string
	UpdatedAt    string
}

type TeamAnswerRow struct {
	TeamID       int64
	TeamName     string
	AvatarURL    string
	AnswerID     *int64
	Text         string
	Points       *float64
	Grading      string
	AISuggestion string
	AIConfidence *float64
	AISource     string
}

type QuizState struct {
	ActiveQuestionID        *int64
	ActiveRoundID           *int64
	ProgressRoundID         *int64
	ScoreboardVisible       bool
	ScoreboardRevealedCount int
	QuizStarted             bool
}

type ScoreboardEntry struct {
	TeamID      int64
	TeamName    string
	AvatarURL   string
	TotalPoints float64
}

type RoundProgressTeam struct {
	TeamID       int64
	TeamName     string
	AvatarURL    string
	RoundScores  []float64 // score earned in each round (0..upToRound)
	Cumulative   []float64 // cumulative score after each round
	Ranks        []int     // 1-based rank after each round
	CurrentRank  int
	PreviousRank int // 0 if this is round 1
	RankDelta    int // PreviousRank - CurrentRank (>0 = moved up, <0 = moved down)
	RoundPoints  float64
	TotalPoints  float64
}

type RoundProgressView struct {
	Round      RoundView
	Rounds     []Round // all rounds up to and including Round
	Entries    []RoundProgressTeam
	HasHistory bool // true when there is at least one previous round
}

type ChatMessage struct {
	ID        int64
	TeamID    int64
	TeamName  string
	AvatarURL string
	Text      string
	CreatedAt string
}

type ExportQuestion struct {
	Text            string   `json:"text"`
	MaxPoints       float64  `json:"maxPoints"`
	CorrectAnswer   string   `json:"correctAnswer,omitempty"`
	AcceptedAnswers []string `json:"acceptedAnswers,omitempty"`
	ShowMediaOnPlay bool     `json:"showMediaOnPlay,omitempty"`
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

func encodeAcceptedAnswers(list []string) string {
	clean := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, s := range list {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		clean = append(clean, s)
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return "[]"
	}
	return string(raw)
}

func decodeAcceptedAnswers(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil
	}
	return out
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
		END,
		progress_round_id = CASE
			WHEN progress_round_id = ? THEN NULL
			ELSE progress_round_id
		END
		WHERE id = 1
	`, id, id, id)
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
				AcceptedAnswers: q.AcceptedAnswers,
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
			acceptedJSON := encodeAcceptedAnswers(q.AcceptedAnswers)
			if _, err := tx.Exec(`
				INSERT INTO questions (round_id, text, max_points, order_num, correct_answer, accepted_answers, show_media_on_play)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`, roundID, q.Text, pts, qIdx, q.CorrectAnswer, acceptedJSON, showMedia); err != nil {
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
	var acceptedRaw string
	var showMedia int
	err := scan(
		&q.ID, &q.RoundID, &q.Text, &q.MaxPoints, &q.OrderNum, &q.Status,
		&mediaURL, &mediaType, &q.CorrectAnswer, &acceptedRaw, &showMedia, &q.CreatedAt,
	)
	if err != nil {
		return Question{}, err
	}
	q.MediaURL = mediaURL.String
	q.MediaType = mediaType.String
	q.AcceptedAnswers = decodeAcceptedAnswers(acceptedRaw)
	q.ShowMediaOnPlay = showMedia == 1
	return q, nil
}

func (s *Store) GetAllQuestions() ([]Question, error) {
	rows, err := s.db.Query(`
		SELECT id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, accepted_answers, show_media_on_play, created_at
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
		SELECT id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, accepted_answers, show_media_on_play, created_at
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

func (s *Store) CreateQuestion(roundID int64, text string, maxPoints float64, correctAnswer string, acceptedAnswers ...string) (Question, error) {
	if maxPoints <= 0 {
		maxPoints = 1
	}
	var next int
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(order_num), -1) + 1 FROM questions WHERE round_id = ?`, roundID).Scan(&next); err != nil {
		return Question{}, err
	}
	acceptedJSON := encodeAcceptedAnswers(acceptedAnswers)
	row := s.db.QueryRow(`
		INSERT INTO questions (round_id, text, max_points, order_num, correct_answer, accepted_answers)
		VALUES (?, ?, ?, ?, ?, ?)
		RETURNING id, round_id, text, max_points, order_num, status, media_url, media_type, correct_answer, accepted_answers, show_media_on_play, created_at
	`, roundID, text, maxPoints, next, correctAnswer, acceptedJSON)
	return scanQuestion(row.Scan)
}

func (s *Store) UpdateQuestion(id int64, text string, maxPoints float64, correctAnswer string, acceptedAnswers []string, mediaURL, mediaType string, showMediaOnPlay bool) error {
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
	acceptedJSON := encodeAcceptedAnswers(acceptedAnswers)
	_, err := s.db.Exec(
		`UPDATE questions SET text = ?, max_points = ?, correct_answer = ?, accepted_answers = ?, media_url = ?, media_type = ?, show_media_on_play = ? WHERE id = ?`,
		text, maxPoints, correctAnswer, acceptedJSON, mURL, mType, showMedia, id,
	)
	return err
}

func (s *Store) AddAcceptedAnswer(questionID int64, answer string) error {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return nil
	}
	q, err := s.GetQuestion(questionID)
	if err != nil || q == nil {
		return err
	}
	updated := append(q.AcceptedAnswers, answer)
	_, err = s.db.Exec(`UPDATE questions SET accepted_answers = ? WHERE id = ?`, encodeAcceptedAnswers(updated), questionID)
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
	rows, err := s.db.Query(`SELECT id, name, code, avatar_url, created_at FROM teams ORDER BY name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var teams []Team
	for rows.Next() {
		var t Team
		if err := rows.Scan(&t.ID, &t.Name, &t.Code, &t.AvatarURL, &t.CreatedAt); err != nil {
			return nil, err
		}
		teams = append(teams, t)
	}
	return teams, rows.Err()
}

func (s *Store) GetTeamByCode(code string) (*Team, error) {
	var t Team
	err := s.db.QueryRow(`SELECT id, name, code, avatar_url, created_at FROM teams WHERE code = ?`, code).
		Scan(&t.ID, &t.Name, &t.Code, &t.AvatarURL, &t.CreatedAt)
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
	err := s.db.QueryRow(`SELECT id, name, code, avatar_url, created_at FROM teams WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Code, &t.AvatarURL, &t.CreatedAt)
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
		`INSERT INTO teams (name, code) VALUES (?, ?) RETURNING id, name, code, avatar_url, created_at`,
		name, code,
	).Scan(&t.ID, &t.Name, &t.Code, &t.AvatarURL, &t.CreatedAt)
	return t, err
}

func (s *Store) UpdateTeam(id int64, name string) error {
	_, err := s.db.Exec(`UPDATE teams SET name = ? WHERE id = ?`, name, id)
	return err
}

func (s *Store) UpdateTeamAvatar(id int64, avatarURL string) error {
	_, err := s.db.Exec(`UPDATE teams SET avatar_url = ? WHERE id = ?`, avatarURL, id)
	return err
}

func (s *Store) CountAvatarReferences(avatarURL string) (int, error) {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM teams WHERE avatar_url = ?`, avatarURL).Scan(&count)
	return count, err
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
			t.avatar_url,
			a.id,
			COALESCE(a.text, ''),
			a.points,
			COALESCE(a.grading, ''),
			COALESCE(a.ai_suggestion, ''),
			a.ai_confidence,
			COALESCE(a.ai_source, '')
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
		var conf sql.NullFloat64
		if err := rows.Scan(
			&r.TeamID, &r.TeamName, &r.AvatarURL,
			&ansID, &r.Text, &pts, &r.Grading,
			&r.AISuggestion, &conf, &r.AISource,
		); err != nil {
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
		if conf.Valid {
			v := conf.Float64
			r.AIConfidence = &v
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
	var conf sql.NullFloat64
	err := s.db.QueryRow(`
		SELECT id, question_id, team_id, text, points, grading, ai_suggestion, ai_confidence, ai_source, created_at, updated_at
		FROM answers WHERE question_id = ? AND team_id = ?
	`, questionID, teamID).Scan(
		&a.ID, &a.QuestionID, &a.TeamID, &a.Text, &pts, &grading,
		&a.AISuggestion, &conf, &a.AISource, &a.CreatedAt, &a.UpdatedAt,
	)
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
	if conf.Valid {
		v := conf.Float64
		a.AIConfidence = &v
	}
	a.Grading = grading.String
	return &a, nil
}

// UpsertAnswer saves or updates a team's answer and clears any prior grading or AI suggestion.
func (s *Store) UpsertAnswer(questionID, teamID int64, text string) error {
	_, err := s.db.Exec(`
		INSERT INTO answers (question_id, team_id, text, updated_at)
		VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(question_id, team_id)
		DO UPDATE SET text = excluded.text, points = NULL, grading = NULL, ai_suggestion = '', ai_confidence = NULL, ai_source = '', updated_at = CURRENT_TIMESTAMP
	`, questionID, teamID, text)
	return err
}

// SetAnswerAI records an AI/local suggestion and confidence score on an answer,
// guarding on expectedText so a late async evaluation never overwrites a newer submission.
// If autoGradePoints is non-nil and the answer is still ungraded, it also grades it.
func (s *Store) SetAnswerAI(answerID int64, expectedText, suggestion string, confidence float64, source string, autoGrade string, autoGradePoints *float64) error {
	if autoGrade != "" && autoGradePoints != nil {
		_, err := s.db.Exec(`
			UPDATE answers
			SET ai_suggestion = ?,
				ai_confidence = ?,
				ai_source = ?,
				grading = CASE WHEN grading IS NULL OR grading = '' THEN ? ELSE grading END,
				points = CASE WHEN grading IS NULL OR grading = '' THEN ? ELSE points END,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = ? AND text = ?
		`, suggestion, confidence, source, autoGrade, *autoGradePoints, answerID, expectedText)
		return err
	}
	_, err := s.db.Exec(`
		UPDATE answers
		SET ai_suggestion = ?, ai_confidence = ?, ai_source = ?
		WHERE id = ? AND text = ?
	`, suggestion, confidence, source, answerID, expectedText)
	return err
}

// SetAnswerAIPending marks an answer as currently being evaluated by TypeSafe AI,
// guarding on expectedText so a newer submission is never clobbered.
func (s *Store) SetAnswerAIPending(answerID int64, expectedText string) error {
	_, err := s.db.Exec(`
		UPDATE answers
		SET ai_suggestion = 'pending', ai_confidence = NULL, ai_source = 'typesafe'
		WHERE id = ? AND text = ?
	`, answerID, expectedText)
	return err
}

// SetAnswerAIError records a failed TypeSafe AI evaluation on an answer so the
// host sees why no confidence score appeared.
func (s *Store) SetAnswerAIError(answerID int64, expectedText, errMsg string) error {
	errMsg = strings.TrimSpace(errMsg)
	if len(errMsg) > 180 {
		errMsg = errMsg[:180] + "..."
	}
	source := "error"
	if errMsg != "" {
		source = "error: " + errMsg
	}
	_, err := s.db.Exec(`
		UPDATE answers
		SET ai_suggestion = 'error', ai_confidence = NULL, ai_source = ?
		WHERE id = ? AND text = ?
	`, source, answerID, expectedText)
	return err
}

// ClearQuestionAnswers removes all submitted answers for a single question.
func (s *Store) ClearQuestionAnswers(questionID int64) error {
	_, err := s.db.Exec(`DELETE FROM answers WHERE question_id = ?`, questionID)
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

func (s *Store) ClearAnswerGrading(answerID int64) (int64, error) {
	var questionID int64
	err := s.db.QueryRow(`
		UPDATE answers
		SET grading = NULL, points = NULL, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
		RETURNING question_id
	`, answerID).Scan(&questionID)
	return questionID, err
}

func (s *Store) GradeAnswers(answerIDs []int64, grading string, points float64) (int64, error) {
	if len(answerIDs) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var qID int64
	for _, id := range answerIDs {
		var curQ int64
		if err := tx.QueryRow(`
			UPDATE answers
			SET grading = ?, points = ?, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
			RETURNING question_id
		`, grading, points, id).Scan(&curQ); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return 0, err
		}
		qID = curQ
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return qID, nil
}

func (s *Store) ClearAnswersGrading(answerIDs []int64) (int64, error) {
	if len(answerIDs) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var qID int64
	for _, id := range answerIDs {
		var curQ int64
		if err := tx.QueryRow(`
			UPDATE answers
			SET grading = NULL, points = NULL, updated_at = CURRENT_TIMESTAMP
			WHERE id = ?
			RETURNING question_id
		`, id).Scan(&curQ); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				continue
			}
			return 0, err
		}
		qID = curQ
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return qID, nil
}

// --- Quiz State ---

func (s *Store) GetQuizState() (QuizState, error) {
	var activeQ, activeR, progressR sql.NullInt64
	var sbVis, sbRev, started int
	err := s.db.QueryRow(`
		SELECT active_question_id, active_round_id, progress_round_id, scoreboard_visible, scoreboard_revealed_count, quiz_started
		FROM quiz_state WHERE id = 1
	`).Scan(&activeQ, &activeR, &progressR, &sbVis, &sbRev, &started)
	if err != nil {
		return QuizState{}, err
	}
	st := QuizState{
		ScoreboardVisible:       sbVis == 1,
		ScoreboardRevealedCount: sbRev,
		QuizStarted:             started == 1,
	}
	if activeQ.Valid {
		v := activeQ.Int64
		st.ActiveQuestionID = &v
	}
	if activeR.Valid {
		v := activeR.Int64
		st.ActiveRoundID = &v
	}
	if progressR.Valid {
		v := progressR.Int64
		st.ProgressRoundID = &v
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
		SET active_question_id = ?, active_round_id = NULL, progress_round_id = NULL, quiz_started = 1, scoreboard_visible = 0, scoreboard_revealed_count = 0
		WHERE id = 1
	`, questionID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) SetActiveRound(roundID int64) error {
	_, err := s.db.Exec(`
		UPDATE quiz_state
		SET active_round_id = ?, active_question_id = NULL, progress_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0
		WHERE id = 1
	`, roundID)
	return err
}

func (s *Store) SetProgressRound(roundID int64) error {
	_, err := s.db.Exec(`
		UPDATE quiz_state
		SET progress_round_id = ?, active_question_id = NULL, active_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0
		WHERE id = 1
	`, roundID)
	return err
}

func (s *Store) ClearActiveQuestion() error {
	_, err := s.db.Exec(`UPDATE quiz_state SET active_question_id = NULL, active_round_id = NULL, progress_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0 WHERE id = 1`)
	return err
}

func (s *Store) SetScoreboardVisible(visible bool) error {
	v := 0
	if visible {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE quiz_state SET scoreboard_visible = ?, scoreboard_revealed_count = 0, progress_round_id = CASE WHEN ? = 1 THEN NULL ELSE progress_round_id END WHERE id = 1`, v, v)
	return err
}

func (s *Store) SetScoreboardRevealedCount(count int) error {
	if count < 0 {
		count = 0
	}
	_, err := s.db.Exec(`UPDATE quiz_state SET scoreboard_revealed_count = ? WHERE id = 1`, count)
	return err
}

// AllQuestionsClosed reports whether the quiz has questions and none are left to play.
func (s *Store) AllQuestionsClosed() (bool, error) {
	var total, open int
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN status != 'closed' THEN 1 ELSE 0 END), 0) FROM questions`).Scan(&total, &open)
	if err != nil {
		return false, err
	}
	return total > 0 && open == 0, nil
}

func (s *Store) ResetQuizState() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM answers`); err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE quiz_state
		SET active_question_id = NULL, active_round_id = NULL, progress_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0, quiz_started = 0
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
		SET active_question_id = NULL, active_round_id = NULL, progress_round_id = NULL, scoreboard_visible = 0, scoreboard_revealed_count = 0, quiz_started = 0
		WHERE id = 1
	`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE questions SET status = 'pending'`); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Scoreboard & Round Progress ---

func (s *Store) GetScoreboard() ([]ScoreboardEntry, error) {
	rows, err := s.db.Query(`
		SELECT t.id, t.name, t.avatar_url, COALESCE(SUM(a.points), 0) AS total_points
		FROM teams t
		LEFT JOIN answers a ON t.id = a.team_id AND a.points IS NOT NULL
		GROUP BY t.id, t.name, t.avatar_url
		ORDER BY total_points DESC, t.name COLLATE NOCASE
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ScoreboardEntry
	for rows.Next() {
		var e ScoreboardEntry
		if err := rows.Scan(&e.TeamID, &e.TeamName, &e.AvatarURL, &e.TotalPoints); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetRoundProgress computes cumulative scores and rank trajectories for all teams
// across all rounds in quiz order up to and including upToRoundID.
func (s *Store) GetRoundProgress(upToRoundID int64) (*RoundProgressView, error) {
	targetRound, err := s.GetRoundView(upToRoundID)
	if err != nil || targetRound == nil {
		return nil, err
	}

	allRounds, err := s.GetRounds()
	if err != nil {
		return nil, err
	}
	var included []Round
	for _, r := range allRounds {
		included = append(included, r)
		if r.ID == upToRoundID {
			break
		}
	}
	if len(included) == 0 {
		return nil, nil
	}

	teams, err := s.GetTeams()
	if err != nil {
		return nil, err
	}

	// Fetch per-(team, round) points in one query.
	rows, err := s.db.Query(`
		SELECT a.team_id, q.round_id, COALESCE(SUM(a.points), 0)
		FROM answers a
		JOIN questions q ON a.question_id = q.id
		WHERE a.points IS NOT NULL
		GROUP BY a.team_id, q.round_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	roundPoints := make(map[int64]map[int64]float64)
	for rows.Next() {
		var tid, rid int64
		var pts float64
		if err := rows.Scan(&tid, &rid, &pts); err != nil {
			return nil, err
		}
		if roundPoints[tid] == nil {
			roundPoints[tid] = make(map[int64]float64)
		}
		roundPoints[tid][rid] = pts
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	numRounds := len(included)
	entries := make([]RoundProgressTeam, len(teams))
	for i, t := range teams {
		rScores := make([]float64, numRounds)
		cum := make([]float64, numRounds)
		running := 0.0
		for rIdx, r := range included {
			pts := 0.0
			if m := roundPoints[t.ID]; m != nil {
				pts = m[r.ID]
			}
			rScores[rIdx] = pts
			running += pts
			cum[rIdx] = running
		}
		entries[i] = RoundProgressTeam{
			TeamID:      t.ID,
			TeamName:    t.Name,
			AvatarURL:   t.AvatarURL,
			RoundScores: rScores,
			Cumulative:  cum,
			Ranks:       make([]int, numRounds),
			RoundPoints: rScores[numRounds-1],
			TotalPoints: cum[numRounds-1],
		}
	}

	// Compute 1-based competition ranks after each round.
	for rIdx := 0; rIdx < numRounds; rIdx++ {
		order := make([]int, len(entries))
		for i := range entries {
			order[i] = i
		}
		sort.SliceStable(order, func(a, b int) bool {
			pa, pb := entries[order[a]].Cumulative[rIdx], entries[order[b]].Cumulative[rIdx]
			if pa != pb {
				return pa > pb
			}
			return strings.ToLower(entries[order[a]].TeamName) < strings.ToLower(entries[order[b]].TeamName)
		})
		for pos, idx := range order {
			if pos > 0 && entries[order[pos-1]].Cumulative[rIdx] == entries[idx].Cumulative[rIdx] {
				entries[idx].Ranks[rIdx] = entries[order[pos-1]].Ranks[rIdx]
			} else {
				entries[idx].Ranks[rIdx] = pos + 1
			}
		}
	}

	// Sort final standings by cumulative points DESC, then name.
	sort.SliceStable(entries, func(a, b int) bool {
		if entries[a].TotalPoints != entries[b].TotalPoints {
			return entries[a].TotalPoints > entries[b].TotalPoints
		}
		return strings.ToLower(entries[a].TeamName) < strings.ToLower(entries[b].TeamName)
	})

	for i := range entries {
		entries[i].CurrentRank = entries[i].Ranks[numRounds-1]
		if numRounds >= 2 {
			entries[i].PreviousRank = entries[i].Ranks[numRounds-2]
			entries[i].RankDelta = entries[i].PreviousRank - entries[i].CurrentRank
		}
	}

	return &RoundProgressView{
		Round:      *targetRound,
		Rounds:     included,
		Entries:    entries,
		HasHistory: numRounds >= 2,
	}, nil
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

	var teamName, avatarURL string
	_ = s.db.QueryRow(`SELECT name, avatar_url FROM teams WHERE id = ?`, teamID).Scan(&teamName, &avatarURL)

	return ChatMessage{
		ID:        id,
		TeamID:    teamID,
		TeamName:  teamName,
		AvatarURL: avatarURL,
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
		SELECT id, team_id, team_name, avatar_url, text, created_at FROM (
			SELECT m.id, m.team_id, t.name AS team_name, t.avatar_url AS avatar_url, m.text, m.created_at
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
		if err := rows.Scan(&m.ID, &m.TeamID, &m.TeamName, &m.AvatarURL, &m.Text, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// --- Settings ---

func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return val, err
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

func (s *Store) GetAllSettings() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}
