package objectstorage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"time"

	"cloud.google.com/go/storage"
	"google.golang.org/api/googleapi"
)

// Store defines private object operations for ticket attachments.
type Store interface {
	Put(ctx context.Context, key, contentType string, content io.Reader) (ObjectMetadata, error)
	Get(ctx context.Context, key string) ([]byte, error)
	Delete(ctx context.Context, key string, generation int64) error
	Close() error
}

// ObjectMetadata contains the verified size and digest produced while writing an object.
type ObjectMetadata struct {
	Size       int64
	SHA256     string
	Generation int64
}

type gcsStore struct {
	client *storage.Client
	bucket *storage.BucketHandle
}

// ErrObjectTooLarge reports an object outside the ticket document size limit.
var ErrObjectTooLarge = errors.New("stored document exceeds the allowed size")

// MaxTicketDocumentBytes is the maximum size accepted for one attachment.
const MaxTicketDocumentBytes = 10 << 20

// NewGCS creates a store using Application Default Credentials. Cloud Run uses
// its runtime service account; local development can use gcloud ADC.
func NewGCS(ctx context.Context, bucketName string) (Store, error) {
	client, err := storage.NewClient(ctx)
	if err != nil {
		return nil, err
	}
	return &gcsStore{client: client, bucket: client.Bucket(bucketName)}, nil
}

func (s *gcsStore) Put(ctx context.Context, key, contentType string, content io.Reader) (ObjectMetadata, error) {
	writer := s.bucket.Object(key).If(storage.Conditions{DoesNotExist: true}).NewWriter(ctx)
	writer.ContentType = contentType
	writer.ChunkSize = 1 << 20
	hasher := sha256.New()
	size, err := io.Copy(io.MultiWriter(writer, hasher), io.LimitReader(content, MaxTicketDocumentBytes+1))
	if err != nil {
		if closeErr := writer.Close(); closeErr == nil {
			s.cleanupFailedPut(ctx, key, writer.Attrs().Generation)
		}
		return ObjectMetadata{}, err
	}
	if size < 1 || size > MaxTicketDocumentBytes {
		if closeErr := writer.Close(); closeErr == nil {
			s.cleanupFailedPut(ctx, key, writer.Attrs().Generation)
		}
		return ObjectMetadata{}, ErrObjectTooLarge
	}
	if err := writer.Close(); err != nil {
		return ObjectMetadata{}, err
	}
	return ObjectMetadata{
		Size:       size,
		SHA256:     hex.EncodeToString(hasher.Sum(nil)),
		Generation: writer.Attrs().Generation,
	}, nil
}

func (s *gcsStore) cleanupFailedPut(ctx context.Context, key string, generation int64) {
	if generation <= 0 {
		return
	}
	cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_ = s.Delete(cleanupCtx, key, generation)
}

func (s *gcsStore) Get(ctx context.Context, key string) ([]byte, error) {
	reader, err := s.bucket.Object(key).NewReader(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	if reader.Attrs.Size < 1 || reader.Attrs.Size > MaxTicketDocumentBytes {
		return nil, ErrObjectTooLarge
	}
	return io.ReadAll(io.LimitReader(reader, MaxTicketDocumentBytes+1))
}

func (s *gcsStore) Delete(ctx context.Context, key string, generation int64) error {
	if generation <= 0 {
		return errors.New("object generation is required for deletion")
	}
	err := s.bucket.Object(key).If(storage.Conditions{GenerationMatch: generation}).Delete(ctx)
	if errors.Is(err, storage.ErrObjectNotExist) {
		return nil
	}
	if isGenerationMismatch(err) {
		return nil
	}
	return err
}

func isGenerationMismatch(err error) bool {
	var apiError *googleapi.Error
	return errors.As(err, &apiError) && apiError.Code == 412
}

func (s *gcsStore) Close() error { return s.client.Close() }
