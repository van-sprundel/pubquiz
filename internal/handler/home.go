package handler

import (
	"net/http"
	"strings"

	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web/templates"
)

func (h *Handler) homePage(w http.ResponseWriter, r *http.Request) {
	if h.auth.CurrentTeam(r) != nil {
		http.Redirect(w, r, "/play", http.StatusSeeOther)
		return
	}
	mode := r.URL.Query().Get("mode")
	if mode != "create" {
		mode = "join"
	}
	render(w, r, http.StatusOK, templates.HomePage(mode, "", "", ""))
}

func (h *Handler) joinTeam(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.FormValue("code"))
	if len(code) != 4 || !isDigits(code) {
		render(w, r, http.StatusBadRequest, templates.HomePage("join", i18n.T(r.Context(), "home.invalidCode"), code, ""))
		return
	}

	team, err := h.store.GetTeamByCode(code)
	if err != nil || team == nil {
		render(w, r, http.StatusNotFound, templates.HomePage("join", i18n.T(r.Context(), "home.invalidCode"), code, ""))
		return
	}

	h.auth.SetTeamCookie(w, *team)
	http.Redirect(w, r, "/play", http.StatusSeeOther)
}

func (h *Handler) createTeamPublic(w http.ResponseWriter, r *http.Request) {
	isMultipart := strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data")
	if isMultipart {
		r.Body = http.MaxBytesReader(w, r.Body, maxAvatarBytes)
		_ = r.ParseMultipartForm(maxAvatarBytes)
	}

	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || len([]rune(name)) > 50 {
		render(w, r, http.StatusBadRequest, templates.HomePage("create", i18n.T(r.Context(), "home.teamNameRequired"), "", name))
		return
	}

	state, err := h.store.GetQuizState()
	if err != nil {
		render(w, r, http.StatusInternalServerError, templates.HomePage("create", i18n.T(r.Context(), "home.createFailed"), "", name))
		return
	}
	if state.QuizStarted && !h.allowLateJoin() {
		render(w, r, http.StatusForbidden, templates.HomePage("create", i18n.T(r.Context(), "home.quizStarted"), "", name))
		return
	}

	team, err := h.store.CreateTeam(name)
	if err != nil {
		render(w, r, http.StatusInternalServerError, templates.HomePage("create", i18n.T(r.Context(), "home.createFailed"), "", name))
		return
	}

	if isMultipart {
		if file, header, err := r.FormFile("avatar"); err == nil {
			defer file.Close()
			if urlPath, _, errMsg := h.saveUploadedFile(file, header, true); errMsg == "" && urlPath != "" {
				if err := h.store.UpdateTeamAvatar(team.ID, urlPath); err == nil {
					team.AvatarURL = urlPath
				}
			}
		}
	}

	h.auth.SetTeamCookie(w, team)
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "teams-changed", Data: "created"})
	if state.ScoreboardVisible || state.ProgressRoundID != nil {
		h.broadcastDisplayStage()
	}
	http.Redirect(w, r, "/play", http.StatusSeeOther)
}

func (h *Handler) setLanguage(w http.ResponseWriter, r *http.Request) {
	lang := r.FormValue("lang")
	i18n.SetLocaleCookie(w, lang)

	target := r.Referer()
	if target == "" {
		target = "/"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (h *Handler) leaveQuiz(w http.ResponseWriter, r *http.Request) {
	h.auth.ClearTeamCookie(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) > 0
}
