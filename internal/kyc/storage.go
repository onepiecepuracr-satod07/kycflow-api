package kyc

import (
	"context"
	"io"
)

type DocumentStorage interface {
	Upload(ctx context.Context, submissionID, documentType string, file io.Reader, filename string) (string, error)
	Close() error
}
