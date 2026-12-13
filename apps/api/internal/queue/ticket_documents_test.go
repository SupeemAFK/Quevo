package queue

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestJoinQueueWithDocumentsRejectsBatchAboveTotalLimit(t *testing.T) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	pdf := make([]byte, 10<<20)
	copy(pdf, "%PDF-1.7")
	for _, size := range []int{len(pdf), len(pdf), len(pdf), 9} {
		part, err := writer.CreateFormFile("documents", "test.pdf")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(pdf[:size]); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if body.Len() > maxDocumentRequest {
		t.Fatal("test must exercise the file-size sum below the multipart request limit")
	}

	response := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(response)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/", &body)
	ctx.Request.Header.Set("Content-Type", writer.FormDataContentType())
	Handler{}.joinQueueWithDocuments(ctx)

	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize batch response = %d %s; want 413", response.Code, response.Body.String())
	}
	if !bytes.Contains(response.Body.Bytes(), []byte(documentBatchTooLargeMessage)) {
		t.Fatalf("response did not explain the total size limit: %s", response.Body.String())
	}
}
