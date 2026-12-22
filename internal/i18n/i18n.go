package i18n

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"
)

//go:embed en.json
var enJSON []byte

//go:embed nl.json
var nlJSON []byte

const (
	CookieName    = "pubquiz_lang"
	DefaultLocale = "nl"
)

type ctxKey string

const localeCtxKey ctxKey = "locale"

var catalogs map[string]map[string]string

func init() {
	catalogs = map[string]map[string]string{
		"en": flattenJSON(enJSON),
		"nl": flattenJSON(nlJSON),
	}
}

func flattenJSON(data []byte) map[string]string {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		panic("invalid i18n json: " + err.Error())
	}
	out := make(map[string]string)
	flatten("", raw, out)
	return out
}

func flatten(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		switch val := v.(type) {
		case string:
			out[key] = val
		case map[string]any:
			flatten(key, val, out)
		}
	}
}

func Normalize(loc string) string {
	if loc == "en" || loc == "nl" {
		return loc
	}
	return DefaultLocale
}

func WithLocale(ctx context.Context, loc string) context.Context {
	return context.WithValue(ctx, localeCtxKey, Normalize(loc))
}

func Locale(ctx context.Context) string {
	if loc, ok := ctx.Value(localeCtxKey).(string); ok && loc != "" {
		return loc
	}
	return DefaultLocale
}

func T(ctx context.Context, key string) string {
	return TLocale(Locale(ctx), key)
}

func TLocale(loc, key string) string {
	if cat, ok := catalogs[Normalize(loc)]; ok {
		if v, ok := cat[key]; ok {
			return v
		}
	}
	if v, ok := catalogs["en"][key]; ok {
		return v
	}
	return key
}

func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loc := DefaultLocale
		if c, err := r.Cookie(CookieName); err == nil {
			loc = Normalize(c.Value)
		}
		next.ServeHTTP(w, r.WithContext(WithLocale(r.Context(), loc)))
	})
}

func SetLocaleCookie(w http.ResponseWriter, loc string) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    Normalize(loc),
		Path:     "/",
		SameSite: http.SameSiteLaxMode,
		MaxAge:   365 * 24 * 60 * 60,
	})
}
