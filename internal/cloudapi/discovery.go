package cloudapi

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"net/url"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/shared/jsonkit"
)

// The org's server lists what a caller may call, its discovery, at GET
// <origin>/api/o/<org>/ops: the op groups; with ?group=<name>, a group's ops;
// and at ops/<name>, an op's usage. Each lists only what the caller may call,
// so with a login's token, only ops that take one. It is apikit's (shared/apikit
// Discovery), not in the contract.

// Ops is the org's op groups the caller may call, or with group, that group's
// ops, as the server answered.
func (c *Client) Ops(ctx context.Context, group string) (jsontext.Value, error) {
	address := c.org.Endpoint("ops")
	if group != "" {
		address += "?group=" + url.QueryEscape(group)
	}
	return c.send(ctx, "ops", http.MethodGet, address, nil)
}

// DescribeOp is the op named name as the org's server describes it to the
// caller: one the caller may call, with its schemas. It fails with not_found
// when the server has no such op, or none the caller may call.
func (c *Client) DescribeOp(ctx context.Context, name string) (Op, error) {
	raw, err := c.send(ctx, "ops", http.MethodGet, c.org.Endpoint("ops/"+url.PathEscape(name)), nil)
	if err != nil {
		return Op{}, err
	}
	var usage struct {
		Summary     string         `json:"summary"`
		ReadOnly    bool           `json:"read_only"`
		Destructive bool           `json:"destructive"`
		Input       map[string]any `json:"input"`
		Output      map[string]any `json:"output"`
	}
	if err := jsonkit.Unmarshal(raw, &usage); err != nil {
		return Op{}, clierr.Unreachablef(clierr.Org, err, "decode %s's description of %s: %v", c.org, name, err)
	}
	return Op{
		Name: name, Summary: usage.Summary, ReadOnly: usage.ReadOnly, Destructive: usage.Destructive,
		AcceptsBearer: true, // listed to a login's token
		Input:         usage.Input, Output: usage.Output,
	}, nil
}
