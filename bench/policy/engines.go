package main

import (
	"context"
	_ "embed"
	"fmt"

	"github.com/open-policy-agent/opa/v1/ast"
	"github.com/open-policy-agent/opa/v1/rego"

	"gitlab.com/nauri/katana-id/server/policy"
)

//go:embed rules.policy
var rulesFile string

// opa is a policy prepared once in OPA, the way a server would hold it.
type opa struct{ pq rego.PreparedEvalQuery }

func newOPA(ctx context.Context, p *policy.Policy) (*opa, error) {
	pq, err := rego.New(rego.Query("data.katana.allow"), rego.Module("katana.rego", p.ToRego())).PrepareForEval(ctx)
	if err != nil {
		return nil, fmt.Errorf("OPA rejected the Rego from ToRego: %w", err)
	}
	return &opa{pq}, nil
}

// allowed decides from a Go map, which OPA converts on every call.
func (o *opa) allowed(ctx context.Context, in map[string]any) (bool, error) {
	return o.result(o.pq.Eval(ctx, rego.EvalInput(in)))
}

// allowedParsed decides from an input converted ahead of time: OPA's fastest path.
func (o *opa) allowedParsed(ctx context.Context, in ast.Value) (bool, error) {
	return o.result(o.pq.Eval(ctx, rego.EvalParsedInput(in)))
}

func (o *opa) result(rs rego.ResultSet, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	if len(rs) != 1 || len(rs[0].Expressions) != 1 {
		return false, fmt.Errorf("unexpected OPA result %v", rs)
	}
	b, ok := rs[0].Expressions[0].Value.(bool)
	if !ok {
		return false, fmt.Errorf("unexpected OPA value %v", rs[0].Expressions[0].Value)
	}
	return b, nil
}
