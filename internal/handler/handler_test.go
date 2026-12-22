package handler_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pubquiz/internal/auth"
	"pubquiz/internal/db"
	"pubquiz/internal/handler"
	"pubquiz/internal/hub"
)

type testEnv struct {
	srv       *httptest.Server
	store     *db.Store
	hub       *hub.Hub
	uploadDir string
	adminCli  *http.Client
	teamCli   *http.Client
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()

	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	uploadDir := t.TempDir()
	authMgr := auth.New([]byte("test-secret-key-32-bytes-minimum!"), "secret123", store)
	sseHub := hub.New()
	h := handler.New(store, authMgr, sseHub, uploadDir)
	srv := httptest.NewServer(h.Routes())
	t.Cleanup(srv.Close)

	return &testEnv{
		srv:       srv,
		store:     store,
		hub:       sseHub,
		uploadDir: uploadDir,
		adminCli:  newNoRedirectClient(t),
		teamCli:   newNoRedirectClient(t),
	}
}

func newNoRedirectClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (e *testEnv) loginAdmin(t *testing.T) {
	t.Helper()
	resp, err := e.adminCli.PostForm(e.srv.URL+"/admin/login", url.Values{"password": {"secret123"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 on admin login, got %d", resp.StatusCode)
	}
}

type sseStream struct {
	events chan hub.Event
	cancel context.CancelFunc
}

func openSSE(t *testing.T, cli *http.Client, rawURL string) *sseStream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	resp, err := cli.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		t.Fatalf("expected 200 on SSE %s, got %d", rawURL, resp.StatusCode)
	}

	ch := make(chan hub.Event, 32)
	go func() {
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		var evName string
		var dataLines []string
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				if evName != "" || len(dataLines) > 0 {
					ch <- hub.Event{Name: evName, Data: strings.Join(dataLines, "\n")}
					evName = ""
					dataLines = nil
				}
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			if v, ok := strings.CutPrefix(line, "event: "); ok {
				evName = v
			} else if v, ok := strings.CutPrefix(line, "data: "); ok {
				dataLines = append(dataLines, v)
			}
		}
	}()

	s := &sseStream{events: ch, cancel: cancel}
	t.Cleanup(cancel)
	return s
}

func (s *sseStream) nextEvent(t *testing.T, wantName string) hub.Event {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-s.events:
			if ev.Name == wantName {
				return ev
			}
		case <-deadline:
			t.Fatalf("timed out waiting for SSE event %q", wantName)
		}
	}
}

func TestAuthGuards(t *testing.T) {
	env := newTestEnv(t)

	for _, path := range []string{"/admin/teams", "/admin/live", "/display", "/events/admin", "/events/display"} {
		resp, err := env.adminCli.Get(env.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/login" {
			t.Fatalf("%s: expected redirect to /admin/login, got %d (%s)", path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	resp, err := env.adminCli.PostForm(env.srv.URL+"/admin/login", url.Values{"password": {"wrong"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", resp.StatusCode)
	}

	resp, err = env.teamCli.Get(env.srv.URL + "/play")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/" {
		t.Fatalf("/play: expected redirect to /, got %d", resp.StatusCode)
	}
}

func TestFullQuizLifecycleAndSSE(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	adminSSE := openSSE(t, env.adminCli, env.srv.URL+"/events/admin")
	displaySSE := openSSE(t, env.adminCli, env.srv.URL+"/events/display")

	// 1. Public team creation + join.
	resp, err := env.teamCli.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Quiz Whizzes"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/play" {
		t.Fatalf("expected redirect to /play, got %d", resp.StatusCode)
	}
	adminSSE.nextEvent(t, "teams-changed")

	teams, err := env.store.GetTeams()
	if err != nil || len(teams) != 1 {
		t.Fatalf("expected 1 team, got %v (err=%v)", teams, err)
	}
	team1 := teams[0]

	// Create a second team via admin.
	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/teams", url.Values{"name": {"Beta Squad"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 creating team, got %d", resp.StatusCode)
	}

	// 2. Team connects on SSE -> presence ref-counting with 2 tabs.
	playSSE1 := openSSE(t, env.teamCli, env.srv.URL+"/events/play")
	ev := adminSSE.nextEvent(t, "team-presence")
	if !strings.Contains(ev.Data, "connected") {
		t.Fatalf("expected connected dot, got %s", ev.Data)
	}

	playSSE2 := openSSE(t, env.teamCli, env.srv.URL+"/events/play")
	playSSE2.cancel()
	time.Sleep(50 * time.Millisecond)
	if !env.hub.IsTeamConnected(team1.ID) {
		t.Fatalf("expected team1 to remain connected while first tab is open")
	}

	// 3. Team renames before quiz starts.
	resp, err = env.teamCli.PostForm(env.srv.URL+"/play/team-name", url.Values{"name": {"Alpha Squad"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	adminSSE.nextEvent(t, "teams-changed")

	// 4. Admin creates round & 2 questions (with answer key), reorders them, and shows round slide.
	round, err := env.store.CreateRound("General Knowledge")
	if err != nil {
		t.Fatal(err)
	}
	q1, err := env.store.CreateQuestion(round.ID, "Capital of Netherlands?", 2, "Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	q2, err := env.store.CreateQuestion(round.ID, "2 + 2 = ?", 1, "4")
	if err != nil {
		t.Fatal(err)
	}

	reorderBody, _ := json.Marshal(map[string]any{"questionIds": []int64{q2.ID, q1.ID}})
	resp, err = env.adminCli.Post(env.srv.URL+fmt.Sprintf("/admin/rounds/%d/reorder", round.ID), "application/json", bytes.NewReader(reorderBody))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 on reorder, got %d", resp.StatusCode)
	}
	qv1, _ := env.store.GetQuestionView(q1.ID)
	if qv1.QuestionNumber != 2 {
		t.Fatalf("expected q1 to be Q2 after reorder, got Q%d", qv1.QuestionNumber)
	}

	// Show round title slide on display & play.
	resp, err = env.adminCli.Post(env.srv.URL+fmt.Sprintf("/admin/live/round/%d", round.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	playRoundEv := playSSE1.nextEvent(t, "stage-changed")
	if !strings.Contains(playRoundEv.Data, "General Knowledge") {
		t.Fatalf("expected round name on play waiting screen, got %s", playRoundEv.Data)
	}
	dispRoundEv := displaySSE.nextEvent(t, "display-stage")
	if !strings.Contains(dispRoundEv.Data, "round-splash-title") || !strings.Contains(dispRoundEv.Data, "General Knowledge") {
		t.Fatalf("expected round splash on display, got %s", dispRoundEv.Data)
	}

	// 5. Start Q1 -> broadcasts simultaneously to play & display.
	resp, err = env.adminCli.Post(env.srv.URL+fmt.Sprintf("/admin/live/start/%d", q1.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	playEv := playSSE1.nextEvent(t, "stage-changed")
	if !strings.Contains(playEv.Data, "Capital of Netherlands?") {
		t.Fatalf("expected question text in play SSE, got %s", playEv.Data)
	}
	dispEv := displaySSE.nextEvent(t, "display-stage")
	if !strings.Contains(dispEv.Data, "Capital of Netherlands?") {
		t.Fatalf("expected question text in display SSE, got %s", dispEv.Data)
	}

	// Once quiz started, public team creation must be forbidden.
	otherCli := newNoRedirectClient(t)
	resp, err = otherCli.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Latecomers"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 creating team after quiz start, got %d", resp.StatusCode)
	}

	// /play/sync returns 204 when client already has matching state, 200 when stale.
	resp, err = env.teamCli.Get(fmt.Sprintf("%s/play/sync?qid=%d&rid=&locked=false", env.srv.URL, q1.ID))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204 from /play/sync when current, got %d", resp.StatusCode)
	}

	// 6. Player submits answer -> admin gets answers-updated and live counter shows 1 / 2.
	resp, err = env.teamCli.PostForm(env.srv.URL+"/play/answer", url.Values{
		"questionId": {fmt.Sprint(q1.ID)},
		"text":       {"Amsterdam"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 submitting answer, got %d", resp.StatusCode)
	}
	adminSSE.nextEvent(t, "answers-updated")

	resp, err = env.adminCli.Get(fmt.Sprintf("%s/admin/live/counter?questionId=%d", env.srv.URL, q1.ID))
	if err != nil {
		t.Fatal(err)
	}
	counterBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(counterBody), "1 / 2") {
		t.Fatalf("expected 1 / 2 counter, got %s", string(counterBody))
	}

	// 7. Close Q1 -> play gets question-closed, display gets ONLY question-status badge.
	resp, err = env.adminCli.Post(env.srv.URL+fmt.Sprintf("/admin/live/close/%d", q1.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	closeEv := playSSE1.nextEvent(t, "question-closed")
	if !strings.Contains(closeEv.Data, "Amsterdam") {
		t.Fatalf("expected submitted answer in locked panel, got %s", closeEv.Data)
	}
	statusEv := displaySSE.nextEvent(t, "question-status")
	if !strings.Contains(statusEv.Data, "display-question-status") {
		t.Fatalf("expected targeted status badge OOB, got %s", statusEv.Data)
	}

	// 8. Start Q2, then inspect & grade Q1 WITHOUT reactivating Q1 (and verify answer key shows).
	resp, err = env.adminCli.Post(env.srv.URL+fmt.Sprintf("/admin/live/start/%d", q2.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	playSSE1.nextEvent(t, "stage-changed")
	displaySSE.nextEvent(t, "display-stage")

	resp, err = env.adminCli.Get(fmt.Sprintf("%s/admin/live/answers?questionId=%d", env.srv.URL, q1.ID))
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(bodyBytes), "answer-key-box") || !strings.Contains(string(bodyBytes), "Amsterdam") {
		t.Fatalf("expected Q1 answer & answer key when inspecting Q1, got %s", string(bodyBytes))
	}
	st, _ := env.store.GetQuizState()
	if st.ActiveQuestionID == nil || *st.ActiveQuestionID != q2.ID {
		t.Fatalf("inspecting Q1 should not change active question (want %d)", q2.ID)
	}

	// Grade Q1 answer as correct (2 pts).
	ans, _ := env.store.GetTeamAnswer(q1.ID, team1.ID)
	resp, err = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/grade/%d", env.srv.URL, ans.ID), url.Values{
		"grading": {"correct"},
		"points":  {"2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	// 9. Scoreboard toggle & incremental bottom-up reveal persisted in DB.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/toggle", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	sbEv := displaySSE.nextEvent(t, "display-stage")
	if !strings.Contains(sbEv.Data, "Alpha Squad") {
		t.Fatalf("expected scoreboard in display SSE, got %s", sbEv.Data)
	}

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/next", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	revEv := displaySSE.nextEvent(t, "scoreboard-reveal")
	if !strings.Contains(revEv.Data, "revealed") {
		t.Fatalf("expected revealed row OOB, got %s", revEv.Data)
	}
	st, _ = env.store.GetQuizState()
	if st.ScoreboardRevealedCount != 1 {
		t.Fatalf("expected revealed count 1, got %d", st.ScoreboardRevealedCount)
	}

	// 10. Chat message -> toast on display + admin moderation delete + visibility toggle.
	resp, err = env.teamCli.PostForm(env.srv.URL+"/play/chat", url.Values{"text": {"Hello quizmaster!"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	chatEv := displaySSE.nextEvent(t, "chat-message")
	if !strings.Contains(chatEv.Data, "Hello quizmaster!") {
		t.Fatalf("expected chat toast on display SSE, got %s", chatEv.Data)
	}
	adminSSE.nextEvent(t, "chat-updated")

	msgs, _ := env.store.GetRecentMessages(10)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 persisted message, got %d", len(msgs))
	}

	// Delete individual message from admin moderation panel.
	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/admin/live/chat/%d", env.srv.URL, msgs[0].ID), nil)
	resp, err = env.adminCli.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	delEv := displaySSE.nextEvent(t, "chat-control")
	if !strings.Contains(delEv.Data, `hx-swap-oob="delete"`) {
		t.Fatalf("expected OOB delete for chat toast, got %s", delEv.Data)
	}

	// Toggle chat off on display.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/chat/toggle", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	visEv := displaySSE.nextEvent(t, "chat-control")
	if !strings.Contains(visEv.Data, `data-chat-visible="false"`) {
		t.Fatalf("expected chat hidden OOB state, got %s", visEv.Data)
	}

	// 11. Wipe answers & chat clears answers + messages while keeping teams & rounds.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/wipe", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	displaySSE.nextEvent(t, "chat-control")

	ansAfter, _ := env.store.GetTeamAnswer(q1.ID, team1.ID)
	if ansAfter != nil {
		t.Fatalf("expected answer wiped, still found %+v", ansAfter)
	}
	teamsAfter, _ := env.store.GetTeams()
	roundsAfter, _ := env.store.GetRounds()
	if len(teamsAfter) != 2 || len(roundsAfter) != 1 {
		t.Fatalf("wipe should preserve teams and rounds (got %d teams, %d rounds)", len(teamsAfter), len(roundsAfter))
	}
}

func TestMediaUploadRangeAndOrphanCleanup(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	round, _ := env.store.CreateRound("Picture Round")
	q, _ := env.store.CreateQuestion(round.ID, "Identify this", 1, "Test")

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	hdr := make(textproto.MIMEHeader)
	hdr.Set("Content-Disposition", `form-data; name="file"; filename="clip.png"`)
	hdr.Set("Content-Type", "image/png")
	part, err := mw.CreatePart(hdr)
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0x42}, 64)...)
	_, _ = part.Write(pngBytes)
	mw.Close()

	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/admin/upload", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := env.adminCli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	html := string(htmlBytes)
	idx := strings.Index(html, "/uploads/")
	if idx == -1 {
		t.Fatalf("expected /uploads/ URL in response, got %s", html)
	}
	end := strings.Index(html[idx:], `"`)
	uploadURL := html[idx : idx+end]

	// Attach media + showMediaOnPlay to question.
	form := url.Values{
		"text":            {"Identify this"},
		"maxPoints":       {"1"},
		"correctAnswer":   {"Test"},
		"mediaUrl":        {uploadURL},
		"mediaType":       {"image"},
		"showMediaOnPlay": {"1"},
	}
	putReq, _ := http.NewRequest(http.MethodPut, fmt.Sprintf("%s/admin/questions/%d", env.srv.URL, q.ID), strings.NewReader(form.Encode()))
	putReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = env.adminCli.Do(putReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	updatedQ, _ := env.store.GetQuestion(q.ID)
	if !updatedQ.ShowMediaOnPlay || updatedQ.MediaURL != uploadURL {
		t.Fatalf("expected media and showMediaOnPlay saved, got %+v", updatedQ)
	}

	// Verify HTTP Range request works (206 Partial Content).
	rangeReq, _ := http.NewRequest(http.MethodGet, env.srv.URL+uploadURL, nil)
	rangeReq.Header.Set("Range", "bytes=0-7")
	rResp, err := env.adminCli.Do(rangeReq)
	if err != nil {
		t.Fatal(err)
	}
	chunk, _ := io.ReadAll(rResp.Body)
	rResp.Body.Close()
	if rResp.StatusCode != http.StatusPartialContent || len(chunk) != 8 {
		t.Fatalf("expected 206 with 8 bytes, got status=%d len=%d", rResp.StatusCode, len(chunk))
	}

	// Delete question -> uploaded file should be cleaned up from disk.
	delReq, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/admin/questions/%d", env.srv.URL, q.ID), nil)
	resp, err = env.adminCli.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	diskPath := filepath.Join(env.uploadDir, filepath.Base(uploadURL))
	if _, err := os.Stat(diskPath); !os.IsNotExist(err) {
		t.Fatalf("expected orphaned upload %s to be deleted, stat err=%v", diskPath, err)
	}
}

func TestJSONExportAndImport(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	r, _ := env.store.CreateRound("Music")
	_, _ = env.store.CreateQuestion(r.ID, "Who sang Thriller?", 2, "Michael Jackson")

	resp, err := env.adminCli.Get(env.srv.URL + "/admin/rounds/export")
	if err != nil {
		t.Fatal(err)
	}
	exported, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on export, got %d", resp.StatusCode)
	}

	// Import exported JSON back -> should append a second copy cleanly.
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	part, _ := mw.CreateFormFile("file", "quiz.json")
	_, _ = part.Write(exported)
	mw.Close()

	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/admin/rounds/import", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err = env.adminCli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on import, got %d", resp.StatusCode)
	}

	rounds, _ := env.store.GetRoundsWithQuestions()
	if len(rounds) != 2 || len(rounds[1].Questions) != 1 || rounds[1].Questions[0].CorrectAnswer != "Michael Jackson" {
		t.Fatalf("unexpected imported rounds: %+v", rounds)
	}
}
