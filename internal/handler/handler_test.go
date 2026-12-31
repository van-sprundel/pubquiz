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

	// When late join is disabled in settings, public team creation after quiz start is forbidden.
	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/settings/quiz", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	otherCli := newNoRedirectClient(t)
	resp, err = otherCli.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Latecomers"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 creating team after quiz start when late join is disabled, got %d", resp.StatusCode)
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
	if !strings.Contains(sbEv.Data, "is-concealed") || strings.Contains(sbEv.Data, "Alpha Squad") {
		t.Fatalf("expected concealed scoreboard slots in display SSE, got %s", sbEv.Data)
	}

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/next", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	revEv := displaySSE.nextEvent(t, "scoreboard-reveal")
	if !strings.Contains(revEv.Data, "scoreboard-hero") || !strings.Contains(revEv.Data, "<template>") || !strings.Contains(revEv.Data, "Beta Squad") {
		t.Fatalf("expected last-place card and landing row in one reveal, got %s", revEv.Data)
	}
	st, _ = env.store.GetQuizState()
	if st.ScoreboardRevealedCount != 1 {
		t.Fatalf("expected revealed count 1, got %d", st.ScoreboardRevealedCount)
	}

	// Start the finale with both teams hidden so silver cannot give away the winner.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/reset", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	displaySSE.nextEvent(t, "display-stage")
	resp, err = env.adminCli.Post(fmt.Sprintf("%s/admin/live/close/%d", env.srv.URL, q2.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/next", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	revEv = displaySSE.nextEvent(t, "scoreboard-reveal")
	if !strings.Contains(revEv.Data, "scoreboard-hero gold") || !strings.Contains(revEv.Data, "podium-display") {
		t.Fatalf("expected winner reveal with a podium, got %s", revEv.Data)
	}

	resp, err = env.adminCli.Get(env.srv.URL + "/display")
	if err != nil {
		t.Fatal(err)
	}
	page, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(page), "podium-display") || !strings.Contains(string(page), "Beta Squad") {
		t.Fatalf("expected the podium with the runner-up on refresh, got %s", page)
	}

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/reset", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	sbEv = displaySSE.nextEvent(t, "display-stage")
	if strings.Count(sbEv.Data, "is-concealed") != 2 || strings.Contains(sbEv.Data, "podium-display") {
		t.Fatalf("expected reset to restore concealed standings from the podium, got %s", sbEv.Data)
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

	// Emoji reaction beams onto display without becoming a chat message.
	resp, err = env.teamCli.PostForm(env.srv.URL+"/play/reaction", url.Values{"emoji": {"🔥"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	reactEv := displaySSE.nextEvent(t, "display-reaction")
	if !strings.Contains(reactEv.Data, "🔥") {
		t.Fatalf("expected reaction emoji on display SSE, got %s", reactEv.Data)
	}
	resp, err = env.teamCli.PostForm(env.srv.URL+"/play/reaction", url.Values{"emoji": {"nope"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid reaction, got %d", resp.StatusCode)
	}
	msgsAfterReact, _ := env.store.GetRecentMessages(10)
	if len(msgsAfterReact) != 0 {
		t.Fatalf("expected reactions not to persist as chat messages, got %d", len(msgsAfterReact))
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

func newTestEnvWithOptions(t *testing.T, opts handler.Options) *testEnv {
	t.Helper()

	store, err := db.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	uploadDir := t.TempDir()
	authMgr := auth.New([]byte("test-secret-key-32-bytes-minimum!"), "secret123", store)
	sseHub := hub.New()
	h := handler.NewWithOptions(store, authMgr, sseHub, uploadDir, opts)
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

func TestAutoAcceptTypeSafeAndGroupedGrading(t *testing.T) {
	var aiCalls int
	mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls++
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		state, _ := req["state"].(map[string]any)
		sub, _ := state["submitted_answer"].(string)

		verdict := "wrong"
		conf := 0.88
		if strings.Contains(strings.ToLower(sub), "amster") {
			verdict = "correct"
			conf = 0.95
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "jev-1.16.0",
			"answers": map[string]any{
				"verdict": map[string]any{
					"type":       "choice",
					"choice":     verdict,
					"confidence": conf,
					"probabilities": map[string]float64{
						verdict: conf,
					},
				},
			},
		})
	}))
	defer mockTS.Close()

	env := newTestEnvWithOptions(t, handler.Options{
		TypeSafeAPIKey: "ts_mock_key",
		TypeSafeURL:    mockTS.URL,
	})
	env.loginAdmin(t)
	adminSSE := openSSE(t, env.adminCli, env.srv.URL+"/events/admin")

	// Create 3 teams.
	t1, _ := env.store.CreateTeam("Team One")
	t2, _ := env.store.CreateTeam("Team Two")
	t3, _ := env.store.CreateTeam("Team Three")

	r, _ := env.store.CreateRound("Geography")
	q, _ := env.store.CreateQuestion(r.ID, "Capital of Netherlands?", 2, "Amsterdam", "Mokum")
	_ = env.store.StartQuestion(q.ID)

	// Team 1 joins and submits an accepted answer ("mokum!") -> auto-graded immediately without calling TypeSafe!
	cli1 := newNoRedirectClient(t)
	resp, _ := cli1.PostForm(env.srv.URL+"/join", url.Values{"code": {t1.Code}})
	resp.Body.Close()

	resp, err := cli1.PostForm(env.srv.URL+"/play/answer", url.Values{"questionId": {fmt.Sprint(q.ID)}, "text": {"mokum!"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	adminSSE.nextEvent(t, "answers-updated")

	a1, _ := env.store.GetTeamAnswer(q.ID, t1.ID)
	if a1 == nil || a1.Grading != "correct" || a1.Points == nil || *a1.Points != 2 || a1.AISource != "exact" {
		t.Fatalf("expected immediate exact auto-grade for Team 1, got %+v", a1)
	}

	// Team 2 submits typo ("Amsterdan") -> async TypeSafe runs, records suggestion & confidence (auto-approve is off by default).
	cli2 := newNoRedirectClient(t)
	resp, _ = cli2.PostForm(env.srv.URL+"/join", url.Values{"code": {t2.Code}})
	resp.Body.Close()
	resp, _ = cli2.PostForm(env.srv.URL+"/play/answer", url.Values{"questionId": {fmt.Sprint(q.ID)}, "text": {"Amsterdan"}})
	resp.Body.Close()
	// First answers-updated is from submit, second is from async TypeSafe completion.
	adminSSE.nextEvent(t, "answers-updated")
	adminSSE.nextEvent(t, "answers-updated")

	a2, _ := env.store.GetTeamAnswer(q.ID, t2.ID)
	if a2 == nil || a2.AISuggestion != "correct" || a2.AIConfidence == nil || *a2.AIConfidence < 0.9 || a2.Grading != "" {
		t.Fatalf("expected AI suggestion without auto-grade for Team 2, got %+v", a2)
	}

	// Enable auto-approve at 90% via settings, then Team 3 submits "Amsterdm" -> should auto-grade!
	resp, _ = env.adminCli.PostForm(env.srv.URL+"/admin/settings/typesafe", url.Values{
		"model":        {"jev-latest"},
		"autoApprove":  {"1"},
		"thresholdPct": {"90"},
	})
	resp.Body.Close()

	cli3 := newNoRedirectClient(t)
	resp, _ = cli3.PostForm(env.srv.URL+"/join", url.Values{"code": {t3.Code}})
	resp.Body.Close()
	resp, _ = cli3.PostForm(env.srv.URL+"/play/answer", url.Values{"questionId": {fmt.Sprint(q.ID)}, "text": {"Amsterdm"}})
	resp.Body.Close()
	adminSSE.nextEvent(t, "answers-updated")
	adminSSE.nextEvent(t, "answers-updated")

	a3, _ := env.store.GetTeamAnswer(q.ID, t3.ID)
	if a3 == nil || a3.Grading != "correct" || a3.Points == nil || *a3.Points != 2 {
		t.Fatalf("expected TypeSafe auto-approve for Team 3, got %+v", a3)
	}
	if aiCalls != 2 {
		t.Fatalf("expected 2 TypeSafe calls (not 3, since Team 1 matched locally), got %d", aiCalls)
	}

	// Grouped view should merge Team 2 & Team 3 ("Amsterdan" and "Amsterdm") and allow one-click group grading.
	resp, _ = env.adminCli.Get(fmt.Sprintf("%s/admin/live/answers?questionId=%d&view=grouped", env.srv.URL, q.ID))
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(bodyBytes), "2x") {
		t.Fatalf("expected grouped card with 2x badge, got %s", string(bodyBytes))
	}

	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/live/grade-group", url.Values{
		"questionId": {fmt.Sprint(q.ID)},
		"answerIds":  {fmt.Sprintf("%d,%d", a2.ID, a3.ID)},
		"grading":    {"correct"},
		"points":     {"2"},
		"view":       {"grouped"},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	a2After, _ := env.store.GetTeamAnswer(q.ID, t2.ID)
	if a2After.Grading != "correct" || a2After.Points == nil || *a2After.Points != 2 {
		t.Fatalf("expected Team 2 graded correct via group action, got %+v", a2After)
	}

	// "+ Allow" adds a new accepted answer to the question.
	resp, _ = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/accept-answer/%d", env.srv.URL, q.ID), url.Values{
		"text": {"A'dam"},
		"view": {"grouped"},
	})
	resp.Body.Close()
	qRefreshed, _ := env.store.GetQuestion(q.ID)
	if len(qRefreshed.AcceptedAnswers) != 2 {
		t.Fatalf("expected 2 accepted answers after accept-answer, got %v", qRefreshed.AcceptedAnswers)
	}
}

func TestTokenAuthenticatedRESTAPI(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	// Without token configured, API returns 503.
	resp, err := http.Get(env.srv.URL + "/api/v1/rounds")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when API token not configured, got %d", resp.StatusCode)
	}

	// Generate token via admin settings.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/settings/api-token/generate", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	token, err := env.store.GetSetting("api_token")
	if err != nil || !strings.HasPrefix(token, "pq_") {
		t.Fatalf("expected generated pq_ token, got %q (err=%v)", token, err)
	}

	// Wrong token returns 401.
	req, _ := http.NewRequest(http.MethodGet, env.srv.URL+"/api/v1/rounds", nil)
	req.Header.Set("Authorization", "Bearer wrong-token")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong token, got %d", resp.StatusCode)
	}

	// Create round with inline questions via REST API.
	createPayload := `{"name":"Science","questions":[{"text":"H2O is?","maxPoints":2,"correctAnswer":"Water","acceptedAnswers":["Dihydrogen monoxide"]}]}`
	req, _ = http.NewRequest(http.MethodPost, env.srv.URL+"/api/v1/rounds", strings.NewReader(createPayload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var createdRound struct {
		ID        int64 `json:"id"`
		Questions []struct {
			ID              int64    `json:"id"`
			AcceptedAnswers []string `json:"acceptedAnswers"`
		} `json:"questions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&createdRound)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated || createdRound.ID == 0 || len(createdRound.Questions) != 1 {
		t.Fatalf("unexpected create round response: status=%d body=%+v", resp.StatusCode, createdRound)
	}

	// Batch add 2 more questions to that round.
	batchPayload := `{"questions":[{"text":"Nearest star?","maxPoints":1,"correctAnswer":"Sun"},{"text":"Speed of light?","maxPoints":3,"correctAnswer":"299792458 m/s"}]}`
	req, _ = http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/rounds/%d/questions", env.srv.URL, createdRound.ID), strings.NewReader(batchPayload))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, _ = http.DefaultClient.Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 on batch add questions, got %d", resp.StatusCode)
	}

	// List rounds verifies 3 questions total.
	req, _ = http.NewRequest(http.MethodGet, env.srv.URL+"/api/v1/rounds", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, _ = http.DefaultClient.Do(req)
	var listRes struct {
		Rounds []struct {
			ID        int64 `json:"id"`
			Questions []any `json:"questions"`
		} `json:"rounds"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&listRes)
	resp.Body.Close()
	if len(listRes.Rounds) != 1 || len(listRes.Rounds[0].Questions) != 3 {
		t.Fatalf("expected 1 round with 3 questions, got %+v", listRes)
	}
}

func TestBetweenRoundProgressDisplay(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)
	displaySSE := openSSE(t, env.adminCli, env.srv.URL+"/events/display")

	tA, _ := env.store.CreateTeam("Alpha")
	tB, _ := env.store.CreateTeam("Beta")

	r1, _ := env.store.CreateRound("Round 1")
	q1, _ := env.store.CreateQuestion(r1.ID, "Q1", 2, "A")
	r2, _ := env.store.CreateRound("Round 2")
	q2, _ := env.store.CreateQuestion(r2.ID, "Q2", 5, "B")

	// Round 1: Alpha leads 2-0.
	_ = env.store.UpsertAnswer(q1.ID, tA.ID, "A")
	aA1, _ := env.store.GetTeamAnswer(q1.ID, tA.ID)
	_, _ = env.store.GradeAnswer(aA1.ID, "correct", 2)

	// Round 2: Beta scores 5, Alpha scores 0 -> Beta overtakes Alpha (Rank 2 -> Rank 1, delta +1).
	_ = env.store.UpsertAnswer(q2.ID, tB.ID, "B")
	aB2, _ := env.store.GetTeamAnswer(q2.ID, tB.ID)
	_, _ = env.store.GradeAnswer(aB2.ID, "correct", 5)

	prog, err := env.store.GetRoundProgress(r2.ID)
	if err != nil || prog == nil || !prog.HasHistory || len(prog.Entries) != 2 {
		t.Fatalf("unexpected progress: %+v (err=%v)", prog, err)
	}
	if prog.Entries[0].TeamName != "Beta" || prog.Entries[0].CurrentRank != 1 || prog.Entries[0].RankDelta != 1 {
		t.Fatalf("expected Beta #1 with delta +1, got %+v", prog.Entries[0])
	}
	if prog.Entries[1].TeamName != "Alpha" || prog.Entries[1].CurrentRank != 2 || prog.Entries[1].RankDelta != -1 {
		t.Fatalf("expected Alpha #2 with delta -1, got %+v", prog.Entries[1])
	}

	// Host triggers Show Progress for Round 2 -> broadcast to display!
	resp, err := env.adminCli.Post(fmt.Sprintf("%s/admin/live/progress/%d", env.srv.URL, r2.ID), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	ev := displaySSE.nextEvent(t, "display-stage")
	if !strings.Contains(ev.Data, "bump-chart-svg") || !strings.Contains(ev.Data, "▲ 1") || !strings.Contains(ev.Data, "▼ 1") {
		t.Fatalf("expected bump chart and rank deltas on display SSE, got %s", ev.Data)
	}
}

func TestTeamAvatarUploadReplaceAndDelete(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	// Create team via public form.
	resp, _ := env.teamCli.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Selfie Stars"}})
	resp.Body.Close()

	// Reject non-image upload.
	var badBody bytes.Buffer
	mwBad := multipart.NewWriter(&badBody)
	pBad, _ := mwBad.CreateFormFile("file", "note.txt")
	_, _ = pBad.Write([]byte("plain text not an image"))
	mwBad.Close()

	req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/play/avatar", &badBody)
	req.Header.Set("Content-Type", mwBad.FormDataContentType())
	resp, err := env.teamCli.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-image avatar, got %d", resp.StatusCode)
	}

	// Upload valid PNG avatar.
	uploadPNG := func() string {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		hdr := make(textproto.MIMEHeader)
		hdr.Set("Content-Disposition", `form-data; name="file"; filename="selfie.png"`)
		hdr.Set("Content-Type", "image/png")
		part, _ := mw.CreatePart(hdr)
		pngBytes := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0x33}, 64)...)
		_, _ = part.Write(pngBytes)
		mw.Close()

		req, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/play/avatar", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := env.teamCli.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 uploading avatar, got %d", resp.StatusCode)
		}
		teams, _ := env.store.GetTeams()
		return teams[0].AvatarURL
	}

	avatar1 := uploadPNG()
	if !strings.HasPrefix(avatar1, "/uploads/avatar-") {
		t.Fatalf("expected /uploads/avatar-... URL, got %q", avatar1)
	}
	if _, err := os.Stat(filepath.Join(env.uploadDir, filepath.Base(avatar1))); err != nil {
		t.Fatalf("expected avatar file on disk: %v", err)
	}

	// Replacing avatar deletes the old file from disk.
	avatar2 := uploadPNG()
	if avatar2 == avatar1 {
		t.Fatalf("expected new avatar filename")
	}
	if _, err := os.Stat(filepath.Join(env.uploadDir, filepath.Base(avatar1))); !os.IsNotExist(err) {
		t.Fatalf("expected old avatar %s to be cleaned up", avatar1)
	}

	// Deleting avatar clears DB and removes file from disk.
	delReq, _ := http.NewRequest(http.MethodDelete, env.srv.URL+"/play/avatar", nil)
	resp, err = env.teamCli.Do(delReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 deleting avatar, got %d", resp.StatusCode)
	}
	teams, _ := env.store.GetTeams()
	if teams[0].AvatarURL != "" {
		t.Fatalf("expected empty avatar_url after delete, got %q", teams[0].AvatarURL)
	}
	if _, err := os.Stat(filepath.Join(env.uploadDir, filepath.Base(avatar2))); !os.IsNotExist(err) {
		t.Fatalf("expected deleted avatar %s to be removed from disk", avatar2)
	}
}

func TestUnifiedHostDashboardAndSettingsMaintenance(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	// Legacy tab URLs redirect cleanly to the unified Host Dashboard sidebar panels.
	for path, wantLoc := range map[string]string{
		"/admin":            "/admin/live",
		"/admin/teams":      "/admin/live?panel=teams",
		"/admin/scoreboard": "/admin/live?panel=standings",
	} {
		resp, err := env.adminCli.Get(env.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != wantLoc {
			t.Fatalf("%s: expected 303 -> %s, got %d -> %s", path, wantLoc, resp.StatusCode, resp.Header.Get("Location"))
		}
	}

	team, _ := env.store.CreateTeam("Quiz Masters")
	round, _ := env.store.CreateRound("Movies")
	_, _ = env.store.CreateQuestion(round.ID, "Who directed Jaws?", 1, "Steven Spielberg")

	// Host dashboard renders stage bar, round picker, grading preview, and sidebar panels.
	resp, err := env.adminCli.Get(env.srv.URL + "/admin/live?panel=teams")
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	body := string(bodyBytes)
	for _, needle := range []string{
		"live-stage-bar",
		"host-sidebar",
		"Movies",
		"Who directed Jaws?",
		team.Code,
		`data-initial-panel="teams"`,
	} {
		if !strings.Contains(body, needle) {
			t.Fatalf("expected %q in /admin/live HTML", needle)
		}
	}

	// Stage bar partial and stage reveal strip work cleanly.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/scoreboard/toggle", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	resp, err = env.adminCli.Get(env.srv.URL + "/admin/live/stage")
	if err != nil {
		t.Fatal(err)
	}
	stageBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(stageBytes), "stage-reveal-strip") {
		t.Fatalf("expected stage-reveal-strip when scoreboard is visible, got %s", string(stageBytes))
	}

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/scoreboard/reveal/next?from=stage", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	revealBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(revealBytes), "(1/1)") {
		t.Fatalf("expected (1/1) revealed count in stage reveal strip, got %s", string(revealBytes))
	}

	// Clear screen hides the scoreboard and resets reveal progress.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/clear", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	state, _ := env.store.GetQuizState()
	if state.ScoreboardVisible || state.ScoreboardRevealedCount != 0 {
		t.Fatalf("expected clear screen to hide scoreboard and reset reveal, got visible=%v revealed=%d", state.ScoreboardVisible, state.ScoreboardRevealedCount)
	}

	// Reset and Wipe triggered from Settings return the Settings flash view.
	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/reset?from=settings", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resetBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(resetBytes), "settings-flash") {
		t.Fatalf("expected settings flash after reset from settings")
	}

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/wipe?from=settings", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	wipeBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(wipeBytes), "settings-flash") {
		t.Fatalf("expected settings flash after wipe from settings")
	}
}

func TestAutoJevWithoutAnswerKeyAndResetUndoesAnswers(t *testing.T) {
	var failNext bool
	mockTS := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failNext {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("upstream error"))
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		state, _ := req["state"].(map[string]any)
		sub, _ := state["submitted_answer"].(string)

		verdict := "wrong"
		conf := 0.91
		if strings.EqualFold(strings.TrimSpace(sub), "Tirana") {
			verdict = "correct"
			conf = 0.97
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "jev-latest",
			"answers": map[string]any{
				"verdict": map[string]any{
					"type":       "choice",
					"choice":     verdict,
					"confidence": conf,
				},
			},
		})
	}))
	defer mockTS.Close()

	env := newTestEnvWithOptions(t, handler.Options{
		TypeSafeAPIKey: "ts_mock_key",
		TypeSafeURL:    mockTS.URL,
	})
	env.loginAdmin(t)
	adminSSE := openSSE(t, env.adminCli, env.srv.URL+"/events/admin")

	team, _ := env.store.CreateTeam("Quiz Team")
	r, _ := env.store.CreateRound("Geo")
	// Question has NO answer key set.
	q, _ := env.store.CreateQuestion(r.ID, "Capital of Albania?", 1, "")
	_ = env.store.StartQuestion(q.ID)

	cli := newNoRedirectClient(t)
	resp, _ := cli.PostForm(env.srv.URL+"/join", url.Values{"code": {team.Code}})
	resp.Body.Close()
	playSSE := openSSE(t, cli, env.srv.URL+"/events/play")

	// Submit answer without answer key -> Jev still runs automatically!
	resp, err := cli.PostForm(env.srv.URL+"/play/answer", url.Values{"questionId": {fmt.Sprint(q.ID)}, "text": {"Tirana"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	adminSSE.nextEvent(t, "answers-updated")
	adminSSE.nextEvent(t, "answers-updated")

	ans, _ := env.store.GetTeamAnswer(q.ID, team.ID)
	if ans == nil || ans.AISuggestion != "correct" || ans.AIConfidence == nil || *ans.AIConfidence < 0.95 {
		t.Fatalf("expected auto Jev check even without answer key, got %+v", ans)
	}

	// Answers section renders confidence percentage without an extra AI button/pill.
	resp, err = env.adminCli.Get(fmt.Sprintf("%s/admin/live/answers?questionId=%d&view=grouped", env.srv.URL, q.ID))
	if err != nil {
		t.Fatal(err)
	}
	htmlBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	html := string(htmlBytes)
	if !strings.Contains(html, "97%") {
		t.Fatalf("expected 97%% confidence badge, got %s", html)
	}

	// Failed manual re-check surfaces error notice and marks answer with AI error.
	failNext = true
	resp, err = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/ai-check/%d", env.srv.URL, q.ID), url.Values{"view": {"grouped"}})
	if err != nil {
		t.Fatal(err)
	}
	errHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(errHTML), "AI check failed") || !strings.Contains(string(errHTML), "is-error") {
		t.Fatalf("expected error notice and error badge on failed AI check, got %s", string(errHTML))
	}
	failNext = false

	// Clear answers for a single question removes answers and broadcasts clear-drafts.
	resp, err = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/clear-answers/%d", env.srv.URL, q.ID), url.Values{"view": {"grouped"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	draftEv := playSSE.nextEvent(t, "clear-drafts")
	if draftEv.Data != fmt.Sprint(q.ID) {
		t.Fatalf("expected clear-drafts for question %d, got %q", q.ID, draftEv.Data)
	}
	if aAfterClear, _ := env.store.GetTeamAnswer(q.ID, team.ID); aAfterClear != nil {
		t.Fatalf("expected answer cleared for question, got %+v", aAfterClear)
	}

	// Re-submit answer + add chat message, then Reset Quiz -> answers cleared, chat kept, drafts cleared.
	resp, _ = cli.PostForm(env.srv.URL+"/play/answer", url.Values{"questionId": {fmt.Sprint(q.ID)}, "text": {"Paris"}})
	resp.Body.Close()
	adminSSE.nextEvent(t, "answers-updated")
	adminSSE.nextEvent(t, "answers-updated")
	_, _ = env.store.CreateMessage(team.ID, "Keep this chat on reset")

	resp, err = env.adminCli.Post(env.srv.URL+"/admin/live/reset?from=settings", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	resetDraftEv := playSSE.nextEvent(t, "clear-drafts")
	if resetDraftEv.Data != "all" {
		t.Fatalf("expected clear-drafts=all on quiz reset, got %q", resetDraftEv.Data)
	}
	if aAfterReset, _ := env.store.GetTeamAnswer(q.ID, team.ID); aAfterReset != nil {
		t.Fatalf("expected Reset Quiz to undo submitted answers, still found %+v", aAfterReset)
	}
	if msgs, _ := env.store.GetRecentMessages(10); len(msgs) != 1 {
		t.Fatalf("expected Reset Quiz to preserve chat messages, got %d", len(msgs))
	}
	if qAfterReset, _ := env.store.GetQuestion(q.ID); qAfterReset.Status != "pending" {
		t.Fatalf("expected question status pending after reset, got %q", qAfterReset.Status)
	}
}

func TestLateJoinSetting(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	round, _ := env.store.CreateRound("Round 1")
	q, _ := env.store.CreateQuestion(round.ID, "Question 1", 1, "Answer")
	if err := env.store.StartQuestion(q.ID); err != nil {
		t.Fatal(err)
	}

	// Default allows new teams to join mid-quiz.
	lateCli1 := newNoRedirectClient(t)
	resp, err := lateCli1.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Latecomers"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/play" {
		t.Fatalf("expected default late join to redirect to /play, got %d (%s)", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Admin disables late join via settings.
	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/settings/quiz", url.Values{})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 saving quiz settings, got %d", resp.StatusCode)
	}

	lateCli2 := newNoRedirectClient(t)
	resp, err = lateCli2.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Blocked Team"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when late join is disabled, got %d", resp.StatusCode)
	}

	// Admin re-enables late join via settings.
	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/settings/quiz", url.Values{"allowLateJoin": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	lateCli3 := newNoRedirectClient(t)
	resp, err = lateCli3.PostForm(env.srv.URL+"/teams/create", url.Values{"name": {"Allowed Again"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/play" {
		t.Fatalf("expected 303 after re-enabling late join, got %d", resp.StatusCode)
	}
}

func TestUnselectAnswerGrading(t *testing.T) {
	env := newTestEnv(t)
	env.loginAdmin(t)

	team1, _ := env.store.CreateTeam("Team Alpha")
	team2, _ := env.store.CreateTeam("Team Beta")
	round, _ := env.store.CreateRound("Trivia")
	q, _ := env.store.CreateQuestion(round.ID, "Best city?", 2, "Amsterdam")
	_ = env.store.StartQuestion(q.ID)

	_ = env.store.UpsertAnswer(q.ID, team1.ID, "Amsterdam")
	_ = env.store.UpsertAnswer(q.ID, team2.ID, "Rotterdam")
	a1, _ := env.store.GetTeamAnswer(q.ID, team1.ID)
	a2, _ := env.store.GetTeamAnswer(q.ID, team2.ID)

	// 1. Single card: mark correct, verify active button offers clear, then clear it.
	resp, err := env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/grade/%d", env.srv.URL, a1.ID), url.Values{
		"grading": {"correct"},
		"points":  {"2"},
	})
	if err != nil {
		t.Fatal(err)
	}
	cardHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(cardHTML), "active-correct") || !strings.Contains(string(cardHTML), `&#34;grading&#34;:&#34;clear&#34;`) && !strings.Contains(string(cardHTML), `"grading":"clear"`) {
		t.Fatalf("expected active-correct button with clear hx-vals, got %s", string(cardHTML))
	}

	resp, err = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/grade/%d", env.srv.URL, a1.ID), url.Values{
		"grading": {"clear"},
	})
	if err != nil {
		t.Fatal(err)
	}
	clearedCardHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 clearing single grade, got %d", resp.StatusCode)
	}
	if strings.Contains(string(clearedCardHTML), "active-correct") || !strings.Contains(string(clearedCardHTML), "needs-grading") {
		t.Fatalf("expected ungraded card after clear, got %s", string(clearedCardHTML))
	}
	a1After, _ := env.store.GetTeamAnswer(q.ID, team1.ID)
	if a1After.Grading != "" || a1After.Points != nil {
		t.Fatalf("expected cleared grading and nil points, got %+v", a1After)
	}

	// Scoreboard should drop back to 0 points for team1.
	sb, _ := env.store.GetScoreboard()
	for _, e := range sb {
		if e.TeamID == team1.ID && e.TotalPoints != 0 {
			t.Fatalf("expected 0 points after clearing grade, got %v", e.TotalPoints)
		}
	}

	// 2. Single card: mark partial, then clear by submitting empty points string.
	resp, _ = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/grade/%d", env.srv.URL, a1.ID), url.Values{
		"grading": {"partial"},
		"points":  {"1"},
	})
	resp.Body.Close()
	resp, err = env.adminCli.PostForm(fmt.Sprintf("%s/admin/live/grade/%d", env.srv.URL, a1.ID), url.Values{
		"grading": {"partial"},
		"points":  {""},
	})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 clearing partial points with empty value, got %d", resp.StatusCode)
	}
	a1AfterPartialClear, _ := env.store.GetTeamAnswer(q.ID, team1.ID)
	if a1AfterPartialClear.Grading != "" || a1AfterPartialClear.Points != nil {
		t.Fatalf("expected empty partial points to clear grade, got %+v", a1AfterPartialClear)
	}

	// 3. Group grading: mark wrong, verify active-wrong button clears, then clear group.
	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/live/grade-group", url.Values{
		"questionId": {fmt.Sprint(q.ID)},
		"answerIds":  {fmt.Sprint(a2.ID)},
		"grading":    {"wrong"},
		"points":     {"0"},
		"view":       {"grouped"},
	})
	if err != nil {
		t.Fatal(err)
	}
	groupHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(groupHTML), "active-wrong") {
		t.Fatalf("expected active-wrong in group HTML, got %s", string(groupHTML))
	}

	resp, err = env.adminCli.PostForm(env.srv.URL+"/admin/live/grade-group", url.Values{
		"questionId": {fmt.Sprint(q.ID)},
		"answerIds":  {fmt.Sprint(a2.ID)},
		"grading":    {"clear"},
		"view":       {"grouped"},
	})
	if err != nil {
		t.Fatal(err)
	}
	clearedGroupHTML, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 clearing group grade, got %d", resp.StatusCode)
	}
	if strings.Contains(string(clearedGroupHTML), "active-wrong") {
		t.Fatalf("expected active-wrong removed after clearing group grade, got %s", string(clearedGroupHTML))
	}
	a2After, _ := env.store.GetTeamAnswer(q.ID, team2.ID)
	if a2After.Grading != "" || a2After.Points != nil {
		t.Fatalf("expected cleared group answer, got %+v", a2After)
	}
}
