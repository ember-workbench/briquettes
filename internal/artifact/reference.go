package artifact

import (
	"errors"
	"fmt"
	"mime"
)

// ErrIntegrity identifies an invalid reference or bytes that do not match their immutable identity.
var ErrIntegrity = errors.New("artifact integrity failure")

// Ref names bytes in a job’s artifact store without exposing a local path.
// Consumers need access to that store; a reference alone does not transfer bytes.
type Ref struct {
	ID        string `json:"id"`
	Digest    string `json:"digest"`
	MediaType string `json:"media_type"`
}

// Validate checks the content-addressed identity, digest and media type.
func (r Ref) Validate() error {
	if !digestPattern.MatchString(r.ID) || !digestPattern.MatchString(r.Digest) {
		return fmt.Errorf("%w: invalid artifact identity", ErrIntegrity)
	}
	if _, _, err := mime.ParseMediaType(r.MediaType); err != nil {
		return fmt.Errorf("%w: invalid media type", ErrIntegrity)
	}
	return nil
}
