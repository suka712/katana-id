package policy

import (
	"strings"

	"gitlab.com/nauri/katana-id/server/agenttoken"
)

// Input builds a decision's input from a checked token, the action asked for
// and what the tool knows about the resource:
//
//	{"user": sub, "agent": act.sub, "scopes": [...], "audience": aud,
//	 "task": task_id, "action": action, "resource": resource}
func Input(c *agenttoken.Claims, action string, resource map[string]any) map[string]any {
	in := map[string]any{
		"user":     c.Subject,
		"agent":    c.Actor.Subject,
		"scopes":   strings.Fields(c.Scope),
		"audience": c.Audience,
		"task":     c.TaskID,
		"action":   action,
	}
	if resource != nil {
		in["resource"] = resource
	}
	return in
}
