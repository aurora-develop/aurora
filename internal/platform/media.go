package platform

import (
	"fmt"
	"io"
	"net/http"
	"strings"
)

var allowedMedia = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/webp": true, "image/gif": true,
	"audio/webm": true, "audio/mpeg": true, "audio/mp4": true, "audio/ogg": true,
	"audio/wav": true, "audio/flac": true, "audio/aac": true, "audio/x-wav": true,
}

func (a *App) saveMedia(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/octet-stream") {
		bad(w, 415, "application/octet-stream لازم است.")
		return
	}
	mime := strings.ToLower(strings.TrimSpace(r.Header.Get("x-cgc-media-type")))
	if !allowedMedia[mime] {
		bad(w, 415, "نوع فایل پشتیبانی نمی‌شود.")
		return
	}
	content, err := io.ReadAll(io.LimitReader(http.MaxBytesReader(w, r.Body, 26<<20), 26<<20))
	if err != nil || len(content) == 0 {
		bad(w, 400, "فایل خالی یا بیش از حد بزرگ است.")
		return
	}
	id := "md_" + randomHex(16)
	_, err = a.db.ExecContext(r.Context(), `INSERT INTO media_objects(id,owner,mime,size,content) VALUES($1,$2,$3,$4,$5)`, id, owner(r), mime, len(content), content)
	if err != nil {
		failDB(w, err)
		return
	}
	send(w, 201, Resp{"id": id, "size": len(content), "mime": mime})
}
func (a *App) readMedia(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !strings.HasPrefix(id, "md_") || len(id) != 35 {
		bad(w, 404, "فایل پیدا نشد.")
		return
	}
	var mime string
	var content []byte
	err := a.db.QueryRowContext(r.Context(), `SELECT mime,content FROM media_objects WHERE id=$1 AND owner=$2`, id, owner(r)).Scan(&mime, &content)
	if err != nil {
		bad(w, 404, "فایل پیدا نشد.")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", id))
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content)))
	_, _ = w.Write(content)
}
