package grading_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"pubquiz/internal/db"
	"pubquiz/internal/grading"
)

func TestNormalizeAndMatchesAccepted(t *testing.T) {
	if got := grading.NormalizeAnswer("  Café  Crème! "); got != "cafe creme" {
		t.Fatalf("unexpected normalized: %q", got)
	}

	if !grading.MatchesAccepted("amsterdam!", "Amsterdam", nil) {
		t.Fatalf("expected case/punctuation match against correctAnswer")
	}
	if !grading.MatchesAccepted("A'dam", "Amsterdam", []string{"Mokum", "A'dam"}) {
		t.Fatalf("expected match against acceptedAnswers")
	}
	if grading.MatchesAccepted("Rotterdam", "Amsterdam", []string{"Mokum"}) {
		t.Fatalf("expected non-match for Rotterdam")
	}
}

func TestGroupAnswersMergesExactAndTypos(t *testing.T) {
	id1, id2, id3, id4 := int64(1), int64(2), int64(3), int64(4)
	rows := []db.TeamAnswerRow{
		{TeamID: 1, TeamName: "A", AnswerID: &id1, Text: "Amsterdam"},
		{TeamID: 2, TeamName: "B", AnswerID: &id2, Text: "amsterdam!"},
		{TeamID: 3, TeamName: "C", AnswerID: &id3, Text: "Amsterdan"}, // 1 edit away
		{TeamID: 4, TeamName: "D", AnswerID: &id4, Text: "Rotterdam"},
		{TeamID: 5, TeamName: "E", AnswerID: nil}, // waiting
	}

	groups, waiting := grading.GroupAnswers(rows)
	if len(waiting) != 1 || waiting[0].TeamName != "E" {
		t.Fatalf("expected 1 waiting team E, got %+v", waiting)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d: %+v", len(groups), groups)
	}
	if len(groups[0].Rows) != 3 {
		t.Fatalf("expected largest group to have 3 teams, got %d (%+v)", len(groups[0].Rows), groups[0])
	}
	if len(groups[1].Rows) != 1 || groups[1].DisplayText != "Rotterdam" {
		t.Fatalf("expected second group Rotterdam, got %+v", groups[1])
	}
}

func TestTypeSafeClientEvaluateAnswer(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/systemone" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "jev-1.16.0",
			"answers": map[string]any{
				"verdict": map[string]any{
					"type":       "choice",
					"choice":     "correct",
					"confidence": 0.94,
					"probabilities": map[string]float64{
						"correct": 0.96,
						"wrong":   0.04,
					},
				},
			},
		})
	}))
	defer srv.Close()

	cli := grading.NewTypeSafeClient(srv.URL)
	res, err := cli.EvaluateAnswer(context.Background(), "ts_test_key", "jev-latest", "Capital of NL?", "Amsterdam", []string{"Mokum"}, "Amsderdam")
	if err != nil {
		t.Fatalf("EvaluateAnswer error: %v", err)
	}
	if gotAuth != "Bearer ts_test_key" {
		t.Fatalf("expected Bearer auth header, got %q", gotAuth)
	}
	if res.Verdict != "correct" || res.Confidence != 0.94 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestTypeSafeClientEvaluateAnswerWithoutAnswerKey(t *testing.T) {
	var gotState map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotState, _ = req["state"].(map[string]any)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "jev-1.16.0",
			"answers": map[string]any{
				"verdict": map[string]any{
					"type":       "choice",
					"choice":     "wrong",
					"confidence": 0.92,
				},
			},
		})
	}))
	defer srv.Close()

	cli := grading.NewTypeSafeClient(srv.URL)
	res, err := cli.EvaluateAnswer(context.Background(), "ts_test_key", "jev-latest", "Capital of Albania?", "", nil, "Paris")
	if err != nil {
		t.Fatalf("EvaluateAnswer without key error: %v", err)
	}
	if _, hasKey := gotState["correct_answer"]; hasKey {
		t.Fatalf("expected correct_answer omitted when empty, got state=%+v", gotState)
	}
	if res.Verdict != "wrong" || res.Confidence != 0.92 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestGroupAnswersAIStatusAggregation(t *testing.T) {
	id1, id2, id3, id4 := int64(1), int64(2), int64(3), int64(4)
	confHigh := 1.0
	confMid := 0.87
	rows := []db.TeamAnswerRow{
		{TeamID: 1, TeamName: "A", AnswerID: &id1, Text: "Amsterdam", AISuggestion: "correct", AIConfidence: &confHigh, AISource: "exact"},
		{TeamID: 2, TeamName: "B", AnswerID: &id2, Text: "Amsterdan", AISuggestion: "correct", AIConfidence: &confMid, AISource: "typesafe"},
		{TeamID: 3, TeamName: "C", AnswerID: &id3, Text: "Rotterdam", AISuggestion: "pending", AISource: "typesafe"},
		{TeamID: 4, TeamName: "D", AnswerID: &id4, Text: "Utrecht", AISuggestion: "error", AISource: "error: timeout"},
	}

	groups, _ := grading.GroupAnswers(rows)
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(groups))
	}
	byText := map[string]grading.AnswerGroup{}
	for _, g := range groups {
		byText[g.DisplayText] = g
	}

	// Fuzzy-merged exact + typesafe should report typesafe with conservative confidence (0.87), not exact 100%.
	gAms := byText["Amsterdam"]
	if gAms.AISource != "typesafe" || gAms.AISuggestion != "correct" || gAms.AIConfidence == nil || *gAms.AIConfidence != 0.87 {
		t.Fatalf("unexpected mixed group AI status: %+v", gAms)
	}
	if gRot := byText["Rotterdam"]; gRot.AISuggestion != "pending" {
		t.Fatalf("expected pending group, got %+v", gRot)
	}
	if gUtr := byText["Utrecht"]; gUtr.AISuggestion != "error" || gUtr.AISource != "error: timeout" {
		t.Fatalf("expected error group, got %+v", gUtr)
	}
}
