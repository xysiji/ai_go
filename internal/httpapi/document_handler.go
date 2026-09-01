package httpapi

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"regexp"
	"strings"

	"ai_go/internal/document"
	"ai_go/internal/knowledge"

	"github.com/gin-gonic/gin"
)

const multipartOverheadAllowance int64 = 1 << 20

var documentIDPattern = regexp.MustCompile(`^doc_[0-9a-f]{24}$`)

type DocumentService interface {
	Ingest(ctx context.Context, userID uint64, filename string, reader io.Reader) (knowledge.Document, error)
	List(ctx context.Context, userID uint64) ([]knowledge.Document, error)
	Delete(ctx context.Context, userID uint64, documentID string) error
}

type DocumentHandler struct {
	service      DocumentService
	logger       *slog.Logger
	maxFileBytes int64
}

func NewDocumentHandler(service DocumentService, logger *slog.Logger, maxFileBytes int64) (*DocumentHandler, error) {
	if service == nil || logger == nil || maxFileBytes <= 0 {
		return nil, fmt.Errorf("valid document handler dependencies are required")
	}
	return &DocumentHandler{service: service, logger: logger, maxFileBytes: maxFileBytes}, nil
}

func RegisterDocumentRoutes(router gin.IRoutes, handler *DocumentHandler) {
	router.GET("/documents", handler.List)
	router.POST("/documents", handler.Create)
	router.DELETE("/documents/:id", handler.Delete)
}

type documentListData struct {
	Documents []knowledge.Document `json:"documents"`
}

func (h *DocumentHandler) Create(c *gin.Context) {
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	c.Request.Body = http.MaxBytesReader(
		c.Writer,
		c.Request.Body,
		h.maxFileBytes+multipartOverheadAllowance,
	)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxBytesError *http.MaxBytesError
		if errors.As(err, &maxBytesError) {
			writeError(c, http.StatusRequestEntityTooLarge, "DOCUMENT_TOO_LARGE", "document exceeds the upload size limit")
			return
		}
		writeError(c, http.StatusBadRequest, "INVALID_DOCUMENT_UPLOAD", "multipart field file is required")
		return
	}
	file, err := openMultipartFile(fileHeader)
	if err != nil {
		h.writeServiceError(c, err, "open_document_upload_failed")
		return
	}
	defer file.Close()

	created, err := h.service.Ingest(c.Request.Context(), principal.UserID, fileHeader.Filename, file)
	if err != nil {
		h.writeServiceError(c, err, "ingest_document_failed")
		return
	}
	c.JSON(http.StatusCreated, created)
}

func (h *DocumentHandler) List(c *gin.Context) {
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	documents, err := h.service.List(c.Request.Context(), principal.UserID)
	if err != nil {
		h.writeServiceError(c, err, "list_documents_failed")
		return
	}
	c.JSON(http.StatusOK, documentListData{Documents: documents})
}

func (h *DocumentHandler) Delete(c *gin.Context) {
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	documentID := strings.TrimSpace(c.Param("id"))
	if !documentIDPattern.MatchString(documentID) {
		writeError(c, http.StatusBadRequest, "INVALID_DOCUMENT_ID", "document id is invalid")
		return
	}
	if err := h.service.Delete(c.Request.Context(), principal.UserID, documentID); err != nil {
		h.writeServiceError(c, err, "delete_document_failed")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *DocumentHandler) writeServiceError(c *gin.Context, err error, event string) {
	switch {
	case errors.Is(err, knowledge.ErrUnsupportedFileType):
		writeError(c, http.StatusUnsupportedMediaType, "UNSUPPORTED_DOCUMENT_TYPE", err.Error())
	case errors.Is(err, knowledge.ErrUploadTooLarge):
		writeError(c, http.StatusRequestEntityTooLarge, "DOCUMENT_TOO_LARGE", err.Error())
	case errors.Is(err, knowledge.ErrUnsafeFilename),
		errors.Is(err, knowledge.ErrInvalidDocument),
		errors.Is(err, document.ErrInvalidUTF8),
		errors.Is(err, document.ErrEmptyContent):
		writeError(c, http.StatusBadRequest, "INVALID_DOCUMENT", "document content or metadata is invalid")
	case errors.Is(err, knowledge.ErrDocumentNotFound):
		writeError(c, http.StatusNotFound, "DOCUMENT_NOT_FOUND", "document not found")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(c, http.StatusRequestTimeout, "REQUEST_CANCELLED", "document operation was cancelled")
	default:
		requestLoggerFromGin(c, h.logger).ErrorContext(c.Request.Context(), event,
			"error_layer", "document",
			"error", err,
		)
		writeError(c, http.StatusServiceUnavailable, "DOCUMENT_SERVICE_UNAVAILABLE", "document operation is temporarily unavailable")
	}
}

func openMultipartFile(header *multipart.FileHeader) (multipart.File, error) {
	if header == nil {
		return nil, fmt.Errorf("multipart file header is required")
	}
	return header.Open()
}
