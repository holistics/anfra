package sl

import (
	"context"
	"fmt"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/apperr"
)

// generateModel asks anfra-node for the AML of the one model that req selects.
// A refusal of a param in args is a violation of that command arg.
func generateModel(ctx context.Context, cc command.CommandContext, req anfranode.SLGenerateRequest, args anfranode.ArgMap) (anfranode.SLGeneratedModel, error) {
	result, err := cc.Clients.Node.SLGenerate(ctx, req)
	if err != nil {
		if v, ok := anfranode.Violation(err, args); ok {
			return anfranode.SLGeneratedModel{}, apperr.EncapsulateWith(err, apperr.ValidationFailed, v.Message, apperr.Violate(v))
		}
		return anfranode.SLGeneratedModel{}, err
	}
	if len(result.Models) != 1 {
		return anfranode.SLGeneratedModel{}, fmt.Errorf("anfra-node's sl.generate returned %d models, but one was requested", len(result.Models))
	}

	return result.Models[0], nil
}
