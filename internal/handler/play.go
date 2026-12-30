package handler

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"pubquiz/internal/auth"
	"pubquiz/internal/db"
	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web/templates"
)

func (h *Handler) playPage(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, activeQ, activeRound, myAnswer, err := h.loadPlayState(team.ID)
	if err != nil {
		http.Error(w, "failed to load quiz state", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.PlayPage(*team, state, activeQ, activeRound, myAnswer))
}

// playSync is called on mobile visibilitychange resume; it only returns new
// HTML if the active question, active round, or locked state diverged from DOM.
func (h *Handler) playSync(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, activeQ, activeRound, myAnswer, err := h.loadPlayState(team.ID)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	clientQID := r.URL.Query().Get("qid")
	clientRID := r.URL.Query().Get("rid")
	clientLocked := r.URL.Query().Get("locked") == "true"

	serverQID := ""
	serverLocked := false
	if activeQ != nil {
		serverQID = strconv.FormatInt(activeQ.ID, 10)
		serverLocked = activeQ.Status == "closed"
	}
	serverRID := ""
	if activeRound != nil {
		serverRID = strconv.FormatInt(activeRound.ID, 10)
	}

	if clientQID == serverQID && clientRID == serverRID && clientLocked == serverLocked {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	render(w, r, http.StatusOK, templates.PlayStagePayload(*team, state, activeQ, activeRound, myAnswer, true))
}

func (h *Handler) playEvents(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	locale := i18n.Locale(r.Context())

	client, becameOnline := h.hub.Subscribe(hub.TopicPlay, team.ID, locale)
	if becameOnline {
		h.broadcastTeamPresence(team.ID, true)
	}
	defer func() {
		if h.hub.Unsubscribe(client) {
			h.broadcastTeamPresence(team.ID, false)
		}
	}()

	hub.ServeSSE(w, r, client)
}

func (h *Handler) submitAnswer(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	qID, err := strconv.ParseInt(r.FormValue("questionId"), 10, 64)
	if err != nil || qID <= 0 {
		http.Error(w, "invalid question", http.StatusBadRequest)
		return
	}

	state, err := h.store.GetQuizState()
	if err != nil || state.ActiveQuestionID == nil || *state.ActiveQuestionID != qID {
		http.Error(w, "question is not active", http.StatusConflict)
		return
	}

	q, err := h.store.GetQuestionView(qID)
	if err != nil || q == nil {
		http.Error(w, "question not found", http.StatusNotFound)
		return
	}
	if q.Status == "closed" {
		myAns, _ := h.store.GetTeamAnswer(qID, team.ID)
		render(w, r, http.StatusOK, templates.PlayAnswerPanel(*team, q, myAns, "", false))
		return
	}

	text := r.FormValue("text")
	if err := h.store.UpsertAnswer(qID, team.ID, text); err != nil {
		http.Error(w, "failed to save answer", http.StatusInternalServerError)
		return
	}

	myAns, _ := h.store.GetTeamAnswer(qID, team.ID)
	if myAns != nil {
		h.evaluateSubmittedAnswer(q.Question, myAns.ID, text)
	}

	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "answers-updated", Data: strconv.FormatInt(qID, 10)})

	savedAt := time.Now().Format("15:04:05")
	render(w, r, http.StatusOK, templates.PlayAnswerPanel(*team, q, myAns, savedAt, false))
}

func (h *Handler) playTeamHeader(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	editing := r.URL.Query().Get("edit") == "1" && !state.QuizStarted
	render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, state.QuizStarted, editing, "", false))
}

func (h *Handler) updateTeamName(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}
	if state.QuizStarted {
		render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, true, false, i18n.T(r.Context(), "play.teamName.locked"), false))
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || len([]rune(name)) > 50 {
		render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, false, true, i18n.T(r.Context(), "play.teamName.invalid"), false))
		return
	}

	if err := h.store.UpdateTeam(team.ID, name); err != nil {
		http.Error(w, "failed to update team name", http.StatusInternalServerError)
		return
	}

	team.Name = name
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "teams-changed", Data: "renamed"})
	render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, false, false, "", false))
}

const maxAvatarBytes = 10 << 20 // 10 MB

func (h *Handler) uploadTeamAvatar(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes)
	if err := r.ParseMultipartForm(maxAvatarBytes); err != nil {
		http.Error(w, "image too large (max 10MB)", http.StatusBadRequest)
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "no image provided", http.StatusBadRequest)
		return
	}
	defer file.Close()

	urlPath, _, errMsg := h.saveUploadedFile(file, header, true)
	if errMsg != "" {
		http.Error(w, errMsg, http.StatusBadRequest)
		return
	}

	oldAvatar := team.AvatarURL
	if err := h.store.UpdateTeamAvatar(team.ID, urlPath); err != nil {
		http.Error(w, "failed to save team photo", http.StatusInternalServerError)
		return
	}
	if oldAvatar != "" && oldAvatar != urlPath {
		h.cleanupOrphanAvatar(oldAvatar)
	}

	team.AvatarURL = urlPath
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "teams-changed", Data: "avatar"})
	if state.ScoreboardVisible || state.ProgressRoundID != nil {
		h.broadcastDisplayStage()
	}

	render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, state.QuizStarted, false, "", false))
}

func (h *Handler) deleteTeamAvatar(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	state, err := h.store.GetQuizState()
	if err != nil {
		http.Error(w, "failed to load state", http.StatusInternalServerError)
		return
	}

	oldAvatar := team.AvatarURL
	if err := h.store.UpdateTeamAvatar(team.ID, ""); err != nil {
		http.Error(w, "failed to clear team photo", http.StatusInternalServerError)
		return
	}
	if oldAvatar != "" {
		h.cleanupOrphanAvatar(oldAvatar)
	}

	team.AvatarURL = ""
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "teams-changed", Data: "avatar"})
	if state.ScoreboardVisible || state.ProgressRoundID != nil {
		h.broadcastDisplayStage()
	}

	render(w, r, http.StatusOK, templates.PlayTeamHeader(*team, state.QuizStarted, false, "", false))
}

func (h *Handler) sendChatMessage(w http.ResponseWriter, r *http.Request) {
	team := auth.TeamFromContext(r.Context())
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" || len([]rune(text)) > 500 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	msg, err := h.store.CreateMessage(team.ID, text)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "chat-updated", Data: strconv.FormatInt(msg.ID, 10)})

	h.hub.BroadcastByLocale(hub.TopicDisplay, "chat-message", func(loc string) string {
		return renderString(loc, templates.DisplayChatToast(msg))
	})
	w.WriteHeader(http.StatusNoContent)
}

var allowedReactionEmojis = map[string]bool{
	"👍": true,
	"❤️": true,
	"😂": true,
	"🔥": true,
	"🎉": true,
	"😮": true,
}

func (h *Handler) sendReaction(w http.ResponseWriter, r *http.Request) {
	emoji := strings.TrimSpace(r.FormValue("emoji"))
	if !allowedReactionEmojis[emoji] {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	h.hub.BroadcastByLocale(hub.TopicDisplay, "display-reaction", func(loc string) string {
		return renderString(loc, templates.DisplayReaction(emoji))
	})
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) loadPlayState(teamID int64) (db.QuizState, *db.ActiveQuestionView, *db.RoundView, *db.Answer, error) {
	state, err := h.store.GetQuizState()
	if err != nil {
		return db.QuizState{}, nil, nil, nil, err
	}
	var activeRound *db.RoundView
	if state.ActiveRoundID != nil {
		activeRound, _ = h.store.GetRoundView(*state.ActiveRoundID)
	}
	if state.ActiveQuestionID == nil {
		return state, nil, activeRound, nil, nil
	}
	activeQ, err := h.store.GetQuestionView(*state.ActiveQuestionID)
	if err != nil || activeQ == nil {
		return state, nil, activeRound, nil, err
	}
	myAns, err := h.store.GetTeamAnswer(activeQ.ID, teamID)
	if err != nil {
		return state, activeQ, activeRound, nil, err
	}
	return state, activeQ, activeRound, myAns, nil
}

func (h *Handler) broadcastTeamPresence(teamID int64, online bool) {
	h.hub.BroadcastByLocale(hub.TopicAdmin, "team-presence", func(loc string) string {
		return renderString(loc, templates.TeamStatusDot(teamID, online, true))
	})
}

func (h *Handler) broadcastPlayStage(includeTeamHeaderOOB bool) {
	state, err := h.store.GetQuizState()
	if err != nil {
		return
	}
	var activeQ *db.ActiveQuestionView
	if state.ActiveQuestionID != nil {
		activeQ, _ = h.store.GetQuestionView(*state.ActiveQuestionID)
	}
	var activeRound *db.RoundView
	if state.ActiveRoundID != nil {
		activeRound, _ = h.store.GetRoundView(*state.ActiveRoundID)
	}

	h.hub.BroadcastPerClient(hub.TopicPlay, "stage-changed", func(c *hub.Client) string {
		team, err := h.store.GetTeamByID(c.TeamID)
		if err != nil || team == nil {
			return ""
		}
		var myAns *db.Answer
		if activeQ != nil {
			myAns, _ = h.store.GetTeamAnswer(activeQ.ID, team.ID)
		}
		return renderString(c.Locale, templates.PlayStagePayload(*team, state, activeQ, activeRound, myAns, includeTeamHeaderOOB))
	})
}

func (h *Handler) broadcastPlayQuestionClosed(q *db.ActiveQuestionView) {
	h.hub.BroadcastPerClient(hub.TopicPlay, "question-closed", func(c *hub.Client) string {
		team, err := h.store.GetTeamByID(c.TeamID)
		if err != nil || team == nil {
			return ""
		}
		myAns, _ := h.store.GetTeamAnswer(q.ID, team.ID)
		return renderString(c.Locale, templates.PlayQuestionClosedBundle(*team, q, myAns))
	})
}
