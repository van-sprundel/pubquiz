package handler

import (
	"net/http"
	"strconv"

	"pubquiz/internal/hub"
	"pubquiz/web/templates"
)

func (h *Handler) loadLiveData(viewedQID *int64) (templates.AdminLiveViewData, error) {
	state, err := h.store.GetQuizState()
	if err != nil {
		return templates.AdminLiveViewData{}, err
	}
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		return templates.AdminLiveViewData{}, err
	}

	var data templates.AdminLiveViewData
	data.State = state
	data.Rounds = rounds

	if state.ActiveQuestionID != nil {
		data.ActiveQ, _ = h.store.GetQuestionView(*state.ActiveQuestionID)
	}
	if state.ActiveRoundID != nil {
		data.ActiveRound, _ = h.store.GetRoundView(*state.ActiveRoundID)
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

	data, err := h.loadLiveData(viewedID)
	if err != nil {
		http.Error(w, "failed to load live data", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminLivePage(data))
}

func (h *Handler) renderLiveContent(w http.ResponseWriter, r *http.Request, viewedID *int64) {
	data, err := h.loadLiveData(viewedID)
	if err != nil {
		http.Error(w, "failed to load live data", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminLiveContent(data))
}

func (h *Handler) adminLiveAnswers(w http.ResponseWriter, r *http.Request) {
	qID, err := strconv.ParseInt(r.URL.Query().Get("questionId"), 10, 64)
	if err != nil || qID <= 0 {
		render(w, r, http.StatusOK, templates.AdminAnswersSection(nil, nil))
		return
	}
	viewedQ, err := h.store.GetQuestionView(qID)
	if err != nil || viewedQ == nil {
		render(w, r, http.StatusOK, templates.AdminAnswersSection(nil, nil))
		return
	}
	answers, err := h.store.GetAnswersForQuestion(qID)
	if err != nil {
		http.Error(w, "failed to load answers", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminAnswersSection(viewedQ, answers))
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

	if state, err := h.store.GetQuizState(); err == nil && state.ScoreboardVisible {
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
