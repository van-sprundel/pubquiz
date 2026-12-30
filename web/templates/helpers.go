package templates

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"pubquiz/internal/i18n"
)

func t(ctx context.Context, key string) string {
	return i18n.T(ctx, key)
}

func currentLocale(ctx context.Context) string {
	return i18n.Locale(ctx)
}

// themeCtxKey carries the active visual theme name from the request context.
type themeCtxKey struct{}

const ThemeDefault = "default"

func WithTheme(ctx context.Context, theme string) context.Context {
	return context.WithValue(ctx, themeCtxKey{}, theme)
}

func currentTheme(ctx context.Context) string {
	if theme, ok := ctx.Value(themeCtxKey{}).(string); ok && theme != "" {
		return theme
	}
	return ThemeDefault
}

func fmtPoints(p float64) string {
	return strconv.FormatFloat(p, 'f', -1, 64)
}

func pointsWord(ctx context.Context, p float64) string {
	if p == 1 {
		return t(ctx, "common.point")
	}
	return t(ctx, "common.points_plural")
}

func questionsWord(ctx context.Context, n int) string {
	if n == 1 {
		return t(ctx, "common.question")
	}
	return t(ctx, "common.questions")
}

func intStr(n int64) string {
	return strconv.FormatInt(n, 10)
}

func rankClass(idx int) string {
	switch idx {
	case 0:
		return "gold"
	case 1:
		return "silver"
	case 2:
		return "bronze"
	default:
		return ""
	}
}

// isScoreRevealed checks bottom-up reveal order (last place revealed first).
func isScoreRevealed(idx, total, revealedCount int) bool {
	displayIdx := total - 1 - idx
	return displayIdx < revealedCount
}

func teamDotID(teamID int64) string {
	return fmt.Sprintf("team-dot-%d", teamID)
}

func scoreRowID(teamID int64) string {
	return fmt.Sprintf("score-row-%d", teamID)
}

func answerCardID(teamID int64) string {
	return fmt.Sprintf("answer-card-%d", teamID)
}

func roundHeaderID(roundID int64) string {
	return fmt.Sprintf("round-header-%d", roundID)
}

func displayMsgID(msgID int64) string {
	return fmt.Sprintf("display-msg-%d", msgID)
}

func joinLines(items []string) string {
	return strings.Join(items, "\n")
}

func joinIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func fmtConfidencePct(c *float64) string {
	if c == nil {
		return ""
	}
	return fmt.Sprintf("%d%%", int(*c*100+0.5))
}

func teamInitials(name string) string {
	words := strings.Fields(strings.TrimSpace(name))
	if len(words) == 0 {
		return "?"
	}
	if len(words) == 1 {
		r, _ := utf8.DecodeRuneInString(words[0])
		return strings.ToUpper(string(r))
	}
	r1, _ := utf8.DecodeRuneInString(words[0])
	r2, _ := utf8.DecodeRuneInString(words[1])
	return strings.ToUpper(string(r1) + string(r2))
}

func gradeButtonTitle(ctx context.Context, isActive bool, defaultKey string) string {
	if isActive {
		return t(ctx, "admin.live.clearGrading")
	}
	return t(ctx, defaultKey)
}

func gradeSingleVals(isActive bool, grading, points string) string {
	if isActive {
		return `{"grading":"clear"}`
	}
	return fmt.Sprintf(`{"grading":%q,"points":%q}`, grading, points)
}

func gradeGroupVals(questionID int64, answerIDs []int64, isActive bool, grading, points string) string {
	if isActive {
		return fmt.Sprintf(`{"questionId":"%d","answerIds":"%s","grading":"clear","view":"grouped"}`, questionID, joinIDs(answerIDs))
	}
	return fmt.Sprintf(`{"questionId":"%d","answerIds":"%s","grading":%q,"points":%q,"view":"grouped"}`, questionID, joinIDs(answerIDs), grading, points)
}
