package handler

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pubquiz/internal/db"
	"pubquiz/internal/grading"
	"pubquiz/internal/hub"
	"pubquiz/web/templates"
)

func (h *Handler) loadLiveData(viewedQID *int64, viewMode string) (templates.AdminLiveViewData, error) {
	state, err := h.store.GetQuizState()
	if err != nil {
		return templates.AdminLiveViewData{}, err
	}
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		return templates.AdminLiveViewData{}, err
	}

	if viewMode != "teams" {
		viewMode = "grouped"
	}

	var data templates.AdminLiveViewData
	data.State = state
	data.Rounds = rounds
	data.ViewMode = viewMode
	data.TypeSafeConfigured = h.effectiveTypeSafeConfig().APIKey != ""

	if state.ActiveQuestionID != nil {
		data.ActiveQ, _ = h.store.GetQuestionView(*state.ActiveQuestionID)
	}
	if state.ActiveRoundID != nil {
		data.ActiveRound, _ = h.store.GetRoundView(*state.ActiveRoundID)
	}
	if state.ProgressRoundID != nil {
		data.ProgressRound, _ = h.store.GetRoundView(*state.ProgressRoundID)
	}

	data.NextQ, _ = h.store.GetNextQuestion(state.ActiveQuestionID)

	if viewedQID != nil && *viewedQID > 0 {
		data.ViewedQ, _ = h.store.GetQuestionView(*viewedQID)
	} else if data.ActiveQ != nil {
		data.ViewedQ = data.ActiveQ
	}

	if data.ViewedQ != nil {
		data.Answers, err = h.store.GetAnswersForQuestion(data.ViewedQ.ID)
		if err != nil {
			return templates.AdminLiveViewData{}, err
		}
		data.Groups, data.Waiting = grading.GroupAnswers(data.Answers)
	}

	if data.ActiveQ != nil {
		data.SubmittedCount, data.TotalTeams, _ = h.store.CountSubmittedAnswers(data.ActiveQ.ID)
	} else {
		data.TotalTeams = h.teamCount()
	}

	data.Messages, _ = h.store.GetRecentMessages(50)
	return data, nil
}

func (h *Handler) adminLivePage(w http.ResponseWriter, r *http.Request) {
	var viewedID *int64
	if raw := r.URL.Query().Get("questionId"); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			viewedID = &id
		}
	}
	viewMode := r.URL.Query().Get("view")

	data, err := h.loadLiveData(viewedID, viewMode)
	if err != nil {
		http.Error(w, "failed to load live data", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminLivePage(data))
}

func (h *Handler) renderLiveContent(w http.ResponseWriter, r *http.Request, viewedID *int64) {
	data, err := h.loadLiveData(viewedID, r.URL.Query().Get("view"))
	if err != nil {
		http.Error(w, "failed to load live data", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminLiveContent(data))
}

func (h *Handler) renderAnswersSection(w http.ResponseWriter, r *http.Request, qID int64, viewMode string, aiNotice string) {
	if viewMode != "teams" {
		viewMode = "grouped"
	}
	viewedQ, err := h.store.GetQuestionView(qID)
	if err != nil || viewedQ == nil {
		render(w, r, http.StatusOK, templates.AdminAnswersSection(templates.AdminAnswersSectionData{ViewMode: viewMode}))
		return
	}
	answers, err := h.store.GetAnswersForQuestion(qID)
	if err != nil {
		http.Error(w, "failed to load answers", http.StatusInternalServerError)
		return
	}
	groups, waiting := grading.GroupAnswers(answers)
	render(w, r, http.StatusOK, templates.AdminAnswersSection(templates.AdminAnswersSectionData{
		ViewedQ:            viewedQ,
		Answers:            answers,
		Groups:             groups,
		Waiting:            waiting,
		ViewMode:           viewMode,
		TypeSafeConfigured: h.effectiveTypeSafeConfig().APIKey != "",
		AINotice:           aiNotice,
	}))
}

func (h *Handler) adminLiveAnswers(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.URL.Query().Get("questionId"), 10, 64)
	viewMode := r.URL.Query().Get("view")
	if err != nil || qID <= 0 {
		render(w, r, http.StatusOK, templates.AdminAnswersSection(templates.AdminAnswersSectionData{ViewMode: viewMode}))
		return
	}
	h.renderAnswersSection(w, r, qID, viewMode, "")
}

func (h *Handler) adminLiveCounter(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.URL.Query().Get("questionId"), 10, 64)
	if err != nil || qID <= 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	submitted, total, err := h.store.CountSubmittedAnswers(qID)
	if err != nil {
		http.Error(w, "failed to count answers", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminAnswerCounter(qID, submitted, total))
}

func (h *Handler) adminStartQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	if err := h.store.StartQuestion(id); err != nil {
		http.Error(w, "failed to start question", http.StatusInternalServerError)
		return
	}

	h.broadcastPlayStage(true)
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, &id)
}

func (h *Handler) adminCloseQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	if err := h.store.SetQuestionStatus(id, "closed"); err != nil {
		http.Error(w, "failed to close question", http.StatusInternalServerError)
		return
	}

	if q, err := h.store.GetQuestionView(id); err == nil && q != nil {
		h.broadcastPlayQuestionClosed(q)
	}
	h.broadcastDisplayQuestionClosed()
	h.renderLiveContent(w, r, &id)
}

func (h *Handler) adminShowRoundSlide(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	if err := h.store.SetActiveRound(id); err != nil {
		http.Error(w, "failed to show round slide", http.StatusInternalServerError)
		return
	}
	h.broadcastPlayStage(false)
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, nil)
}

func (h *Handler) adminShowRoundProgress(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	if err := h.store.SetProgressRound(id); err != nil {
		http.Error(w, "failed to show round progress", http.StatusInternalServerError)
		return
	}
	h.broadcastPlayStage(false)
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, nil)
}

func (h *Handler) adminClearScreen(w http.ResponseWriter, r *http.Request) {
	if err := h.store.ClearActiveQuestion(); err != nil {
		http.Error(w, "failed to clear screen", http.StatusInternalServerError)
		return
	}
	h.broadcastPlayStage(false)
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, nil)
}

func (h *Handler) adminResetQuiz(w http.ResponseWriter, r *http.Request) {
	if err := h.store.ResetQuizState(); err != nil {
		http.Error(w, "failed to reset quiz", http.StatusInternalServerError)
		return
	}
	h.broadcastPlayStage(true)
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, nil)
}

func (h *Handler) adminWipeData(w http.ResponseWriter, r *http.Request) {
	if err := h.store.WipeAnswersAndMessages(); err != nil {
		http.Error(w, "failed to wipe data", http.StatusInternalServerError)
		return
	}
	h.broadcastPlayStage(true)
	h.broadcastDisplayStage()
	h.hub.BroadcastByLocale(hub.TopicDisplay, "chat-control", func(loc string) string {
		return renderString(loc, templates.DisplayChatCleared())
	})
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "chat-updated", Data: "wiped"})
	h.renderLiveContent(w, r, nil)
}

func (h *Handler) adminLiveToggleScoreboard(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	if err := h.store.SetScoreboardVisible(!state.ScoreboardVisible); err != nil {
		http.Error(w, "failed to toggle scoreboard", http.StatusInternalServerError)
		return
	}
	h.broadcastDisplayStage()
	h.renderLiveContent(w, r, state.ActiveQuestionID)
}

func (h *Handler) adminGradeAnswer(w http.ResponseWriter, r *http.Request) {
	answerID, err := strconv.ParseInt(r.PathValue("answerId"), 10, 64)
	if err != nil || answerID <= 0 {
		http.Error(w, "invalid answer id", http.StatusBadRequest)
		return
	}
	grading := r.FormValue("grading")
	if grading != "correct" && grading != "wrong" && grading != "partial" {
		http.Error(w, "invalid grading", http.StatusBadRequest)
		return
	}
	pts, err := strconv.ParseFloat(r.FormValue("points"), 64)
	if err != nil || pts < 0 {
		http.Error(w, "invalid points", http.StatusBadRequest)
		return
	}

	qID, err := h.store.GradeAnswer(answerID, grading, pts)
	if err != nil {
		http.Error(w, "failed to grade answer", http.StatusInternalServerError)
		return
	}

	if state, err := h.store.GetQuizState(); err == nil && (state.ScoreboardVisible || state.ProgressRoundID != nil) {
		h.broadcastDisplayStage()
	}

	q, err := h.store.GetQuestion(qID)
	if err != nil || q == nil {
		http.NotFound(w, r)
		return
	}
	rows, err := h.store.GetAnswersForQuestion(qID)
	if err != nil {
		http.Error(w, "failed to reload answer", http.StatusInternalServerError)
		return
	}
	for _, row := range rows {
		if row.AnswerID != nil && *row.AnswerID == answerID {
			render(w, r, http.StatusOK, templates.AdminAnswerCard(*q, row))
			return
		}
	}
	http.NotFound(w, r)
}

func (h *Handler) adminGradeGroup(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.FormValue("questionId"), 10, 64)
	if err != nil || qID <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	gradingVal := r.FormValue("grading")
	if gradingVal != "correct" && gradingVal != "wrong" && gradingVal != "partial" {
		http.Error(w, "invalid grading", http.StatusBadRequest)
		return
	}
	pts, err := strconv.ParseFloat(r.FormValue("points"), 64)
	if err != nil || pts < 0 {
		http.Error(w, "invalid points", http.StatusBadRequest)
		return
	}

	rawIDs := strings.Split(r.FormValue("answerIds"), ",")
	var ids []int64
	for _, s := range rawIDs {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		http.Error(w, "no answer ids provided", http.StatusBadRequest)
		return
	}

	if _, err := h.store.GradeAnswers(ids, gradingVal, pts); err != nil {
		http.Error(w, "failed to grade group", http.StatusInternalServerError)
		return
	}

	if state, err := h.store.GetQuizState(); err == nil && (state.ScoreboardVisible || state.ProgressRoundID != nil) {
		h.broadcastDisplayStage()
	}

	viewMode := r.FormValue("view")
	h.renderAnswersSection(w, r, qID, viewMode, "")
}

func (h *Handler) adminAcceptAnswer(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || qID <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		http.Error(w, "answer text required", http.StatusBadRequest)
		return
	}
	if err := h.store.AddAcceptedAnswer(qID, text); err != nil {
		http.Error(w, "failed to add accepted answer", http.StatusInternalServerError)
		return
	}

	// Immediately auto-grade any answers for this question matching the updated accepted list.
	if q, err := h.store.GetQuestion(qID); err == nil && q != nil {
		rows, _ := h.store.GetAnswersForQuestion(qID)
		pts := q.MaxPoints
		for _, row := range rows {
			if row.AnswerID == nil {
				continue
			}
			if grading.MatchesAccepted(row.Text, q.CorrectAnswer, q.AcceptedAnswers) {
				_ = h.store.SetAnswerAI(*row.AnswerID, row.Text, "correct", 1.0, "exact", "correct", &pts)
			}
		}
	}
	if state, err := h.store.GetQuizState(); err == nil && (state.ScoreboardVisible || state.ProgressRoundID != nil) {
		h.broadcastDisplayStage()
	}

	h.renderAnswersSection(w, r, qID, r.FormValue("view"), "")
}

func (h *Handler) adminAICheckQuestion(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || qID <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	viewMode := r.FormValue("view")
	q, err := h.store.GetQuestion(qID)
	if err != nil || q == nil {
		http.NotFound(w, r)
		return
	}

	tsCfg := h.effectiveTypeSafeConfig()
	rows, err := h.store.GetAnswersForQuestion(qID)
	if err != nil {
		http.Error(w, "failed to load answers", http.StatusInternalServerError)
		return
	}

	// Evaluate unique normalized answers to minimize API token usage.
	cache := make(map[string]grading.TypeSafeResult)
	var firstErr string
	evaluated := 0

	for _, row := range rows {
		if row.AnswerID == nil || strings.TrimSpace(row.Text) == "" {
			continue
		}
		if grading.MatchesAccepted(row.Text, q.CorrectAnswer, q.AcceptedAnswers) {
			pts := q.MaxPoints
			_ = h.store.SetAnswerAI(*row.AnswerID, row.Text, "correct", 1.0, "exact", "correct", &pts)
			evaluated++
			continue
		}
		if tsCfg.APIKey == "" {
			continue
		}
		norm := grading.NormalizeAnswer(row.Text)
		res, ok := cache[norm]
		if !ok {
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			var evalErr error
			res, evalErr = h.typeSafe.EvaluateAnswer(ctx, tsCfg.APIKey, tsCfg.Model, q.Text, q.CorrectAnswer, q.AcceptedAnswers, row.Text)
			cancel()
			if evalErr != nil {
				if firstErr == "" {
					firstErr = evalErr.Error()
				}
				continue
			}
			cache[norm] = res
		}

		var autoGrade string
		var autoPts *float64
		if tsCfg.AutoApprove && res.Verdict == "correct" && res.Confidence >= tsCfg.Threshold {
			autoGrade = "correct"
			p := q.MaxPoints
			autoPts = &p
		}
		_ = h.store.SetAnswerAI(*row.AnswerID, row.Text, res.Verdict, res.Confidence, "typesafe", autoGrade, autoPts)
		evaluated++
	}

	if state, err := h.store.GetQuizState(); err == nil && (state.ScoreboardVisible || state.ProgressRoundID != nil) {
		h.broadcastDisplayStage()
	}

	notice := ""
	if firstErr != "" && evaluated == 0 {
		notice = "AI check failed: " + firstErr
	}
	h.renderAnswersSection(w, r, qID, viewMode, notice)
}

// evaluateSubmittedAnswer runs immediate local accepted-answer matching and,
// if no local match and TypeSafe AI is configured, schedules async AI evaluation.
func (h *Handler) evaluateSubmittedAnswer(q db.Question, answerID int64, submittedText string) {
	if strings.TrimSpace(submittedText) == "" {
		return
	}
	if q.CorrectAnswer == "" && len(q.AcceptedAnswers) == 0 {
		return
	}

	if grading.MatchesAccepted(submittedText, q.CorrectAnswer, q.AcceptedAnswers) {
		pts := q.MaxPoints
		if err := h.store.SetAnswerAI(answerID, submittedText, "correct", 1.0, "exact", "correct", &pts); err != nil {
			log.Printf("exact auto-grade failed: %v", err)
		}
		return
	}

	tsCfg := h.effectiveTypeSafeConfig()
	if tsCfg.APIKey == "" {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()

		res, err := h.typeSafe.EvaluateAnswer(ctx, tsCfg.APIKey, tsCfg.Model, q.Text, q.CorrectAnswer, q.AcceptedAnswers, submittedText)
		if err != nil {
			log.Printf("typesafe evaluation failed for answer %d: %v", answerID, err)
			return
		}

		var autoGrade string
		var autoPts *float64
		if tsCfg.AutoApprove && res.Verdict == "correct" && res.Confidence >= tsCfg.Threshold {
			autoGrade = "correct"
			p := q.MaxPoints
			autoPts = &p
		}
		if err := h.store.SetAnswerAI(answerID, submittedText, res.Verdict, res.Confidence, "typesafe", autoGrade, autoPts); err != nil {
			log.Printf("save typesafe result failed: %v", err)
			return
		}
		h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "answers-updated", Data: strconv.FormatInt(q.ID, 10)})
		if autoGrade != "" {
			if state, err := h.store.GetQuizState(); err == nil && (state.ScoreboardVisible || state.ProgressRoundID != nil) {
				h.broadcastDisplayStage()
			}
		}
	}()
}

// --- Admin Live Chat Moderation ---

func (h *Handler) adminLiveChat(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	messages, err := h.store.GetRecentMessages(50)
	if err != nil {
		http.Error(w, "failed to load messages", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminChatModerationCard(state.ChatVisible, messages))
}

func (h *Handler) adminToggleChatVisible(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	nextVisible := !state.ChatVisible
	if err := h.store.SetChatVisible(nextVisible); err != nil {
		http.Error(w, "failed to update chat visibility", http.StatusInternalServerError)
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "chat-control", func(loc string) string {
		return renderString(loc, templates.DisplayChatVisibility(nextVisible, true))
	})
	h.adminLiveChat(w, r)
}

func (h *Handler) adminDeleteChatMessage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid message id", http.StatusBadRequest)
		return
	}
	if err := h.store.DeleteMessage(id); err != nil {
		http.Error(w, "failed to delete message", http.StatusInternalServerError)
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "chat-control", func(loc string) string {
		return renderString(loc, templates.DisplayChatMessageDeleted(id))
	})
	h.adminLiveChat(w, r)
}

// --- Admin Scoreboard & Reveal ---

func (h *Handler) adminScoreboardPage(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	entries, err := h.store.GetScoreboard()
	if err != nil {
		http.Error(w, "failed to load scoreboard", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminScoreboardPage(state, entries, len(entries)))
}

func (h *Handler) adminScoreboardPartial(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	entries, err := h.store.GetScoreboard()
	if err != nil {
		http.Error(w, "failed to load scoreboard", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminScoreboardContent(state, entries))
}

func (h *Handler) adminScoreboardToggle(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	if err := h.store.SetScoreboardVisible(!state.ScoreboardVisible); err != nil {
		http.Error(w, "failed to toggle scoreboard", http.StatusInternalServerError)
		return
	}
	h.broadcastDisplayStage()
	h.adminScoreboardPartial(w, r)
}

func (h *Handler) adminRevealNext(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	entries, err := h.store.GetScoreboard()
	if err != nil {
		http.Error(w, "failed to load scoreboard", http.StatusInternalServerError)
		return
	}

	if state.ScoreboardRevealedCount < len(entries) {
		newCount := state.ScoreboardRevealedCount + 1
		if err := h.store.SetScoreboardRevealedCount(newCount); err != nil {
			http.Error(w, "failed to update reveal", http.StatusInternalServerError)
			return
		}
		revealIdx := len(entries) - newCount
		if state.ScoreboardVisible {
			h.broadcastDisplayScoreboardRows(entries, []int{revealIdx}, true)
		}
	}
	h.adminScoreboardPartial(w, r)
}

func (h *Handler) adminRevealAll(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	entries, err := h.store.GetScoreboard()
	if err != nil {
		http.Error(w, "failed to load scoreboard", http.StatusInternalServerError)
		return
	}

	prev := state.ScoreboardRevealedCount
	if err := h.store.SetScoreboardRevealedCount(len(entries)); err != nil {
		http.Error(w, "failed to update reveal", http.StatusInternalServerError)
		return
	}

	if state.ScoreboardVisible {
		var toReveal []int
		for i := range entries {
			displayIdx := len(entries) - 1 - i
			if displayIdx >= prev {
				toReveal = append(toReveal, i)
			}
		}
		h.broadcastDisplayScoreboardRows(entries, toReveal, true)
	}
	h.adminScoreboardPartial(w, r)
}

func (h *Handler) adminRevealReset(w http.ResponseWriter, r *http.Request) {
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	entries, err := h.store.GetScoreboard()
	if err != nil {
		http.Error(w, "failed to load scoreboard", http.StatusInternalServerError)
		return
	}

	if err := h.store.SetScoreboardRevealedCount(0); err != nil {
		http.Error(w, "failed to reset reveal", http.StatusInternalServerError)
		return
	}

	if state.ScoreboardVisible {
		indices := make([]int, len(entries))
		for i := range entries {
			indices[i] = i
		}
		h.broadcastDisplayScoreboardRows(entries, indices, false)
	}
	h.adminScoreboardPartial(w, r)
}
