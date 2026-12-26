package admin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/gjovanovicst/auth_api/internal/ai"
	"github.com/gjovanovicst/auth_api/internal/assistant"
)

const assistantRequestMaxBytes = 24 << 20

// readAssistantMessage accepts the existing JSON request and a multipart form with up to
// three validated images. It returns an HTTP status and a safe user-facing message on error.
func readAssistantMessage(c *gin.Context) (assistantMessageRequest, []ai.ImageAttachment, int, string) {
	var req assistantMessageRequest
	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	if !strings.HasPrefix(contentType, "multipart/form-data") {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			return req, nil, http.StatusRequestEntityTooLarge, "Request body is too large"
		}
		if err := json.Unmarshal(body, &req); err != nil {
			return req, nil, http.StatusBadRequest, "Invalid request body"
		}
		return req, nil, http.StatusOK, ""
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, assistantRequestMaxBytes)
	if err := c.Request.ParseMultipartForm(assistantRequestMaxBytes); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return req, nil, http.StatusRequestEntityTooLarge, "Request body is too large"
		}
		return req, nil, http.StatusBadRequest, "Invalid multipart request"
	}
	if c.Request.MultipartForm != nil {
		defer c.Request.MultipartForm.RemoveAll()
	}
	req.Message = c.PostForm("message")
	if rawPage := strings.TrimSpace(c.PostForm("page")); rawPage != "" {
		if err := json.Unmarshal([]byte(rawPage), &req.Page); err != nil {
			return req, nil, http.StatusBadRequest, "Invalid page context"
		}
	}
	files := c.Request.MultipartForm.File["images"]
	if len(files) > assistant.MaxImagesPerMessage {
		return req, nil, http.StatusBadRequest, "Too many images (max 3)"
	}
	total := 0
	images := make([]ai.ImageAttachment, 0, len(files))
	for _, fileHeader := range files {
		if fileHeader.Size > assistant.MaxImageBytes {
			return req, nil, http.StatusRequestEntityTooLarge, "Image is too large (max 5 MB)"
		}
		file, err := fileHeader.Open()
		if err != nil {
			return req, nil, http.StatusBadRequest, "Image could not be read"
		}
		data, readErr := io.ReadAll(io.LimitReader(file, assistant.MaxImageBytes+1))
		_ = file.Close()
		if readErr != nil {
			return req, nil, http.StatusBadRequest, "Image could not be read"
		}
		if len(data) == 0 {
			return req, nil, http.StatusBadRequest, "Image is empty"
		}
		if len(data) > assistant.MaxImageBytes {
			return req, nil, http.StatusRequestEntityTooLarge, "Image is too large (max 5 MB)"
		}
		mime := http.DetectContentType(data)
		if len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			mime = "image/webp"
		}
		if !assistant.AllowedImageMIME(mime) {
			return req, nil, http.StatusBadRequest, "Only PNG, JPEG and WebP images are supported"
		}
		total += len(data)
		if total > assistant.MaxTotalImageBytes {
			return req, nil, http.StatusRequestEntityTooLarge, "Images are too large in total (max 10 MB)"
		}
		images = append(images, ai.ImageAttachment{MIME: mime, Data: data})
	}
	return req, images, http.StatusOK, ""
}
