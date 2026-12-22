package handler

import (
	"net/http"

	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web/templates"
)

func (h *Handler) adminLoginPage(w http.ResponseWriter, r *http.Request) {
	if h.auth.IsAdmin(r) {
		http.Redirect(w, r, "/admin/teams", http.StatusSeeOther)
		return
	}
	render(w, r, http.StatusOK, templates.AdminLoginPage(""))
}

func (h *Handler) adminLoginPost(w http.ResponseWriter, r *http.Request) {
	password := r.FormValue("password")
	if !h.auth.ValidateAdminPassword(password) {
		render(w, r, http.StatusUnauthorized, templates.AdminLoginPage(i18n.T(r.Context(), "admin.login.invalidPassword")))
		return
	}
	h.auth.SetAdminCookie(w)
	http.Redirect(w, r, "/admin/teams", http.StatusSeeOther)
}

func (h *Handler) adminLogout(w http.ResponseWriter, r *http.Request) {
	h.auth.ClearAdminCookie(w)
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

func (h *Handler) adminEvents(w http.ResponseWriter, r *http.Request) {
	client, _ := h.hub.Subscribe(hub.TopicAdmin, 0, i18n.Locale(r.Context()))
	defer h.hub.Unsubscribe(client)
	hub.ServeSSE(w, r, client)
}

func (h *Handler) teamCount() int {
	teams, err := h.store.GetTeams()
	if err != nil {
		return 0
	}
	return len(teams)
}
