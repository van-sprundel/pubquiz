package handler

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"pubquiz/internal/db"
	"pubquiz/internal/grading"
	"pubquiz/internal/hub"
	"pubquiz/internal/i18n"
	"pubquiz/web/templates"
)

const maxUploadBytes = 50 << 20 // 50 MB

// --- Teams ---

func (h *Handler) adminTeamsPage(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/admin/live?panel=teams", http.StatusSeeOther)
}

func (h *Handler) adminTeamsPartial(w http.ResponseWriter, r *http.Request) {
	teams, err := h.store.GetTeams()
	if err != nil {
		http.Error(w, "failed to load teams", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminTeamsCard(teams, h.hub.ConnectedTeamIDs(), true))
}

func (h *Handler) adminCreateTeam(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" || len([]rune(name)) > 50 {
		http.Error(w, "invalid team name", http.StatusBadRequest)
		return
	}
	if _, err := h.store.CreateTeam(name); err != nil {
		http.Error(w, "failed to create team", http.StatusInternalServerError)
		return
	}
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "scores-updated", Data: "team-created"})
	h.adminTeamsPartial(w, r)
}

func (h *Handler) adminDeleteTeam(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid team id", http.StatusBadRequest)
		return
	}
	prevTeam, _ := h.store.GetTeamByID(id)
	if err := h.store.DeleteTeam(id); err != nil {
		http.Error(w, "failed to delete team", http.StatusInternalServerError)
		return
	}
	if prevTeam != nil && prevTeam.AvatarURL != "" {
		h.cleanupOrphanAvatar(prevTeam.AvatarURL)
	}
	h.hub.Broadcast(hub.TopicAdmin, hub.Event{Name: "scores-updated", Data: "team-deleted"})
	h.adminTeamsPartial(w, r)
}

// --- Rounds & Backup/Import ---

func (h *Handler) adminRoundsPage(w http.ResponseWriter, r *http.Request) {
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		http.Error(w, "failed to load rounds", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminRoundsPage(rounds, h.teamCount()))
}

func (h *Handler) renderRoundsContent(w http.ResponseWriter, r *http.Request, importMsg string, importErr bool) {
	rounds, err := h.store.GetRoundsWithQuestions()
	if err != nil {
		http.Error(w, "failed to load rounds", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminRoundsContent(rounds, importMsg, importErr))
}

func (h *Handler) adminExportRounds(w http.ResponseWriter, r *http.Request) {
	export, err := h.store.ExportQuiz()
	if err != nil {
		http.Error(w, "failed to export quiz", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="pubquiz-export.json"`)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(export)
}

func (h *Handler) adminImportRounds(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		h.renderRoundsContent(w, r, i18n.T(r.Context(), "admin.rounds.importError"), true)
		return
	}
	defer file.Close()

	var payload db.QuizExport
	if err := json.NewDecoder(file).Decode(&payload); err != nil || len(payload.Rounds) == 0 {
		h.renderRoundsContent(w, r, i18n.T(r.Context(), "admin.rounds.importError"), true)
		return
	}

	if err := h.store.ImportQuiz(payload); err != nil {
		h.renderRoundsContent(w, r, i18n.T(r.Context(), "admin.rounds.importError"), true)
		return
	}
	h.renderRoundsContent(w, r, i18n.T(r.Context(), "admin.rounds.importSuccess"), false)
}

func (h *Handler) adminCreateRound(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Error(w, "round name required", http.StatusBadRequest)
		return
	}
	if _, err := h.store.CreateRound(name); err != nil {
		http.Error(w, "failed to create round", http.StatusInternalServerError)
		return
	}
	h.renderRoundsContent(w, r, "", false)
}

func (h *Handler) adminRoundHeader(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	rounds, err := h.store.GetRounds()
	if err != nil {
		http.Error(w, "failed to load rounds", http.StatusInternalServerError)
		return
	}
	for _, rd := range rounds {
		if rd.ID == id {
			render(w, r, http.StatusOK, templates.AdminRoundHeader(rd, r.URL.Query().Get("edit") == "1"))
			return
		}
	}
	http.NotFound(w, r)
}

func (h *Handler) adminUpdateRound(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.FormValue("name"))
	if name == "" {
		http.Error(w, "round name required", http.StatusBadRequest)
		return
	}
	if err := h.store.UpdateRound(id, name); err != nil {
		http.Error(w, "failed to update round", http.StatusInternalServerError)
		return
	}
	render(w, r, http.StatusOK, templates.AdminRoundHeader(db.Round{ID: id, Name: name}, false))
}

func (h *Handler) adminDeleteRound(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	mediaURLs, _ := h.store.GetMediaURLsForRound(id)
	if err := h.store.DeleteRound(id); err != nil {
		http.Error(w, "failed to delete round", http.StatusInternalServerError)
		return
	}
	for _, u := range mediaURLs {
		h.cleanupOrphanMedia(u)
	}
	h.renderRoundsContent(w, r, "", false)
}

func (h *Handler) adminReorderQuestions(w http.ResponseWriter, r *http.Request) {
	roundID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || roundID <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	var body struct {
		QuestionIDs []int64 `json:"questionIds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	if err := h.store.ReorderQuestions(roundID, body.QuestionIDs); err != nil {
		http.Error(w, "failed to reorder", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- Questions & Media ---

func (h *Handler) adminCreateQuestion(w http.ResponseWriter, r *http.Request) {
	roundID, err := strconv.ParseInt(r.FormValue("roundId"), 10, 64)
	if err != nil || roundID <= 0 {
		http.Error(w, "invalid round id", http.StatusBadRequest)
		return
	}
	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		http.Error(w, "question text required", http.StatusBadRequest)
		return
	}
	pts, err := strconv.ParseFloat(r.FormValue("maxPoints"), 64)
	if err != nil || pts <= 0 {
		pts = 1
	}
	correctAnswer := strings.TrimSpace(r.FormValue("correctAnswer"))
	acceptedAnswers := grading.ParseAcceptedLines(r.FormValue("acceptedAnswers"))
	if _, err := h.store.CreateQuestion(roundID, text, pts, correctAnswer, acceptedAnswers...); err != nil {
		http.Error(w, "failed to create question", http.StatusInternalServerError)
		return
	}
	h.renderRoundsContent(w, r, "", false)
}

func (h *Handler) adminEditQuestionModal(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	q, err := h.store.GetQuestion(id)
	if err != nil || q == nil {
		http.NotFound(w, r)
		return
	}
	render(w, r, http.StatusOK, templates.AdminEditQuestionModal(*q))
}

func (h *Handler) adminUpdateQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	prevQ, _ := h.store.GetQuestion(id)

	text := strings.TrimSpace(r.FormValue("text"))
	if text == "" {
		http.Error(w, "question text required", http.StatusBadRequest)
		return
	}
	pts, err := strconv.ParseFloat(r.FormValue("maxPoints"), 64)
	if err != nil || pts <= 0 {
		pts = 1
	}
	correctAnswer := strings.TrimSpace(r.FormValue("correctAnswer"))
	acceptedAnswers := grading.ParseAcceptedLines(r.FormValue("acceptedAnswers"))
	mediaURL := strings.TrimSpace(r.FormValue("mediaUrl"))
	mediaType := strings.TrimSpace(r.FormValue("mediaType"))
	if mediaURL != "" && mediaType != "image" && mediaType != "video" && mediaType != "audio" {
		mediaURL = ""
		mediaType = ""
	}
	showMediaOnPlay := r.FormValue("showMediaOnPlay") == "1" && mediaType == "image"

	if err := h.store.UpdateQuestion(id, text, pts, correctAnswer, acceptedAnswers, mediaURL, mediaType, showMediaOnPlay); err != nil {
		http.Error(w, "failed to update question", http.StatusInternalServerError)
		return
	}
	if prevQ != nil && prevQ.MediaURL != "" && prevQ.MediaURL != mediaURL {
		h.cleanupOrphanMedia(prevQ.MediaURL)
	}
	if updatedQ, err := h.store.GetQuestion(id); err == nil && updatedQ != nil {
		h.reevaluateQuestionAnswers(prevQ, updatedQ)
	}
	h.renderRoundsContent(w, r, "", false)
}

func (h *Handler) adminDeleteQuestion(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "invalid question id", http.StatusBadRequest)
		return
	}
	prevQ, _ := h.store.GetQuestion(id)
	if err := h.store.DeleteQuestion(id); err != nil {
		http.Error(w, "failed to delete question", http.StatusInternalServerError)
		return
	}
	if prevQ != nil && prevQ.MediaURL != "" {
		h.cleanupOrphanMedia(prevQ.MediaURL)
	}
	h.renderRoundsContent(w, r, "", false)
}

func (h *Handler) adminUploadMedia(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		render(w, r, http.StatusOK, templates.AdminModalMediaSection("", "", false, "File too large (max 50MB)"))
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		render(w, r, http.StatusOK, templates.AdminModalMediaSection("", "", false, "No file provided"))
		return
	}
	defer file.Close()

	urlPath, mediaType, errMsg := h.saveUploadedFile(file, header, false)
	if errMsg != "" {
		render(w, r, http.StatusOK, templates.AdminModalMediaSection("", "", false, errMsg))
		return
	}

	render(w, r, http.StatusOK, templates.AdminModalMediaSection(urlPath, mediaType, false, ""))
}

func (h *Handler) saveUploadedFile(file multipart.File, header *multipart.FileHeader, imageOnly bool) (urlPath, mediaType, errMsg string) {
	head := make([]byte, 512)
	n, _ := file.Read(head)
	mimeType := http.DetectContentType(head[:n])
	headerMime := header.Header.Get("Content-Type")
	mediaType = classifyMedia(headerMime)
	if mediaType == "" {
		mediaType = classifyMedia(mimeType)
	}
	if imageOnly {
		if mediaType != "image" || classifyMedia(mimeType) != "image" {
			return "", "", "Unsupported file type. Upload an image (JPG, PNG, WebP, or GIF)."
		}
	} else if mediaType == "" {
		return "", "", "Unsupported file type. Upload an image, video, or audio file."
	}

	if err := os.MkdirAll(h.uploadDir, 0o755); err != nil {
		return "", "", "Failed to prepare upload directory"
	}

	ext := strings.ToLower(filepath.Ext(header.Filename))
	if ext == "" || len(ext) > 6 {
		ext = extFromMime(mimeType)
		if ext == "" {
			ext = extFromMime(headerMime)
		}
	}
	randBytes := make([]byte, 6)
	_, _ = rand.Read(randBytes)
	prefix := ""
	if imageOnly {
		prefix = "avatar-"
	}
	filename := fmt.Sprintf("%s%d-%s%s", prefix, time.Now().UnixMilli(), hex.EncodeToString(randBytes), ext)
	dstPath := filepath.Join(h.uploadDir, filename)

	dst, err := os.Create(dstPath)
	if err != nil {
		return "", "", "Failed to save file"
	}
	defer dst.Close()

	if _, err := dst.Write(head[:n]); err != nil {
		return "", "", "Failed to write file"
	}
	if _, err := io.Copy(dst, file); err != nil {
		return "", "", "Failed to write file"
	}

	return "/uploads/" + filename, mediaType, ""
}

func (h *Handler) adminClearMedia(w http.ResponseWriter, r *http.Request) {
	render(w, r, http.StatusOK, templates.AdminModalMediaSection("", "", false, ""))
}

// cleanupOrphanMedia deletes an uploaded file if no questions still reference it.
func (h *Handler) cleanupOrphanMedia(mediaURL string) {
	if !strings.HasPrefix(mediaURL, "/uploads/") {
		return
	}
	refs, err := h.store.CountMediaReferences(mediaURL)
	if err != nil || refs > 0 {
		return
	}
	name := filepath.Base(mediaURL)
	if name == "" || name == "." || name == "/" {
		return
	}
	_ = os.Remove(filepath.Join(h.uploadDir, name))
}

func (h *Handler) cleanupOrphanAvatar(avatarURL string) {
	if !strings.HasPrefix(avatarURL, "/uploads/") {
		return
	}
	refs, err := h.store.CountAvatarReferences(avatarURL)
	if err != nil || refs > 0 {
		return
	}
	name := filepath.Base(avatarURL)
	if name == "" || name == "." || name == "/" {
		return
	}
	_ = os.Remove(filepath.Join(h.uploadDir, name))
}

func classifyMedia(mimeType string) string {
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return "image"
	case strings.HasPrefix(mimeType, "video/"):
		return "video"
	case strings.HasPrefix(mimeType, "audio/"):
		return "audio"
	default:
		return ""
	}
}

func extFromMime(mimeType string) string {
	switch mimeType {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "video/mp4":
		return ".mp4"
	case "video/webm":
		return ".webm"
	case "audio/mpeg":
		return ".mp3"
	case "audio/wav":
		return ".wav"
	case "audio/ogg":
		return ".ogg"
	default:
		return ""
	}
}
