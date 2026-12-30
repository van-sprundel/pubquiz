package handler

import (
	"bytes"
	"context"
	"io/fs"
	"log"
	"net/http"
	"sync"

	"github.com/a-h/templ"

	"pubquiz/internal/auth"
	"pubquiz/internal/db"
	"pubquiz/internal/grading"
	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web"
)

type Options struct {
	APIToken       string
	TypeSafeAPIKey string
	TypeSafeModel  string
	TypeSafeURL    string
}

type Handler struct {
	store     *db.Store
	auth      *auth.Manager
	hub       *hub.Hub
	uploadDir string
	opts      Options
	typeSafe  *grading.TypeSafeClient

	scoreboardMu sync.Mutex
}

func New(store *db.Store, authMgr *auth.Manager, h *hub.Hub, uploadDir string) *Handler {
	return NewWithOptions(store, authMgr, h, uploadDir, Options{})
}

func NewWithOptions(store *db.Store, authMgr *auth.Manager, h *hub.Hub, uploadDir string, opts Options) *Handler {
	return &Handler{
		store:     store,
		auth:      authMgr,
		hub:       h,
		uploadDir: uploadDir,
		opts:      opts,
		typeSafe:  grading.NewTypeSafeClient(opts.TypeSafeURL),
	}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()

	// Embedded static files (immutable when cache-busted via ?v=<hash>, no-cache otherwise)
	staticSub, err := fs.Sub(web.StaticFS, "static")
	if err != nil {
		log.Fatalf("static fs: %v", err)
	}
	staticServer := http.StripPrefix("/static/", http.FileServer(http.FS(staticSub)))
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("v") != "" {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		staticServer.ServeHTTP(w, r)
	}))

	// Uploaded media files (with Range/streaming support)
	mux.HandleFunc("GET /uploads/{filename}", h.serveUpload)

	// Public / Home / Locale
	mux.HandleFunc("GET /{$}", h.homePage)
	mux.HandleFunc("POST /join", h.joinTeam)
	mux.HandleFunc("POST /teams/create", h.createTeamPublic)
	mux.HandleFunc("POST /lang", h.setLanguage)
	mux.HandleFunc("POST /leave", h.leaveQuiz)

	// Player routes
	mux.HandleFunc("GET /play", h.auth.RequireTeam(h.playPage))
	mux.HandleFunc("GET /play/sync", h.auth.RequireTeam(h.playSync))
	mux.HandleFunc("GET /events/play", h.auth.RequireTeam(h.playEvents))
	mux.HandleFunc("POST /play/answer", h.auth.RequireTeam(h.submitAnswer))
	mux.HandleFunc("GET /play/team-header", h.auth.RequireTeam(h.playTeamHeader))
	mux.HandleFunc("POST /play/team-name", h.auth.RequireTeam(h.updateTeamName))
	mux.HandleFunc("POST /play/avatar", h.auth.RequireTeam(h.uploadTeamAvatar))
	mux.HandleFunc("DELETE /play/avatar", h.auth.RequireTeam(h.deleteTeamAvatar))
	mux.HandleFunc("POST /play/chat", h.auth.RequireTeam(h.sendChatMessage))
	mux.HandleFunc("POST /play/reaction", h.auth.RequireTeam(h.sendReaction))

	// Display routes (admin session cookie)
	mux.HandleFunc("GET /scoreboard", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/display", http.StatusFound)
	})
	mux.HandleFunc("GET /display", h.auth.RequireAdmin(h.displayPage))
	mux.HandleFunc("GET /events/display", h.auth.RequireAdmin(h.displayEvents))

	// Admin auth
	mux.HandleFunc("GET /admin/login", h.adminLoginPage)
	mux.HandleFunc("POST /admin/login", h.adminLoginPost)
	mux.HandleFunc("POST /admin/logout", h.adminLogout)
	mux.HandleFunc("GET /admin", h.auth.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/live", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /admin/", h.auth.RequireAdmin(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/live", http.StatusSeeOther)
	}))
	mux.HandleFunc("GET /events/admin", h.auth.RequireAdmin(h.adminEvents))

	// Admin teams
	mux.HandleFunc("GET /admin/teams", h.auth.RequireAdmin(h.adminTeamsPage))
	mux.HandleFunc("GET /admin/teams/partial", h.auth.RequireAdmin(h.adminTeamsPartial))
	mux.HandleFunc("POST /admin/teams", h.auth.RequireAdmin(h.adminCreateTeam))
	mux.HandleFunc("DELETE /admin/teams/{id}", h.auth.RequireAdmin(h.adminDeleteTeam))

	// Admin rounds, questions & JSON backup/import
	mux.HandleFunc("GET /admin/rounds", h.auth.RequireAdmin(h.adminRoundsPage))
	mux.HandleFunc("GET /admin/rounds/export", h.auth.RequireAdmin(h.adminExportRounds))
	mux.HandleFunc("POST /admin/rounds/import", h.auth.RequireAdmin(h.adminImportRounds))
	mux.HandleFunc("POST /admin/rounds", h.auth.RequireAdmin(h.adminCreateRound))
	mux.HandleFunc("GET /admin/rounds/{id}/header", h.auth.RequireAdmin(h.adminRoundHeader))
	mux.HandleFunc("PUT /admin/rounds/{id}", h.auth.RequireAdmin(h.adminUpdateRound))
	mux.HandleFunc("DELETE /admin/rounds/{id}", h.auth.RequireAdmin(h.adminDeleteRound))
	mux.HandleFunc("POST /admin/rounds/{id}/reorder", h.auth.RequireAdmin(h.adminReorderQuestions))

	mux.HandleFunc("POST /admin/questions", h.auth.RequireAdmin(h.adminCreateQuestion))
	mux.HandleFunc("GET /admin/questions/{id}/edit", h.auth.RequireAdmin(h.adminEditQuestionModal))
	mux.HandleFunc("PUT /admin/questions/{id}", h.auth.RequireAdmin(h.adminUpdateQuestion))
	mux.HandleFunc("DELETE /admin/questions/{id}", h.auth.RequireAdmin(h.adminDeleteQuestion))
	mux.HandleFunc("POST /admin/upload", h.auth.RequireAdmin(h.adminUploadMedia))
	mux.HandleFunc("POST /admin/upload/clear", h.auth.RequireAdmin(h.adminClearMedia))

	// Admin live controls & chat moderation
	mux.HandleFunc("GET /admin/live", h.auth.RequireAdmin(h.adminLivePage))
	mux.HandleFunc("GET /admin/live/stage", h.auth.RequireAdmin(h.adminLiveStage))
	mux.HandleFunc("GET /admin/live/answers", h.auth.RequireAdmin(h.adminLiveAnswers))
	mux.HandleFunc("GET /admin/live/counter", h.auth.RequireAdmin(h.adminLiveCounter))
	mux.HandleFunc("POST /admin/live/start/{id}", h.auth.RequireAdmin(h.adminStartQuestion))
	mux.HandleFunc("POST /admin/live/close/{id}", h.auth.RequireAdmin(h.adminCloseQuestion))
	mux.HandleFunc("POST /admin/live/round/{id}", h.auth.RequireAdmin(h.adminShowRoundSlide))
	mux.HandleFunc("POST /admin/live/progress/{id}", h.auth.RequireAdmin(h.adminShowRoundProgress))
	mux.HandleFunc("POST /admin/live/clear", h.auth.RequireAdmin(h.adminClearScreen))
	mux.HandleFunc("POST /admin/live/reset", h.auth.RequireAdmin(h.adminResetQuiz))
	mux.HandleFunc("POST /admin/live/wipe", h.auth.RequireAdmin(h.adminWipeData))
	mux.HandleFunc("POST /admin/live/scoreboard/toggle", h.auth.RequireAdmin(h.adminLiveToggleScoreboard))
	mux.HandleFunc("POST /admin/live/grade/{answerId}", h.auth.RequireAdmin(h.adminGradeAnswer))
	mux.HandleFunc("POST /admin/live/grade-group", h.auth.RequireAdmin(h.adminGradeGroup))
	mux.HandleFunc("POST /admin/live/ai-check/{id}", h.auth.RequireAdmin(h.adminAICheckQuestion))
	mux.HandleFunc("POST /admin/live/accept-answer/{id}", h.auth.RequireAdmin(h.adminAcceptAnswer))
	mux.HandleFunc("POST /admin/live/clear-answers/{id}", h.auth.RequireAdmin(h.adminClearQuestionAnswers))

	mux.HandleFunc("GET /admin/live/chat", h.auth.RequireAdmin(h.adminLiveChat))
	mux.HandleFunc("DELETE /admin/live/chat/{id}", h.auth.RequireAdmin(h.adminDeleteChatMessage))

	// Admin scoreboard & reveal
	mux.HandleFunc("GET /admin/scoreboard", h.auth.RequireAdmin(h.adminScoreboardPage))
	mux.HandleFunc("GET /admin/scoreboard/partial", h.auth.RequireAdmin(h.adminScoreboardPartial))
	mux.HandleFunc("POST /admin/scoreboard/toggle", h.auth.RequireAdmin(h.adminScoreboardToggle))
	mux.HandleFunc("POST /admin/scoreboard/reveal/next", h.auth.RequireAdmin(h.adminRevealNext))
	mux.HandleFunc("POST /admin/scoreboard/reveal/all", h.auth.RequireAdmin(h.adminRevealAll))
	mux.HandleFunc("POST /admin/scoreboard/reveal/reset", h.auth.RequireAdmin(h.adminRevealReset))

	// Admin settings (Quiz settings, TypeSafe AI & REST API token)
	mux.HandleFunc("GET /admin/settings", h.auth.RequireAdmin(h.adminSettingsPage))
	mux.HandleFunc("POST /admin/settings/quiz", h.auth.RequireAdmin(h.adminSaveQuizSettings))
	mux.HandleFunc("POST /admin/settings/theme", h.auth.RequireAdmin(h.adminSaveThemeSettings))
	mux.HandleFunc("POST /admin/settings/typesafe", h.auth.RequireAdmin(h.adminSaveTypeSafeSettings))
	mux.HandleFunc("POST /admin/settings/typesafe/test", h.auth.RequireAdmin(h.adminTestTypeSafe))
	mux.HandleFunc("POST /admin/settings/api-token/generate", h.auth.RequireAdmin(h.adminGenerateAPIToken))
	mux.HandleFunc("POST /admin/settings/api-token/revoke", h.auth.RequireAdmin(h.adminRevokeAPIToken))

	// Token-authenticated REST API for external tools / Claude
	mux.HandleFunc("GET /api/v1/rounds", h.requireAPIToken(h.apiListRounds))
	mux.HandleFunc("POST /api/v1/rounds", h.requireAPIToken(h.apiCreateRound))
	mux.HandleFunc("PUT /api/v1/rounds/{id}", h.requireAPIToken(h.apiUpdateRound))
	mux.HandleFunc("DELETE /api/v1/rounds/{id}", h.requireAPIToken(h.apiDeleteRound))
	mux.HandleFunc("POST /api/v1/rounds/{id}/questions", h.requireAPIToken(h.apiCreateQuestions))
	mux.HandleFunc("PUT /api/v1/questions/{id}", h.requireAPIToken(h.apiUpdateQuestion))
	mux.HandleFunc("DELETE /api/v1/questions/{id}", h.requireAPIToken(h.apiDeleteQuestion))
	mux.HandleFunc("POST /api/v1/import", h.requireAPIToken(h.apiImportQuiz))
	mux.HandleFunc("GET /api/v1/export", h.requireAPIToken(h.apiExportQuiz))
	mux.HandleFunc("POST /api/v1/upload", h.requireAPIToken(h.apiUploadMedia))

	return h.themeMiddleware(i18n.Middleware(mux))
}

func render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		log.Printf("render error: %v", err)
	}
}

func renderString(locale string, c templ.Component) string {
	var buf bytes.Buffer
	ctx := i18n.WithLocale(context.Background(), locale)
	if err := c.Render(ctx, &buf); err != nil {
		log.Printf("renderString error: %v", err)
		return ""
	}
	return buf.String()
}
