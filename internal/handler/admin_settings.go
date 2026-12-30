package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pubquiz/web/templates"
)

type typeSafeRuntimeConfig struct {
	APIKey      string
	FromEnv     bool
	Model       string
	AutoApprove bool
	Threshold   float64
}

func (h *Handler) allowLateJoin() bool {
	val, err := h.store.GetSetting("allow_late_join")
	if err != nil {
		return true
	}
	return strings.TrimSpace(val) != "0"
}

func (h *Handler) effectiveAPIToken() (token string, fromEnv bool) {
	if dbTok, err := h.store.GetSetting("api_token"); err == nil && strings.TrimSpace(dbTok) != "" {
		return strings.TrimSpace(dbTok), false
	}
	if h.opts.APIToken != "" {
		return h.opts.APIToken, true
	}
	return "", false
}

func (h *Handler) effectiveTypeSafeConfig() typeSafeRuntimeConfig {
	settings, _ := h.store.GetAllSettings()

	apiKey := strings.TrimSpace(settings["typesafe_api_key"])
	fromEnv := false
	if apiKey == "" && h.opts.TypeSafeAPIKey != "" {
		apiKey = h.opts.TypeSafeAPIKey
		fromEnv = true
	}

	model := strings.TrimSpace(settings["typesafe_model"])
	if model == "" {
		model = h.opts.TypeSafeModel
	}
	if model == "" {
		model = "jev-latest"
	}

	autoApprove := settings["typesafe_auto_approve_enabled"] == "1"

	threshold := 0.90
	if raw := strings.TrimSpace(settings["typesafe_auto_approve_threshold"]); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			if v > 1 {
				v = v / 100.0
			}
			if v >= 0.5 && v <= 1.0 {
				threshold = v
			}
		}
	}

	return typeSafeRuntimeConfig{
		APIKey:      apiKey,
		FromEnv:     fromEnv,
		Model:       model,
		AutoApprove: autoApprove,
		Threshold:   threshold,
	}
}

func (h *Handler) loadSettingsViewData(r *http.Request, flashMsg string, flashErr bool) templates.AdminSettingsViewData {
	ts := h.effectiveTypeSafeConfig()
	apiTok, apiFromEnv := h.effectiveAPIToken()

	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	baseURL := fmt.Sprintf("%s://%s", scheme, r.Host)

	return templates.AdminSettingsViewData{
		TeamCount:          h.teamCount(),
		AllowLateJoin:      h.allowLateJoin(),
		TypeSafeConfigured: ts.APIKey != "",
		TypeSafeFromEnv:     ts.FromEnv,
		TypeSafeKeyPreview:  maskSecret(ts.APIKey),
		TypeSafeModel:       ts.Model,
		AutoApproveEnabled:  ts.AutoApprove,
		AutoApprovePct:      int(ts.Threshold*100 + 0.5),
		APIToken:            apiTok,
		APITokenFromEnv:     apiFromEnv,
		BaseURL:             baseURL,
		Theme:               h.quizTheme(),
		FlashMsg:            flashMsg,
		FlashErr:            flashErr,
	}
}

func maskSecret(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••••••"
	}
	return s[:4] + "••••" + s[len(s)-4:]
}

func (h *Handler) adminSettingsPage(w http.ResponseWriter, r *http.Request) {
	data := h.loadSettingsViewData(r, "", false)
	render(w, r, http.StatusOK, templates.AdminSettingsPage(data))
}

func (h *Handler) adminSaveQuizSettings(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("allowLateJoin") == "1" {
		_ = h.store.SetSetting("allow_late_join", "1")
	} else {
		_ = h.store.SetSetting("allow_late_join", "0")
	}
	data := h.loadSettingsViewData(r, "saved", false)
	render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
}

func (h *Handler) adminSaveTypeSafeSettings(w http.ResponseWriter, r *http.Request) {
	if rawKey := strings.TrimSpace(r.FormValue("apiKey")); rawKey != "" {
		_ = h.store.SetSetting("typesafe_api_key", rawKey)
	}
	if r.FormValue("clearApiKey") == "1" {
		_ = h.store.SetSetting("typesafe_api_key", "")
	}

	model := strings.TrimSpace(r.FormValue("model"))
	if model == "" {
		model = "jev-latest"
	}
	_ = h.store.SetSetting("typesafe_model", model)

	if r.FormValue("autoApprove") == "1" {
		_ = h.store.SetSetting("typesafe_auto_approve_enabled", "1")
	} else {
		_ = h.store.SetSetting("typesafe_auto_approve_enabled", "0")
	}

	if pct, err := strconv.Atoi(strings.TrimSpace(r.FormValue("thresholdPct"))); err == nil {
		if pct < 50 {
			pct = 50
		}
		if pct > 100 {
			pct = 100
		}
		_ = h.store.SetSetting("typesafe_auto_approve_threshold", fmt.Sprintf("%.2f", float64(pct)/100.0))
	}

	data := h.loadSettingsViewData(r, "saved", false)
	render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
}

func (h *Handler) adminTestTypeSafe(w http.ResponseWriter, r *http.Request) {
	cfg := h.effectiveTypeSafeConfig()
	if cfg.APIKey == "" {
		data := h.loadSettingsViewData(r, "TypeSafe API key not set", true)
		render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()

	res, err := h.typeSafe.EvaluateAnswer(ctx, cfg.APIKey, cfg.Model, "What is the capital of the Netherlands?", "Amsterdam", nil, "Amsterdan")
	if err != nil {
		data := h.loadSettingsViewData(r, "TypeSafe test failed: "+err.Error(), true)
		render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
		return
	}

	msg := fmt.Sprintf("TypeSafe connected! Sample check ('Amsterdan' vs 'Amsterdam'): %s (%d%% confidence)", res.Verdict, int(res.Confidence*100+0.5))
	data := h.loadSettingsViewData(r, msg, false)
	render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
}

func (h *Handler) adminGenerateAPIToken(w http.ResponseWriter, r *http.Request) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		http.Error(w, "failed to generate token", http.StatusInternalServerError)
		return
	}
	token := "pq_" + hex.EncodeToString(buf)
	if err := h.store.SetSetting("api_token", token); err != nil {
		http.Error(w, "failed to save token", http.StatusInternalServerError)
		return
	}
	data := h.loadSettingsViewData(r, "token_generated", false)
	render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
}

func (h *Handler) adminRevokeAPIToken(w http.ResponseWriter, r *http.Request) {
	_ = h.store.SetSetting("api_token", "")
	data := h.loadSettingsViewData(r, "token_revoked", false)
	render(w, r, http.StatusOK, templates.AdminSettingsContent(data))
}
