package queue

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"example.com/quevo/apps/api/internal/auth"
	"example.com/quevo/apps/api/internal/platform/objectstorage"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	maxTicketDocuments          = 5
	maxTicketDocumentBytes      = objectstorage.MaxTicketDocumentBytes
	maxTotalTicketDocumentBytes = 30 << 20
	maxDocumentRequest          = maxTotalTicketDocumentBytes + (128 << 10)
)

var (
	errDocumentsRequired = errors.New("attach at least one supporting document to join this service")
	errDocumentsDisabled = errors.New("this service does not accept supporting documents")
)

const invalidDocumentMessage = "Choose up to five PDF, PNG, or JPG files of at most 10 MiB each."
const documentBatchTooLargeMessage = "Supporting documents must total 30 MiB or less."

var errInvalidDocument = errors.New("invalid supporting document")

type ticketDocumentUpload struct {
	fileName  string
	mediaType string
	content   []byte
	open      func() (io.ReadCloser, error)
}

type TicketDocument struct {
	ID        string `json:"id" binding:"required"`
	FileName  string `json:"fileName" binding:"required"`
	MediaType string `json:"mediaType" binding:"required"`
}

type TicketDocumentsResponse struct {
	Items []TicketDocument `json:"items" binding:"required"`
}

type storedTicketDocument struct {
	TicketDocument
	Content          []byte
	StorageObjectKey sql.NullString
	ByteSize         int64
	SHA256           string
}

// @Summary Join a queue with supporting documents
// @Description Stores up to five private PDF, PNG, or JPG files (10 MiB each, 30 MiB total) and creates the ticket with their metadata. A customer may have only one active ticket across Quevo. If ticket creation fails, uploaded objects are removed.
// @ID postCustomerTicketWithDocuments
// @Tags tickets
// @Accept mpfd
// @Produce json
// @Param branchId path string true "Branch ID" format(uuid)
// @Param serviceId path string true "Service ID" format(uuid)
// @Param request formData string false "JSON-encoded queue selection and request answers"
// @Param documents formData []file true "Supporting documents"
// @Security BearerAuth
// @Success 201 {object} TicketResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 403 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 409 {object} QueueErrorResponse
// @Failure 413 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /branches/{branchId}/services/{serviceId}/tickets/with-documents [post]
func (h Handler) joinQueueWithDocuments(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxDocumentRequest)
	if err := c.Request.ParseMultipartForm(2 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeQueueError(c, http.StatusRequestEntityTooLarge, "invalid_ticket_documents", documentBatchTooLargeMessage)
			return
		}
		writeQueueError(c, http.StatusBadRequest, "invalid_ticket_documents", invalidDocumentMessage)
		return
	}
	form := c.Request.MultipartForm
	defer func() { _ = form.RemoveAll() }()
	var req JoinQueueRequest
	if values := form.Value["request"]; len(values) > 0 {
		if len(values) != 1 || len(values[0]) > 64<<10 || json.Unmarshal([]byte(values[0]), &req) != nil {
			writeQueueError(c, http.StatusBadRequest, "invalid_request", "Provide valid queue and request form details")
			return
		}
	}
	files := form.File["documents"]
	if len(files) == 0 || len(files) > maxTicketDocuments || len(form.File) > 1 {
		writeQueueError(c, http.StatusBadRequest, "invalid_ticket_documents", invalidDocumentMessage)
		return
	}
	documents := make([]ticketDocumentUpload, 0, len(files))
	var totalBytes int64
	for _, file := range files {
		totalBytes += file.Size
		if totalBytes > maxTotalTicketDocumentBytes {
			writeQueueError(c, http.StatusRequestEntityTooLarge, "invalid_ticket_documents", documentBatchTooLargeMessage)
			return
		}
		document, err := readDocumentUpload(file)
		if err != nil {
			writeQueueError(c, http.StatusBadRequest, "invalid_ticket_documents", invalidDocumentMessage)
			return
		}
		documents = append(documents, document)
	}
	h.createWaitingTicket(c, req, documents)
}

func readDocumentUpload(header *multipart.FileHeader) (ticketDocumentUpload, error) {
	name := strings.TrimSpace(header.Filename)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) > 180 || strings.ContainsAny(name, `/\`) || strings.ContainsFunc(name, unicode.IsControl) || header.Size < 1 || header.Size > maxTicketDocumentBytes {
		return ticketDocumentUpload{}, errInvalidDocument
	}
	file, err := header.Open()
	if err != nil {
		return ticketDocumentUpload{}, err
	}
	var sample [512]byte
	n, readErr := io.ReadFull(file, sample[:])
	closeErr := file.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) && !errors.Is(readErr, io.ErrUnexpectedEOF) {
		return ticketDocumentUpload{}, errInvalidDocument
	}
	if closeErr != nil || n == 0 {
		return ticketDocumentUpload{}, errInvalidDocument
	}
	mediaType := http.DetectContentType(sample[:n])
	var validType bool
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		validType = mediaType == "application/pdf"
	case ".jpg", ".jpeg":
		validType = mediaType == "image/jpeg"
	case ".png":
		validType = mediaType == "image/png"
	}
	if !validType {
		return ticketDocumentUpload{}, errInvalidDocument
	}
	return ticketDocumentUpload{
		fileName:  name,
		mediaType: mediaType,
		open:      func() (io.ReadCloser, error) { return header.Open() },
	}, nil
}

func (u ticketDocumentUpload) openContent() (io.ReadCloser, error) {
	if u.open != nil {
		return u.open()
	}
	return io.NopCloser(bytes.NewReader(u.content)), nil
}

// Document bytes are available to the owner, an assigned operator handling the
// ticket, or a manager of its branch. Broader queue access is for ticket status.
func ticketsWithDocumentAccess(db *gorm.DB, actorID, ticketID string) *gorm.DB {
	return db.Table("tickets t").Joins("JOIN users u ON u.id = ?", actorID).
		Where(`t.id = ? AND (
			(u.role = 'CUSTOMER' AND t.customer_id = u.id)
			OR (u.role = 'OPERATOR' AND t.assigned_operator_id = u.id AND t.status IN ('PENDING', 'OPERATING'))
			OR (u.role = 'BRANCH_MANAGER' AND EXISTS (
				SELECT 1 FROM branch_managers bm WHERE bm.manager_id = u.id AND bm.branch_id = t.branch_id
			))
		)`, ticketID)
}

func (r *Repository) listDocuments(ctx context.Context, actorID, ticketID string) ([]TicketDocument, error) {
	items := []TicketDocument{}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var allowed int64
		if err := ticketsWithDocumentAccess(tx, actorID, ticketID).Count(&allowed).Error; err != nil {
			return err
		}
		if allowed == 0 {
			return ErrTicketNotFound
		}
		return tx.Table("ticket_documents").Select("id::text AS id, file_name, media_type").
			Where("ticket_id = ?", ticketID).Order("file_name, id").Scan(&items).Error
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	return items, err
}

func (r *Repository) findDocument(ctx context.Context, actorID, ticketID, documentID string) (storedTicketDocument, error) {
	var document storedTicketDocument
	err := ticketsWithDocumentAccess(r.db.WithContext(ctx), actorID, ticketID).
		Joins("JOIN ticket_documents d ON d.ticket_id = t.id AND d.id = ?", documentID).
		Select("d.id::text AS id, d.file_name, d.media_type, d.content, d.storage_object_key, d.byte_size, d.sha256").Take(&document).Error
	if err != nil {
		return storedTicketDocument{}, err
	}
	if len(document.Content) == 0 && document.StorageObjectKey.Valid {
		if r.documentStore == nil {
			return storedTicketDocument{}, ErrDocumentStorageUnavailable
		}
		content, err := r.documentStore.Get(ctx, document.StorageObjectKey.String)
		if err != nil {
			return storedTicketDocument{}, errors.Join(ErrDocumentStorageUnavailable, fmt.Errorf("read ticket document object: %w", err))
		}
		digest := sha256.Sum256(content)
		if int64(len(content)) != document.ByteSize || !equalDigest(strings.TrimSpace(document.SHA256), hex.EncodeToString(digest[:])) {
			return storedTicketDocument{}, errors.New("ticket document integrity check failed")
		}
		document.Content = content
	}
	return document, nil
}

func equalDigest(expected, actual string) bool {
	if len(expected) != len(actual) {
		return false
	}
	var difference byte
	for i := range expected {
		difference |= expected[i] ^ actual[i]
	}
	return difference == 0
}

// @Summary List authorized supporting documents
// @ID getTicketDocuments
// @Tags tickets
// @Produce json
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Security BearerAuth
// @Success 200 {object} TicketDocumentsResponse
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/{ticketId}/documents [get]
func (h Handler) listTicketDocuments(c *gin.Context) {
	actor, ticketID, ok := h.documentActor(c)
	if !ok {
		return
	}
	items, err := h.repository.listDocuments(c.Request.Context(), actor.ID, ticketID)
	if errors.Is(err, ErrTicketNotFound) {
		writeQueueError(c, http.StatusNotFound, "ticket_not_found", "The ticket could not be found")
		return
	}
	if err != nil {
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	c.JSON(http.StatusOK, TicketDocumentsResponse{Items: items})
}

// @Summary Read an authorized supporting document
// @ID getTicketDocument
// @Tags tickets
// @Produce application/pdf,image/png,image/jpeg
// @Param ticketId path string true "Ticket ID" format(uuid)
// @Param documentId path string true "Document ID" format(uuid)
// @Security BearerAuth
// @Success 200 {string} string "Document bytes"
// @Failure 400 {object} QueueErrorResponse
// @Failure 401 {object} auth.ErrorResponse
// @Failure 404 {object} QueueErrorResponse
// @Failure 500 {object} QueueErrorResponse
// @Failure 503 {object} auth.ErrorResponse
// @Router /tickets/{ticketId}/documents/{documentId} [get]
func (h Handler) getTicketDocument(c *gin.Context) {
	actor, ticketID, ok := h.documentActor(c)
	if !ok {
		return
	}
	documentID, ok := parsePathUUID(c, "documentID")
	if !ok {
		return
	}
	document, err := h.repository.findDocument(c.Request.Context(), actor.ID, ticketID, documentID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeQueueError(c, http.StatusNotFound, "document_not_found", "The document could not be found")
		return
	}
	if err != nil {
		if errors.Is(err, ErrDocumentStorageUnavailable) {
			writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket documents are temporarily unavailable")
			return
		}
		writeQueueError(c, http.StatusInternalServerError, "internal_error", "The request could not be completed")
		return
	}
	disposition := "inline"
	if document.MediaType == "application/pdf" {
		disposition = "attachment"
	}
	c.Header("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": document.FileName}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, document.MediaType, document.Content)
}

func (h Handler) documentActor(c *gin.Context) (auth.Actor, string, bool) {
	c.Header("Cache-Control", "private, no-store")
	if h.repository == nil {
		writeQueueError(c, http.StatusServiceUnavailable, "service_unavailable", "Ticket documents are temporarily unavailable")
		return auth.Actor{}, "", false
	}
	actor, ok := auth.ActorFromContext(c)
	if !ok {
		writeQueueError(c, http.StatusUnauthorized, "unauthorized", "Authentication is required")
		return auth.Actor{}, "", false
	}
	ticketID, ok := parsePathUUID(c, "ticketID")
	return actor, ticketID, ok
}
