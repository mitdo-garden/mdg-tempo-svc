package handlers

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/mitdo-garden/mdg-tempo-svc/internal/httperr"
	"github.com/mitdo-garden/mdg-tempo-svc/internal/models"
)

func (h *Handler) uploadTempoMediaFile(c fiber.Ctx, userID, tempoID, kind string, file *multipart.FileHeader, title string) (*models.Media, error) {
	if file == nil {
		return nil, httperr.Write(c, fiber.StatusBadRequest, "bad_request", "file is required.")
	}
	if file.Size <= 0 {
		return nil, httperr.Write(c, fiber.StatusBadRequest, "bad_request", "File is empty.")
	}
	if h.cfg.MediaUploadMaxBytes > 0 && file.Size > h.cfg.MediaUploadMaxBytes {
		return nil, httperr.Write(c, fiber.StatusBadRequest, "bad_request", fmt.Sprintf("File is too large. Max size is %d bytes.", h.cfg.MediaUploadMaxBytes))
	}

	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(file.Filename)))
	sniffedType, fileReader, err := readFileForUpload(file)
	if err != nil {
		logInternal(h.logger, c, "open upload failed", err)
		return nil, httperr.Write(c, fiber.StatusBadRequest, "bad_request", "Invalid upload file.")
	}
	defer fileReader.Close()

	if !h.allowedUploadKind(kind, sniffedType, ext) {
		return nil, httperr.Write(c, fiber.StatusBadRequest, "unsupported_media_type", "Unsupported file type for selected media kind.")
	}

	objectKey := h.mediaObjectKey(userID, ext, time.Now().UTC())
	if err := h.mediaStorage.PutObject(c.Context(), objectKey, sniffedType, fileReader, file.Size); err != nil {
		logInternal(h.logger, c, "upload media object failed", err)
		return nil, httperr.Write(c, fiber.StatusInternalServerError, "server", "Request failed.")
	}

	order, err := h.media.NextSortOrder(c.Context(), tempoID)
	if err != nil {
		logInternal(h.logger, c, "media sort order failed", err)
		return nil, httperr.Write(c, fiber.StatusInternalServerError, "server", "Request failed.")
	}

	if title == "" {
		title = strings.TrimSpace(file.Filename)
	}

	return &models.Media{
		ID:        uuid.NewString(),
		TempoID:   tempoID,
		Kind:      kind,
		Source:    models.MediaSourceUpload,
		URL:       "",
		ObjectKey: objectKey,
		FileName:  strings.TrimSpace(file.Filename),
		MimeType:  sniffedType,
		SizeBytes: file.Size,
		Title:     title,
		SortOrder: order,
	}, nil
}

func readFileForUpload(file *multipart.FileHeader) (string, multipart.File, error) {
	src, err := file.Open()
	if err != nil {
		return "", nil, err
	}

	header := make([]byte, 512)
	n, readErr := src.Read(header)
	if readErr != nil && readErr != io.EOF {
		_ = src.Close()
		return "", nil, readErr
	}
	if _, seekErr := src.Seek(0, io.SeekStart); seekErr != nil {
		_ = src.Close()
		return "", nil, seekErr
	}
	if n <= 0 {
		_ = src.Close()
		return "", nil, io.EOF
	}
	return strings.ToLower(http.DetectContentType(header[:n])), src, nil
}

func (h *Handler) mediaObjectKey(userID, ext string, now time.Time) string {
	y, m, d := now.Date()
	name := uuid.NewString()
	if ext != "" {
		name += ext
	}
	key := strings.Trim(strings.TrimSpace(userID), "/") + "/" + strconv.Itoa(y) + "/" + fmt.Sprintf("%02d/%02d/", int(m), d) + name
	return key
}

func (h *Handler) allowedUploadKind(kind, mimeType, ext string) bool {
	kind = strings.ToLower(strings.TrimSpace(kind))
	mimeType = strings.ToLower(strings.TrimSpace(mimeType))
	ext = strings.ToLower(strings.TrimSpace(ext))
	allowedMIMEs := h.allowedMIMEs(kind)
	allowedExts := h.allowedExts(kind)
	if len(allowedMIMEs) > 0 && !containsFold(allowedMIMEs, mimeType) {
		return false
	}
	if len(allowedExts) > 0 && !containsFold(allowedExts, ext) {
		return false
	}
	return true
}

func (h *Handler) allowedMIMEs(kind string) []string {
	switch kind {
	case models.MediaImage:
		return h.cfg.MediaImageMIMEs
	case models.MediaAudio:
		return h.cfg.MediaAudioMIMEs
	case models.MediaVideo:
		return h.cfg.MediaVideoMIMEs
	case models.MediaFile:
		return h.cfg.MediaFileMIMEs
	default:
		return nil
	}
}

func (h *Handler) allowedExts(kind string) []string {
	switch kind {
	case models.MediaImage:
		return h.cfg.MediaImageExts
	case models.MediaAudio:
		return h.cfg.MediaAudioExts
	case models.MediaVideo:
		return h.cfg.MediaVideoExts
	case models.MediaFile:
		return h.cfg.MediaFileExts
	default:
		return nil
	}
}

func containsFold(values []string, target string) bool {
	for _, v := range values {
		if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func (h *Handler) mediaDTO(c fiber.Ctx, tempoID string, media *models.Media) models.MediaDTO {
	dto := media.ToDTO()
	if media.IsUpload() {
		dto.URL = h.mediaFileURL(c, tempoID, media.ID)
	}
	return dto
}

func (h *Handler) mediaDTOs(c fiber.Ctx, tempoID string, media []models.Media) []models.MediaDTO {
	out := make([]models.MediaDTO, 0, len(media))
	for i := range media {
		m := media[i]
		out = append(out, h.mediaDTO(c, tempoID, &m))
	}
	return out
}

func (h *Handler) mediaFileURL(c fiber.Ctx, tempoID, mediaID string) string {
	path := "/tempos/" + tempoID + "/media/" + mediaID + "/file"
	base := strings.TrimRight(c.BaseURL(), "/")
	if base == "" {
		return path
	}
	return base + path
}

// GetMediaFile — GET /tempos/:id/media/:mediaId/file
func (h *Handler) GetMediaFile(c fiber.Ctx) error {
	uid, err := userID(c)
	if err != nil {
		return err
	}
	tempoID := c.Params("id")
	mediaID := c.Params("mediaId")
	h.logOp(c, "get_media_file", "", "tempo_id", tempoID, "media_id", mediaID)

	if _, err := h.tempos.FindByID(c.Context(), uid, tempoID); err != nil {
		return mapRepoErr(c, err, fmt.Sprintf("Tempo %s was not found.", tempoID))
	}
	m, err := h.media.Find(c.Context(), tempoID, mediaID)
	if err != nil {
		return mapRepoErr(c, err, fmt.Sprintf("Media %s was not found.", mediaID))
	}
	if !m.IsUpload() {
		return httperr.Write(c, fiber.StatusNotFound, "not_found", fmt.Sprintf("Media %s was not found.", mediaID))
	}
	if h.mediaStorage == nil || !h.mediaStorage.Enabled() {
		return httperr.Write(c, fiber.StatusServiceUnavailable, "service_unavailable", "File storage is not configured.")
	}

	obj, err := h.mediaStorage.GetObject(c.Context(), m.ObjectKey)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "nosuchkey") {
			return httperr.Write(c, fiber.StatusNotFound, "not_found", fmt.Sprintf("Media %s was not found.", mediaID))
		}
		logInternal(h.logger, c, "get media object failed", err)
		return httperr.Write(c, fiber.StatusInternalServerError, "server", "Request failed.")
	}
	defer obj.Body.Close()

	contentType := strings.TrimSpace(m.MimeType)
	if contentType == "" && obj.ContentType != nil {
		contentType = strings.TrimSpace(*obj.ContentType)
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	dispositionType := "inline"
	if m.Kind == models.MediaFile {
		dispositionType = "attachment"
	}
	filename := strings.TrimSpace(m.FileName)
	if filename == "" {
		filename = strings.TrimSpace(m.Title)
	}
	if filename != "" {
		c.Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, dispositionType, strings.ReplaceAll(filename, "\"", "")))
	}
	c.Set("Content-Type", contentType)
	c.Set("Cache-Control", "private, max-age=60")

	size := m.SizeBytes
	if obj.ContentLength != nil && *obj.ContentLength > 0 {
		size = *obj.ContentLength
	}

	h.logOK(c, "get_media_file", "", "tempo_id", tempoID, "media_id", mediaID, "kind", m.Kind)
	if size > 0 {
		return c.SendStream(obj.Body, int(size))
	}
	return c.SendStream(obj.Body)
}
