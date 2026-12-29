package handler

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"pubquiz/internal/db"
)

type apiQuestion struct {
	ID              int64    `json:"id"`
	RoundID         int64    `json:"roundId"`
	Text            string   `json:"text"`
	MaxPoints       float64  `json:"maxPoints"`
	OrderNum        int      `json:"orderNum"`
	Status          string   `json:"status"`
	CorrectAnswer   string   `json:"correctAnswer"`
	AcceptedAnswers []string `json:"acceptedAnswers"`
	MediaURL        string   `json:"mediaUrl,omitempty"`
	MediaType       string   `json:"mediaType,omitempty"`
	ShowMediaOnPlay bool     `json:"showMediaOnPlay,omitempty"`
}

type apiRound struct {
	ID        int64         `json:"id"`
	Name      string        `json:"name"`
	OrderNum  int           `json:"orderNum"`
	Questions []apiQuestion `json:"questions"`
}

func toAPIQuestion(q db.Question) apiQuestion {
	acc := q.AcceptedAnswers
	if acc == nil {
		acc = []string{}
	}
	return apiQuestion{
		ID:              q.ID,
		RoundID:         q.RoundID,
		Text:            q.Text,
		MaxPoints:       q.MaxPoints,
		OrderNum:        q.OrderNum,
		Status:          q.Status,
		CorrectAnswer:   q.CorrectAnswer,
		AcceptedAnswers: acc,
		MediaURL:        q.MediaURL,
		MediaType:       q.MediaType,
		ShowMediaOnPlay: q.ShowMediaOnPlay,
	}
}

func toAPIRound(r db.Round) apiRound {
	qs := make([]apiQuestion, 0, len(r.Questions))
	for _, q := range r.Questions {
		qs = append(qs, toAPIQuestion(q))
	}
	return apiRound{
		ID:        r.ID,
		Name:      r.Name,
		OrderNum:  r.OrderNum,
		Questions: qs,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (h *Handler) requireAPIToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		expected, _ := h.effectiveAPIToken()
		if expected == "" {
			writeAPIError(w, http.StatusServiceUnavailable, "API token is not configured. Generate one in /admin/settings or set API_TOKEN.")
			return
		}
		provided := ""
		if authHdr := r.Header.Get("Authorization"); authHdr != "" {
			if tok, ok := strings.CutPrefix(authHdr, "Bearer "); ok {
				provided = strings.TrimSpace(tok)
			} else if tok, ok := strings.CutPrefix(authHdr, "bearer "); ok {
				provided = strings.TrimSpace(tok)
			}
		}
		if provided == "" {
			provided = strings.TrimSpace(r.Header.Get("X-API-Key"))
		}
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(expected)) != 1 {
			writeAPIError(w, http.StatusUnauthorized, "invalid or missing API token")
			return
		}
		next(w, r)
	}
}

func (h *Handler) apiListRounds(w http.ResponseWriter, r *http.Request) {
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to load rounds")
		return
	}
	out := make([]apiRound, 0, len(rounds))
	for _, rd := range rounds {
		out = append(out, toAPIRound(rd))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rounds": out})
}

type apiQuestionInput struct {
	Text            string   `json:"text"`
	MaxPoints       float64  `json:"maxPoints"`
	CorrectAnswer   string   `json:"correctAnswer"`
	AcceptedAnswers []string `json:"acceptedAnswers"`
	MediaURL        string   `json:"mediaUrl"`
	MediaType       string   `json:"mediaType"`
	ShowMediaOnPlay bool     `json:"showMediaOnPlay"`
}

func (h *Handler) apiCreateRound(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	var body struct {
		Name      string             `json:"name"`
		Questions []apiQuestionInput `json:"questions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeAPIError(w, http.StatusBadRequest, "name is required")
		return
	}
	round, err := h.store.CreateRound(name)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to create round")
		return
	}
	for _, qi := range body.Questions {
		txt := strings.TrimSpace(qi.Text)
		if txt == "" {
			continue
		}
		q, err := h.store.CreateQuestion(round.ID, txt, qi.MaxPoints, strings.TrimSpace(qi.CorrectAnswer), qi.AcceptedAnswers...)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "failed to create question")
			return
		}
		if qi.MediaURL != "" && (qi.MediaType == "image" || qi.MediaType == "video" || qi.MediaType == "audio") {
			show := qi.ShowMediaOnPlay && qi.MediaType == "image"
			_ = h.store.UpdateQuestion(q.ID, q.Text, q.MaxPoints, q.CorrectAnswer, q.AcceptedAnswers, qi.MediaURL, qi.MediaType, show)
			if refreshed, err := h.store.GetQuestion(q.ID); err == nil && refreshed != nil {
				q = *refreshed
			}
		}
		round.Questions = append(round.Questions, q)
	}
	writeJSON(w, http.StatusCreated, toAPIRound(round))
}

func (h *Handler) apiUpdateRound(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid round id")
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}
	name := strings.TrimSpace(body.Name)
	if name == "" {
		writeAPIError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := h.store.UpdateRound(id, name); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to update round")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name})
}

func (h *Handler) apiDeleteRound(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid round id")
		return
	}
	mediaURLs, _ := h.store.GetMediaURLsForRound(id)
	if err := h.store.DeleteRound(id); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to delete round")
		return
	}
	for _, u := range mediaURLs {
		h.cleanupOrphanMedia(u)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) apiCreateQuestions(w http.ResponseWriter, r *http.Request) {
	roundID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || roundID <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid round id")
		return
	}
	rv, err := h.store.GetRoundView(roundID)
	if err != nil || rv == nil {
		writeAPIError(w, http.StatusNotFound, "round not found")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	// Support either batch {"questions": [...]} or a single question object.
	if qRaw, hasBatch := raw["questions"]; hasBatch {
		var inputs []apiQuestionInput
		if err := json.Unmarshal(qRaw, &inputs); err != nil || len(inputs) == 0 {
			writeAPIError(w, http.StatusBadRequest, "questions must be a non-empty array")
			return
		}
		created := make([]apiQuestion, 0, len(inputs))
		for _, qi := range inputs {
			txt := strings.TrimSpace(qi.Text)
			if txt == "" {
				continue
			}
			q, err := h.store.CreateQuestion(roundID, txt, qi.MaxPoints, strings.TrimSpace(qi.CorrectAnswer), qi.AcceptedAnswers...)
			if err != nil {
				writeAPIError(w, http.StatusInternalServerError, "failed to create question")
				return
			}
			if qi.MediaURL != "" && (qi.MediaType == "image" || qi.MediaType == "video" || qi.MediaType == "audio") {
				show := qi.ShowMediaOnPlay && qi.MediaType == "image"
				_ = h.store.UpdateQuestion(q.ID, q.Text, q.MaxPoints, q.CorrectAnswer, q.AcceptedAnswers, qi.MediaURL, qi.MediaType, show)
				if refreshed, err := h.store.GetQuestion(q.ID); err == nil && refreshed != nil {
					q = *refreshed
				}
			}
			created = append(created, toAPIQuestion(q))
		}
		writeJSON(w, http.StatusCreated, map[string]any{"questions": created})
		return
	}

	reEncoded, _ := json.Marshal(raw)
	var qi apiQuestionInput
	if err := json.Unmarshal(reEncoded, &qi); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid question payload")
		return
	}
	txt := strings.TrimSpace(qi.Text)
	if txt == "" {
		writeAPIError(w, http.StatusBadRequest, "text is required")
		return
	}
	q, err := h.store.CreateQuestion(roundID, txt, qi.MaxPoints, strings.TrimSpace(qi.CorrectAnswer), qi.AcceptedAnswers...)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to create question")
		return
	}
	if qi.MediaURL != "" && (qi.MediaType == "image" || qi.MediaType == "video" || qi.MediaType == "audio") {
		show := qi.ShowMediaOnPlay && qi.MediaType == "image"
		_ = h.store.UpdateQuestion(q.ID, q.Text, q.MaxPoints, q.CorrectAnswer, q.AcceptedAnswers, qi.MediaURL, qi.MediaType, show)
		if refreshed, err := h.store.GetQuestion(q.ID); err == nil && refreshed != nil {
			q = *refreshed
		}
	}
	writeJSON(w, http.StatusCreated, toAPIQuestion(q))
}

func (h *Handler) apiUpdateQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid question id")
		return
	}
	existing, err := h.store.GetQuestion(id)
	if err != nil || existing == nil {
		writeAPIError(w, http.StatusNotFound, "question not found")
		return
	}

	var patch struct {
		Text            *string   `json:"text"`
		MaxPoints       *float64  `json:"maxPoints"`
		CorrectAnswer   *string   `json:"correctAnswer"`
		AcceptedAnswers *[]string `json:"acceptedAnswers"`
		MediaURL        *string   `json:"mediaUrl"`
		MediaType       *string   `json:"mediaType"`
		ShowMediaOnPlay *bool     `json:"showMediaOnPlay"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid JSON payload")
		return
	}

	text := existing.Text
	if patch.Text != nil {
		text = strings.TrimSpace(*patch.Text)
	}
	if text == "" {
		writeAPIError(w, http.StatusBadRequest, "text cannot be empty")
		return
	}
	maxPts := existing.MaxPoints
	if patch.MaxPoints != nil && *patch.MaxPoints > 0 {
		maxPts = *patch.MaxPoints
	}
	correctAnswer := existing.CorrectAnswer
	if patch.CorrectAnswer != nil {
		correctAnswer = strings.TrimSpace(*patch.CorrectAnswer)
	}
	accepted := existing.AcceptedAnswers
	if patch.AcceptedAnswers != nil {
		accepted = *patch.AcceptedAnswers
	}
	mediaURL := existing.MediaURL
	mediaType := existing.MediaType
	if patch.MediaURL != nil {
		mediaURL = strings.TrimSpace(*patch.MediaURL)
	}
	if patch.MediaType != nil {
		mediaType = strings.TrimSpace(*patch.MediaType)
	}
	if mediaURL != "" && mediaType != "image" && mediaType != "video" && mediaType != "audio" {
		mediaURL = ""
		mediaType = ""
	}
	showMedia := existing.ShowMediaOnPlay
	if patch.ShowMediaOnPlay != nil {
		showMedia = *patch.ShowMediaOnPlay
	}
	showMedia = showMedia && mediaType == "image"

	if err := h.store.UpdateQuestion(id, text, maxPts, correctAnswer, accepted, mediaURL, mediaType, showMedia); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to update question")
		return
	}
	if existing.MediaURL != "" && existing.MediaURL != mediaURL {
		h.cleanupOrphanMedia(existing.MediaURL)
	}

	updated, _ := h.store.GetQuestion(id)
	h.reevaluateQuestionAnswers(existing, updated)
	writeJSON(w, http.StatusOK, toAPIQuestion(*updated))
}

func (h *Handler) apiDeleteQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid question id")
		return
	}
	existing, _ := h.store.GetQuestion(id)
	if err := h.store.DeleteQuestion(id); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to delete question")
		return
	}
	if existing != nil && existing.MediaURL != "" {
		h.cleanupOrphanMedia(existing.MediaURL)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) apiImportQuiz(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	var payload db.QuizExport
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || len(payload.Rounds) == 0 {
		writeAPIError(w, http.StatusBadRequest, "invalid quiz JSON: expected {\"rounds\": [...]}")
		return
	}
	if err := h.store.ImportQuiz(payload); err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to import quiz")
		return
	}
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "imported but failed to list rounds")
		return
	}
	out := make([]apiRound, 0, len(rounds))
	for _, rd := range rounds {
		out = append(out, toAPIRound(rd))
	}
	writeJSON(w, http.StatusCreated, map[string]any{"rounds": out})
}

func (h *Handler) apiExportQuiz(w http.ResponseWriter, r *http.Request) {
	export, err := h.store.ExportQuiz()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "failed to export quiz")
		return
	}
	writeJSON(w, http.StatusOK, export)
}

func (h *Handler) apiUploadMedia(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		writeAPIError(w, http.StatusBadRequest, "file too large (max 50MB)")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "missing multipart field 'file'")
		return
	}
	defer file.Close()

	urlPath, mediaType, errMsg := h.saveUploadedFile(file, header, false)
	if errMsg != "" {
		writeAPIError(w, http.StatusBadRequest, errMsg)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{
		"mediaUrl":  urlPath,
		"mediaType": mediaType,
	})
}
