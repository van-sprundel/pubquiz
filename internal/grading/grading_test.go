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
