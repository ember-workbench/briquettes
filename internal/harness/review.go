package harness

import (
	_ "embed"
	"encoding/json"
	"errors"

	"example.com/software-factory/internal/factory"
)

//go:embed review_schema.json
var reviewSchema []byte

func parseReview(answer string) (factory.Review, error) {
	// Pointers distinguish an explicit rejection from a missing approved field.
	var response struct {
		Approved *bool   `json:"approved"`
		Feedback *string `json:"feedback"`
	}
	if err := json.Unmarshal([]byte(answer), &response); err != nil {
		return factory.Review{}, err
	}
	if response.Approved == nil || response.Feedback == nil {
		return factory.Review{}, errors.New("reviewer must return approved and feedback")
	}
	feedback := *response.Feedback
	if len(feedback) > 12000 {
		feedback = feedback[:12000]
	}
	return factory.Review{Approved: *response.Approved, Feedback: feedback}, nil
}
