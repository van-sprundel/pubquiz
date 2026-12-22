package templates

import (
	"context"
	"fmt"
	"strconv"

	"pubquiz/internal/i18n"
)

func t(ctx context.Context, key string) string {
	return i18n.T(ctx, key)
}

func currentLocale(ctx context.Context) string {
	return i18n.Locale(ctx)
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
