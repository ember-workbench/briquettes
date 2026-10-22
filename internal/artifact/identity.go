package artifact

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"mime"
)

// NewReference shares the immutable content identity used by publishers and stores.
func NewReference(mediaType, digest string) (Ref, error) {
	if !digestPattern.MatchString(digest) {
		return Ref{}, fmt.Errorf("%w: invalid digest", ErrIntegrity)
	}
	if _, _, err := mime.ParseMediaType(mediaType); err != nil {
		return Ref{}, fmt.Errorf("%w: invalid media type", ErrIntegrity)
	}
	identity := sha256.Sum256([]byte(mediaType + "\x00" + digest))
	return Ref{ID: hex.EncodeToString(identity[:]), Digest: digest, MediaType: mediaType}, nil
}
