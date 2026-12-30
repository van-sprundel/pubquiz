package handler

import (
	"net/http"

	"pubquiz/internal/db"
	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web/templates"
)

func (h *Handler) displayPage(w http.ResponseWriter, r *http.Request) {
	state, activeQ, activeRound, roundProgress, scoreboard, finished, err := h.loadDisplayState()
	if err != nil {
		http.Error(w, "failed to load display state", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.DisplayPage(state, activeQ, activeRound, roundProgress, scoreboard, finished))
}

func (h *Handler) displayEvents(w http.ResponseWriter, r *http.Request) {
	client, _ := h.hub.Subscribe(hub.TopicDisplay, 0, i18n.Locale(r.Context()))
	defer h.hub.Unsubscribe(client)
	hub.ServeSSE(w, r, client)
}

func (h *Handler) loadDisplayState() (db.QuizState, *db.ActiveQuestionView, *db.RoundView, *db.RoundProgressView, []db.ScoreboardEntry, bool, error) {
	state, err := h.store.GetQuizState()
	if err != nil {
		return db.QuizState{}, nil, nil, nil, nil, false, err
	}
	var activeQ *db.ActiveQuestionView
	if state.ActiveQuestionID != nil {
		activeQ, err = h.store.GetQuestionView(*state.ActiveQuestionID)
		if err != nil {
			return db.QuizState{}, nil, nil, nil, nil, false, err
		}
	}
	var activeRound *db.RoundView
	if state.ActiveRoundID != nil {
		activeRound, err = h.store.GetRoundView(*state.ActiveRoundID)
		if err != nil {
			return db.QuizState{}, nil, nil, nil, nil, false, err
		}
	}
	var roundProgress *db.RoundProgressView
	if state.ProgressRoundID != nil && !state.ScoreboardVisible {
		roundProgress, err = h.store.GetRoundProgress(*state.ProgressRoundID)
		if err != nil {
			return db.QuizState{}, nil, nil, nil, nil, false, err
		}
	}
	var scoreboard []db.ScoreboardEntry
	if state.ScoreboardVisible {
		scoreboard, err = h.store.GetScoreboard()
		if err != nil {
			return db.QuizState{}, nil, nil, nil, nil, false, err
		}
	}
	finished, _ := h.store.AllQuestionsClosed()
	return state, activeQ, activeRound, roundProgress, scoreboard, finished, nil
}

func (h *Handler) broadcastDisplayStage() {
	state, activeQ, activeRound, roundProgress, scoreboard, finished, err := h.loadDisplayState()
	if err != nil {
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "display-stage", func(loc string) string {
		return renderString(loc, templates.DisplayMain(state, activeQ, activeRound, roundProgress, scoreboard, finished))
	})
}

func (h *Handler) broadcastDisplayQuestionClosed() {
	h.hub.BroadcastByLocale(hub.TopicDisplay, "question-status", func(loc string) string {
		return renderString(loc, templates.DisplayQuestionStatus(true, true))
	})
}

func (h *Handler) broadcastDisplayScoreboardRows(entries []db.ScoreboardEntry, indices []int, revealed bool) {
	if len(indices) == 0 {
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "scoreboard-reveal", func(loc string) string {
		return renderString(loc, templates.DisplayScoreboardRevealRows(entries, indices, revealed))
	})
}

func (h *Handler) broadcastDisplayScoreboardHero(entries []db.ScoreboardEntry, index int) {
	if index < 0 || index >= len(entries) {
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "scoreboard-hero", func(loc string) string {
		return renderString(loc, templates.DisplayScoreboardHero(index, len(entries), entries[index]))
	})
}
