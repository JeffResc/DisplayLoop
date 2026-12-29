package handler

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/JeffResc/DisplayLoop/internal/db"
)

// maxUploadBytes is the largest media upload request accepted.
const maxUploadBytes = 500 << 20

// parseUpload parses a multipart form of at most maxUploadBytes. On failure it
// sends the error response and returns false.
func (a *App) parseUpload(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	// Parts beyond 32 MB are buffered on disk instead of in memory.
	err := r.ParseMultipartForm(32 << 20)
	if err == nil {
		return true
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		a.respondError(w, http.StatusRequestEntityTooLarge, "upload exceeds the 500 MB limit")
		return false
	}
	a.respondError(w, http.StatusBadRequest, "failed to parse upload")
	return false
}

// HandleUpload processes a new media file upload for a screen.
func (a *App) HandleUpload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := screenIDFromURL(r)

	if _, err := db.GetScreen(ctx, a.DB, id); err != nil {
		a.respondError(w, http.StatusNotFound, "screen not found")
		return
	}

	if !a.parseUpload(w, r) {
		return
	}

	file, header, err := r.FormFile("media")
	if err != nil {
		a.respondError(w, http.StatusBadRequest, "no file provided")
		return
	}
	defer file.Close()

	mediaType, err := detectMediaType(header.Filename)
	if err != nil {
		a.respondError(w, http.StatusBadRequest, err.Error())
		return
	}

	if mediaType == "video" {
		// VLC detects playlists by content, and would open the URLs and files
		// that a playlist named .mp4 lists.
		head := make([]byte, 16)
		n, err := file.ReadAt(head, 0)
		if err != nil && !errors.Is(err, io.EOF) {
			a.respondError(w, http.StatusInternalServerError, "failed to read file")
			return
		}
		if !hasVideoSignature(head[:n]) {
			a.respondError(w, http.StatusBadRequest, "file content is not a supported video format")
			return
		}
	}

	// Build destination path.
	ext := strings.ToLower(filepath.Ext(header.Filename))
	storedFilename := uuid.New().String() + ext
	destDir := filepath.Join(a.UploadsDir, itoa(id), "content")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		a.respondError(w, http.StatusInternalServerError, "failed to create upload directory")
		return
	}
	destPath := filepath.Join(destDir, storedFilename)

	out, err := os.Create(destPath)
	if err != nil {
		a.respondError(w, http.StatusInternalServerError, "failed to create file")
		return
	}
	written, err := io.Copy(out, file)
	out.Close()
	if err != nil {
		_ = os.Remove(destPath)
		a.respondError(w, http.StatusInternalServerError, "failed to write file")
		return
	}

	// Record in DB.
	mediaID, err := db.InsertMedia(ctx, a.DB, db.Media{
		ScreenID:     id,
		Filename:     storedFilename,
		OriginalName: header.Filename,
		MediaType:    mediaType,
		FileSize:     written,
	})
	if err != nil {
		_ = os.Remove(destPath)
		a.respondError(w, http.StatusInternalServerError, "failed to record media")
		return
	}

	// Update active content, recording previous for rollback.
	prevState, _ := db.GetScreenState(ctx, a.DB, id)
	mid := int(mediaID)
	if err := db.SetScreenMedia(ctx, a.DB, id, &mid); err != nil {
		a.respondError(w, http.StatusInternalServerError, "failed to update screen state")
		return
	}

	var prevMediaID *int
	if prevState != nil {
		prevMediaID = prevState.MediaID
	}
	_ = db.InsertAuditLog(ctx, a.DB, id, "content_uploaded", &mid, prevMediaID, header.Filename)

	// Trigger playback immediately.
	a.Scheduler.Evaluate(ctx)

	a.redirect(w, r, "/screens/"+itoa(id))
}

// HandleMediaServe serves an uploaded media file (for image thumbnails etc.).
func (a *App) HandleMediaServe(w http.ResponseWriter, r *http.Request) {
	screenID := screenIDFromURL(r)
	filename := filepath.Base(chi.URLParam(r, "filename"))

	// Prevent path traversal.
	if strings.Contains(filename, "..") || strings.Contains(filename, "/") {
		http.NotFound(w, r)
		return
	}

	filePath := filepath.Join(a.UploadsDir, itoa(screenID), "content", filename)
	http.ServeFile(w, r, filePath)
}

// saveOffHoursImage saves an off-hours image upload and returns its path.
func saveOffHoursImage(uploadsDir string, screenID int, originalName string, src io.Reader) (string, error) {
	ext := strings.ToLower(filepath.Ext(originalName))
	storedFilename := uuid.New().String() + ext
	destDir := filepath.Join(uploadsDir, itoa(screenID), "offhours")
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", fmt.Errorf("mkdir: %w", err)
	}
	destPath := filepath.Join(destDir, storedFilename)
	out, err := os.Create(destPath)
	if err != nil {
		return "", fmt.Errorf("create: %w", err)
	}
	defer out.Close()
	if _, err := io.Copy(out, src); err != nil {
		_ = os.Remove(destPath)
		return "", fmt.Errorf("write: %w", err)
	}
	return destPath, nil
}

// asfHeader is the GUID that starts every ASF (WMV) file.
var asfHeader = []byte("\x30\x26\xb2\x75\x8e\x66\xcf\x11\xa6\xd9\x00\xaa\x00\x62\xce\x6c")

// hasVideoSignature reports whether head, the first 16 bytes of a file, starts
// a container of one of the video types that detectMediaType accepts. The
// container does not have to match the extension, because VLC ignores that too.
func hasVideoSignature(head []byte) bool {
	switch {
	case bytes.HasPrefix(head, []byte("\x1a\x45\xdf\xa3")), // mkv, webm
		bytes.HasPrefix(head, []byte("FLV\x01")),
		bytes.HasPrefix(head, asfHeader):
		return true
	case len(head) < 12:
		return false
	case bytes.HasPrefix(head, []byte("RIFF")):
		return string(head[8:12]) == "AVI "
	}
	switch string(head[4:8]) {
	case "ftyp", "moov", "mdat", "wide", "free", "skip", "pnot": // mp4, m4v, mov
		return true
	}
	return false
}

func detectMediaType(filename string) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".bmp", ".webp":
		return "image", nil
	case ".mp4", ".mkv", ".avi", ".mov", ".wmv", ".flv", ".webm", ".m4v":
		return "video", nil
	}
	return "", fmt.Errorf("unsupported file type: %s", ext)
}
