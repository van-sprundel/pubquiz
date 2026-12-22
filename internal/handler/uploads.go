package handler

import (
	"net/http"
	"os"
	"path/filepath"
)

func (h *Handler) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := filepath.Base(r.PathValue("filename"))
	if name == "." || name == "/" || name == "" {
		http.NotFound(w, r)
		return
	}

	fullPath := filepath.Join(h.uploadDir, name)
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("Cache-Control", "public, max-age=31536000")
	// http.ServeFile automatically supports Range headers (seeking in video/audio),
	// Last-Modified/ETag, and MIME sniffing.
	http.ServeFile(w, r, fullPath)
}
