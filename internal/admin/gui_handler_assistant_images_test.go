package admin

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func assistantMultipartRequest(t *testing.T, image []byte, filename string) *gin.Context {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("message", "explain this screenshot"); err != nil {
		t.Fatal(err)
	}
	if err := writer.WriteField("page", `{"path":"/gui/users","page":"users","app_id":""}`); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("images", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(image); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/gui/assistant/conversations/id/messages", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = req
	return c
}

func TestReadAssistantMessageMultipartImages(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0}, 32)...)
	req, images, status, message := readAssistantMessage(assistantMultipartRequest(t, png, "shot.png"))
	if status != 200 || message != "" {
		t.Fatalf("valid image rejected: status=%d message=%q", status, message)
	}
	if req.Message != "explain this screenshot" || req.Page.Path != "/gui/users" || len(images) != 1 || images[0].MIME != "image/png" {
		t.Fatalf("unexpected parse: req=%+v images=%d", req, len(images))
	}
}

func TestReadAssistantMessageRejectsNonImage(t *testing.T) {
	req, images, status, _ := readAssistantMessage(assistantMultipartRequest(t, []byte("<svg onload=alert(1)>"), "x.svg"))
	if status == 200 || len(images) != 0 {
		t.Fatalf("non-image accepted: status=%d images=%d req=%+v", status, len(images), req)
	}
}
