package handler

import (
	"net/http"
	"strings"

	"pubquiz/web/templates"
)

const themeSettingKey = "theme"

func normalizeTheme(v string) string {
	if v == "eindejaarsquiz" {
		return v
	}
	return templates.ThemeDefault
}

func (h *Handler) quizTheme() string {
	v, err := h.store.GetSetting(themeSettingKey)
	if err != nil {
		return templates.ThemeDefault
	}
	return normalizeTheme(strings.TrimSpace(v))
}

// themeMiddleware exposes the stored theme to every template, like i18n does for locale.
func (h *Handler) themeMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") || strings.HasPrefix(r.URL.Path, "/uploads/") {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r.WithContext(templates.WithTheme(r.Context(), h.quizTheme())))
	})
}

// adminSaveThemeSettings redirects instead of swapping HTML so the new
// data-theme lands on <html> on a fresh page render.
func (h *Handler) adminSaveThemeSettings(w http.ResponseWriter, r *http.Request) {
	_ = h.store.SetSetting(themeSettingKey, normalizeTheme(strings.TrimSpace(r.FormValue("theme"))))
	http.Redirect(w, r, "/admin/settings", http.StatusSeeOther)
}
