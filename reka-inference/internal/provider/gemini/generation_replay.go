package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
)

func (providerClient *Provider) resumeGeneration(ctx context.Context, request provider.GenerateRequest, baseLogicalID string) (*provider.GenerateResponse, int, error) {
	firstAttempt := 0
	if baseLogicalID != "" && providerClient.ledger.commerce != nil && providerClient.ledger.commerce.HasCheckpoints() {
		latest, err := providerClient.ledger.commerce.LatestCall(ctx, request.TenantID, baseLogicalID, request.InputFingerprint)
		if err != nil {
			return nil, 0, err
		}
		if latest != nil {
			switch latest.State {
			case "success":
				var result provider.GenerateResponse
				if len(latest.Response) == 0 || json.Unmarshal(latest.Response, &result) != nil {
					return nil, 0, commerce.ErrUnknownCall
				}
				return &result, firstAttempt, nil
			case "failed":
				if latest.Attempt > math.MaxInt32-maxRetries-1 {
					return nil, 0, provider.ErrInvalidLimits
				}
				firstAttempt = int(latest.Attempt) + 1
			default:
				return nil, 0, commerce.ErrUnknownCall
			}
		}
		// Preserve replay protection for checkpoints written before call groups
		// were introduced. Newly written groups use the indexed lookup above.
		for ; latest == nil && firstAttempt <= maxRetries; firstAttempt++ {
			logical := fmt.Sprintf("%s/upstream/%d", baseLogicalID, firstAttempt)
			previous, err := providerClient.ledger.commerce.LookupCall(ctx, request.TenantID, logical, request.InputFingerprint)
			if err != nil {
				return nil, 0, err
			}
			if previous == nil {
				break
			}
			switch previous.State {
			case "success":
				var result provider.GenerateResponse
				if len(previous.Response) == 0 || json.Unmarshal(previous.Response, &result) != nil {
					return nil, 0, commerce.ErrUnknownCall
				}
				return &result, firstAttempt, nil
			case "failed":
			default:
				return nil, 0, commerce.ErrUnknownCall
			}
		}
	}
	return nil, firstAttempt, nil
}
