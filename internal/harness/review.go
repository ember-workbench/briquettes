package harness

import (
	_ "embed"
	"encoding/json"
	"errors"

	"example.com/software-factory/internal/contracts"
)

//go:embed review_schema.json
var reviewSchema []byte

func parseReview(answer string) (contracts.Review, error) {
	// Pointers distinguish an explicit rejection from a missing approved field.
	var response struct {
		Approved *bool   `json:"approved"`
		Feedback *string `json:"feedback"`
	}
	if err := json.Unmarshal([]byte(answer), &response); err != nil {
		return contracts.Review{}, err
	}
	if response.Approved == nil || response.Feedback == nil {
		return contracts.Review{}, errors.New("reviewer must return approved and feedback")
	}
	feedback := *response.Feedback
	if len(feedback) > 12000 {
		feedback = feedback[:12000]
	}
	return contracts.Review{Approved: *response.Approved, Feedback: feedback}, nil
}
