package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"pubquiz/internal/db"
)

const (
	AdminCookieName = "pubquiz_admin"
	TeamCookieName  = "pubquiz_team"
	adminSessionTTL = 24 * time.Hour
	teamSessionTTL  = 7 * 24 * time.Hour
)

type ctxKey string

const teamCtxKey ctxKey = "team"

type adminPayload struct {
	Role string `json:"r"`
	Exp  int64  `json:"e"`
}

type teamPayload struct {
	TeamID int64  `json:"id"`
	Code   string `json:"c"`
	Exp    int64  `json:"e"`
}

type Manager struct {
	secret        []byte
	adminPassword string
	store         *db.Store
}

func New(secret []byte, adminPassword string, store *db.Store) *Manager {
	return &Manager{
		secret:        secret,
		adminPassword: adminPassword,
		store:         store,
	}
}

func (m *Manager) ValidateAdminPassword(password string) bool {
	if password == "" || m.adminPassword == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(password), []byte(m.adminPassword)) == 1
}

func (m *Manager) SetAdminCookie(w http.ResponseWriter) {
	token := m.sign(adminPayload{
		Role: "admin",
		Exp:  time.Now().Add(adminSessionTTL).Unix(),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     AdminCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(adminSessionTTL.Seconds()),
	})
}

func (m *Manager) ClearAdminCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     AdminCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (m *Manager) IsAdmin(r *http.Request) bool {
	c, err := r.Cookie(AdminCookieName)
	if err != nil {
		return false
	}
	var p adminPayload
	if !m.verify(c.Value, &p) {
		return false
	}
	return p.Role == "admin" && time.Now().Unix() < p.Exp
}

func (m *Manager) SetTeamCookie(w http.ResponseWriter, team db.Team) {
	token := m.sign(teamPayload{
		TeamID: team.ID,
		Code:   team.Code,
		Exp:    time.Now().Add(teamSessionTTL).Unix(),
	})
	http.SetCookie(w, &http.Cookie{
		Name:     TeamCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(teamSessionTTL.Seconds()),
	})
}

func (m *Manager) ClearTeamCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     TeamCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (m *Manager) CurrentTeam(r *http.Request) *db.Team {
	c, err := r.Cookie(TeamCookieName)
	if err != nil {
		return nil
	}
	var p teamPayload
	if !m.verify(c.Value, &p) {
		return nil
	}
	if time.Now().Unix() >= p.Exp {
		return nil
	}
	team, err := m.store.GetTeamByCode(p.Code)
	if err != nil || team == nil || team.ID != p.TeamID {
		return nil
	}
	return team
}

func (m *Manager) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !m.IsAdmin(r) {
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/admin/login")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
			return
		}
		next(w, r)
	}
}

func (m *Manager) RequireTeam(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		team := m.CurrentTeam(r)
		if team == nil {
			m.ClearTeamCookie(w)
			if r.Header.Get("HX-Request") == "true" {
				w.Header().Set("HX-Redirect", "/")
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		ctx := context.WithValue(r.Context(), teamCtxKey, team)
		next(w, r.WithContext(ctx))
	}
}

func TeamFromContext(ctx context.Context) *db.Team {
	t, _ := ctx.Value(teamCtxKey).(*db.Team)
	return t
}

func (m *Manager) sign(v any) string {
	raw, _ := json.Marshal(v)
	enc := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(enc))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return enc + "." + sig
}

func (m *Manager) verify(token string, dst any) bool {
	enc, sig, ok := strings.Cut(token, ".")
	if !ok || enc == "" || sig == "" {
		return false
	}
	mac := hmac.New(sha256.New, m.secret)
	mac.Write([]byte(enc))
	expected := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(enc)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}
