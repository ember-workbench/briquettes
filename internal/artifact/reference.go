package artifact

// Ref names bytes in a job’s artifact store without exposing a local path.
// Consumers need access to that store; a reference alone does not transfer bytes.
type Ref struct {
	ID        string `json:"id"`
	Digest    string `json:"digest"`
	MediaType string `json:"media_type"`
}
