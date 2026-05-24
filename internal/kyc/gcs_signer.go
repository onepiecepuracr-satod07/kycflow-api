package kyc

import "context"

type NoopSigner struct{}

func (NoopSigner) SignedURL(_ context.Context, objectPath string) (string, error) {
	return objectPath, nil
}
