package grading

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"pubquiz/internal/db"
)

// NormalizeAnswer produces a canonical form for comparing and grouping quiz answers:
// lowercased, common Latin diacritics folded, punctuation stripped, whitespace collapsed.
func NormalizeAnswer(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range strings.ToLower(s) {
		r = foldRune(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if !lastSpace {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func foldRune(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ä', 'ã', 'å':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'ö', 'õ', 'ø':
		return 'o'
	case 'ú', 'ù', 'û', 'ü':
		return 'u'
	case 'ý', 'ÿ':
		return 'y'
	case 'ñ':
		return 'n'
	case 'ç':
		return 'c'
	case 'ß':
		return 's'
	default:
		return r
	}
}

// ParseAcceptedLines parses newline- or semicolon-separated accepted answers.
func ParseAcceptedLines(raw string) []string {
	var out []string
	seen := make(map[string]struct{})
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

// MatchesAccepted returns true if submitted matches correctAnswer or any acceptedAnswer
// after normalization.
func MatchesAccepted(submitted, correctAnswer string, acceptedAnswers []string) bool {
	norm := NormalizeAnswer(submitted)
	if norm == "" {
		return false
	}
	if ca := NormalizeAnswer(correctAnswer); ca != "" && norm == ca {
		return true
	}
	for _, acc := range acceptedAnswers {
		if na := NormalizeAnswer(acc); na != "" && norm == na {
			return true
		}
	}
	return false
}

// --- Answer Grouping ---

type AnswerGroup struct {
	Key          string             // normalized representative key
	DisplayText  string             // most frequent submitted text in this group
	Variants     []string           // other distinct raw texts merged into this group
	Rows         []db.TeamAnswerRow // all team rows in this group
	AnswerIDs    []int64
	GradingState string   // "", "correct", "wrong", "partial", "mixed"
	Points       *float64 // shared points if all graded identically
	AISuggestion string   // "", "correct", "wrong"
	AIConfidence *float64
	AISource     string
	NeedsGrading int
}

// GroupAnswers clusters submitted answers with identical or near-identical
// normalized text so the host can grade them in a single click.
// Teams that have not submitted an answer yet are returned separately as waiting.
func GroupAnswers(rows []db.TeamAnswerRow) (groups []AnswerGroup, waiting []db.TeamAnswerRow) {
	type bucket struct {
		key        string
		normRunes  []rune
		rows       []db.TeamAnswerRow
		textCounts map[string]int
	}

	var buckets []*bucket
	byExact := make(map[string]*bucket)

	for _, row := range rows {
		if row.AnswerID == nil {
			waiting = append(waiting, row)
			continue
		}
		norm := NormalizeAnswer(row.Text)
		if b, ok := byExact[norm]; ok {
			b.rows = append(b.rows, row)
			b.textCounts[strings.TrimSpace(row.Text)]++
			continue
		}

		// Try fuzzy merge with an existing non-empty bucket for typo tolerance.
		// Never fuzzy-merge purely numeric answers (e.g. years or counts).
		var matched *bucket
		if norm != "" && !isNumericOnly(norm) {
			normRunes := []rune(norm)
			bestDist := 999
			for _, b := range buckets {
				if b.key == "" || isNumericOnly(b.key) {
					continue
				}
				maxLen := len(normRunes)
				if len(b.normRunes) > maxLen {
					maxLen = len(b.normRunes)
				}
				maxDist := fuzzyThreshold(maxLen)
				if maxDist == 0 {
					continue
				}
				if absInt(len(b.normRunes)-len(normRunes)) > maxDist {
					continue
				}
				d := damerauLevenshtein(normRunes, b.normRunes)
				if d <= maxDist && d < bestDist {
					bestDist = d
					matched = b
				}
			}
		}

		if matched != nil {
			matched.rows = append(matched.rows, row)
			matched.textCounts[strings.TrimSpace(row.Text)]++
			continue
		}

		b := &bucket{
			key:        norm,
			normRunes:  []rune(norm),
			rows:       []db.TeamAnswerRow{row},
			textCounts: map[string]int{strings.TrimSpace(row.Text): 1},
		}
		buckets = append(buckets, b)
		byExact[norm] = b
	}

	groups = make([]AnswerGroup, 0, len(buckets))
	for _, b := range buckets {
		// Pick the most frequent raw text as DisplayText (tie-break alphabetically).
		type tc struct {
			text  string
			count int
		}
		tcs := make([]tc, 0, len(b.textCounts))
		for txt, c := range b.textCounts {
			tcs = append(tcs, tc{text: txt, count: c})
		}
		sort.Slice(tcs, func(i, j int) bool {
			if tcs[i].count != tcs[j].count {
				return tcs[i].count > tcs[j].count
			}
			return tcs[i].text < tcs[j].text
		})

		displayText := ""
		var variants []string
		if len(tcs) > 0 {
			displayText = tcs[0].text
			for _, v := range tcs[1:] {
				if v.text != "" && !strings.EqualFold(v.text, displayText) {
					variants = append(variants, v.text)
				}
			}
		}

		g := AnswerGroup{
			Key:         b.key,
			DisplayText: displayText,
			Variants:    variants,
			Rows:        b.rows,
			AnswerIDs:   make([]int64, 0, len(b.rows)),
		}

		var firstGrading string
		var firstPoints *float64
		sameGrading := true
		samePoints := true

		allExact := len(b.rows) > 0
		hasPending := false
		var firstErrSource string
		type verdictStats struct {
			count   int
			minConf float64
			hasConf bool
		}
		verdicts := map[string]*verdictStats{
			"correct": {minConf: 2.0},
			"wrong":   {minConf: 2.0},
		}
		tsVerdicts := map[string]*verdictStats{
			"correct": {minConf: 2.0},
			"wrong":   {minConf: 2.0},
		}

		for i, r := range b.rows {
			if r.AnswerID != nil {
				g.AnswerIDs = append(g.AnswerIDs, *r.AnswerID)
			}
			if r.Grading == "" {
				g.NeedsGrading++
			}
			if i == 0 {
				firstGrading = r.Grading
				firstPoints = r.Points
			} else {
				if r.Grading != firstGrading {
					sameGrading = false
				}
				if !equalPtrFloat(r.Points, firstPoints) {
					samePoints = false
				}
			}

			if !(r.AISource == "exact" && r.AISuggestion == "correct") {
				allExact = false
			}

			switch r.AISuggestion {
			case "correct", "wrong":
				st := verdicts[r.AISuggestion]
				st.count++
				if r.AIConfidence != nil && *r.AIConfidence < st.minConf {
					st.minConf = *r.AIConfidence
					st.hasConf = true
				}
				if r.AISource != "exact" {
					tst := tsVerdicts[r.AISuggestion]
					tst.count++
					if r.AIConfidence != nil && *r.AIConfidence < tst.minConf {
						tst.minConf = *r.AIConfidence
						tst.hasConf = true
					}
				}
			case "pending":
				hasPending = true
			case "error":
				if firstErrSource == "" {
					firstErrSource = r.AISource
				}
			}
		}

		if allExact {
			c := 1.0
			g.AISuggestion = "correct"
			g.AIConfidence = &c
			g.AISource = "exact"
		} else if verdicts["correct"].count > 0 || verdicts["wrong"].count > 0 {
			// Prefer TypeSafe verdicts when a fuzzy group mixes exact + AI rows so confidence isn't overstated as 100%.
			src := verdicts
			aiSrc := "typesafe"
			if tsVerdicts["correct"].count > 0 || tsVerdicts["wrong"].count > 0 {
				src = tsVerdicts
			}
			chosen := "correct"
			if src["wrong"].count > src["correct"].count ||
				(src["wrong"].count == src["correct"].count && src["wrong"].hasConf && (!src["correct"].hasConf || src["wrong"].minConf > src["correct"].minConf)) {
				chosen = "wrong"
			}
			g.AISuggestion = chosen
			g.AISource = aiSrc
			if src[chosen].hasConf {
				c := src[chosen].minConf
				g.AIConfidence = &c
			}
		} else if hasPending {
			g.AISuggestion = "pending"
			g.AISource = "typesafe"
		} else if firstErrSource != "" {
			g.AISuggestion = "error"
			g.AISource = firstErrSource
		}

		if sameGrading {
			g.GradingState = firstGrading
		} else {
			g.GradingState = "mixed"
		}
		if samePoints && firstPoints != nil {
			p := *firstPoints
			g.Points = &p
		}

		groups = append(groups, g)
	}

	// Sort: groups needing grading first, then larger groups first, then alphabetically.
	sort.SliceStable(groups, func(i, j int) bool {
		ni, nj := groups[i].NeedsGrading > 0, groups[j].NeedsGrading > 0
		if ni != nj {
			return ni
		}
		if len(groups[i].Rows) != len(groups[j].Rows) {
			return len(groups[i].Rows) > len(groups[j].Rows)
		}
		return strings.ToLower(groups[i].DisplayText) < strings.ToLower(groups[j].DisplayText)
	})

	return groups, waiting
}

func fuzzyThreshold(runeLen int) int {
	switch {
	case runeLen >= 8:
		return 2
	case runeLen >= 5:
		return 1
	default:
		return 0
	}
}

func isNumericOnly(s string) bool {
	hasDigit := false
	for _, r := range s {
		if unicode.IsDigit(r) {
			hasDigit = true
		} else if r != ' ' {
			return false
		}
	}
	return hasDigit
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func equalPtrFloat(a, b *float64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func damerauLevenshtein(a, b []rune) int {
	la, lb := len(a), len(b)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	d := make([][]int, la+1)
	for i := range d {
		d[i] = make([]int, lb+1)
		d[i][0] = i
	}
	for j := 0; j <= lb; j++ {
		d[0][j] = j
	}
	for i := 1; i <= la; i++ {
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := d[i-1][j] + 1
			ins := d[i][j-1] + 1
			sub := d[i-1][j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				trans := d[i-2][j-2] + 1
				if trans < m {
					m = trans
				}
			}
			d[i][j] = m
		}
	}
	return d[la][lb]
}

// --- TypeSafe AI System One Client ---

type TypeSafeResult struct {
	Verdict       string // "correct" or "wrong"
	Confidence    float64
	Probabilities map[string]float64
}

type TypeSafeClient struct {
	BaseURL    string
	HTTPClient *http.Client
}

func NewTypeSafeClient(baseURL string) *TypeSafeClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.typesafe.ai"
	}
	return &TypeSafeClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		HTTPClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

type systemOneRequest struct {
	Model     string                       `json:"model"`
	State     map[string]any               `json:"state"`
	Questions map[string]systemOneQuestion `json:"questions"`
}

type systemOneQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria,omitempty"`
}

type systemOneResponse struct {
	Model   string                     `json:"model"`
	Answers map[string]systemOneAnswer `json:"answers"`
}

type systemOneAnswer struct {
	Type          string             `json:"type"`
	Choice        string             `json:"choice"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities"`
}

// EvaluateAnswer asks TypeSafe AI's System One endpoint whether submittedAnswer
// should be graded correct or wrong given the quiz question, reference answer,
// and accepted answers list.
func (c *TypeSafeClient) EvaluateAnswer(
	ctx context.Context,
	apiKey, model, questionText, correctAnswer string,
	acceptedAnswers []string,
	submittedAnswer string,
) (TypeSafeResult, error) {
	if strings.TrimSpace(apiKey) == "" {
		return TypeSafeResult{}, errors.New("TypeSafe API key not configured")
	}
	if strings.TrimSpace(model) == "" {
		model = "jev-latest"
	}

	state := map[string]any{
		"question":         questionText,
		"submitted_answer": submittedAnswer,
	}
	hasAnswerKey := false
	if strings.TrimSpace(correctAnswer) != "" {
		state["correct_answer"] = correctAnswer
		hasAnswerKey = true
	}
	if len(acceptedAnswers) > 0 {
		state["accepted_answers"] = acceptedAnswers
		hasAnswerKey = true
	}

	var instructions string
	var criteria map[string]string
	if hasAnswerKey {
		instructions = "Evaluate whether the pub quiz team's submitted_answer matches correct_answer or any of accepted_answers for the given question. " +
			"Accept minor typos, capitalization differences, phonetic spelling, or clearly equivalent phrasing/translations. Reject wrong facts, guesses that miss the point, or blank answers."
		criteria = map[string]string{
			"correct": "The submitted answer is factually equivalent to the correct answer or an accepted answer (minor typos or phrasing differences allowed).",
			"wrong":   "The submitted answer is incorrect, contradicts the correct answer, or is too vague/empty.",
		}
	} else {
		instructions = "No reference answer key was provided. Evaluate whether the pub quiz team's submitted_answer is factually correct for the given question. " +
			"Accept minor typos, capitalization differences, phonetic spelling, or clearly equivalent phrasing/translations. Reject wrong facts, guesses that miss the point, or blank answers."
		criteria = map[string]string{
			"correct": "The submitted answer is factually correct for the given question (minor typos or phrasing differences allowed).",
			"wrong":   "The submitted answer is factually incorrect, misses the point, or is too vague/empty.",
		}
	}

	reqBody := systemOneRequest{
		Model: model,
		State: state,
		Questions: map[string]systemOneQuestion{
			"verdict": {
				Type:         "choice",
				Instructions: instructions,
				Criteria:     criteria,
			},
		},
	}

	rawReq, err := json.Marshal(reqBody)
	if err != nil {
		return TypeSafeResult{}, fmt.Errorf("marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/systemone", bytes.NewReader(rawReq))
	if err != nil {
		return TypeSafeResult{}, fmt.Errorf("build request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+apiKey)
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return TypeSafeResult{}, fmt.Errorf("call typesafe api: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return TypeSafeResult{}, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TypeSafeResult{}, fmt.Errorf("typesafe api returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var parsed systemOneResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return TypeSafeResult{}, fmt.Errorf("decode response: %w", err)
	}

	ans, ok := parsed.Answers["verdict"]
	if !ok {
		return TypeSafeResult{}, errors.New("typesafe response missing verdict answer")
	}

	verdict := strings.ToLower(strings.TrimSpace(ans.Choice))
	if verdict != "correct" && verdict != "wrong" {
		return TypeSafeResult{}, fmt.Errorf("unexpected verdict %q", ans.Choice)
	}

	conf := ans.Confidence
	if conf <= 0 && len(ans.Probabilities) > 0 {
		conf = ans.Probabilities[verdict]
	}
	if conf < 0 {
		conf = 0
	}
	if conf > 1 {
		conf = 1
	}

	return TypeSafeResult{
		Verdict:       verdict,
		Confidence:    conf,
		Probabilities: ans.Probabilities,
	}, nil
}
