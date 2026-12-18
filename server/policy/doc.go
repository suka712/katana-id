// Package policy decides whether an agent may do one action: "may agent A,
// acting for user U, do action X on resource R?". Rules are written in a
// small language, compiled once into Go closures and indexed by action, so a
// decision reads only the rules for its action and never allocates.
//
// A policy file is a list of rules:
//
//	# Comments start with #.
//	allow events.create, events.update
//	  if resource.owner == user
//	  and resource.duration <= 2h
//	  and agent in ["scheduler-7", "assistant"]
//
//	allow events.read if resource.owner == user
//
//	deny events.* if resource.calendar == "board" and not ("board:write" in scopes)
//
//	deny * if resource.locked == true
//
// A rule is allow or deny, one or more actions, and an optional condition
// after if. An action is a name such as events.create, a prefix such as
// events.* or files:*, or * for every action.
//
// A decision is deny if any deny rule for the action holds, else allow if any
// allow rule holds, else deny: nothing is allowed unless a rule says so.
//
// Conditions compare input attributes and constants with == != < <= > >= and
// in, combined with and, or, not and parentheses. An attribute is a dotted
// path into the input, a JSON-like map[string]any; Input builds the usual
// one (user, agent, scopes, audience, task, action, resource). Constants are strings in
// double quotes, numbers, durations (90s, 15m, 2h, 7d, in seconds), true,
// false, and lists of those in square brackets.
//
//   - == and != compare strings, numbers, booleans, lists and objects by value.
//   - < <= > >= compare numbers only.
//   - x in list holds when an element equals x; the list is a constant or an
//     attribute holding a list.
//   - A comparison with a missing attribute, or one of the wrong type for
//     the operator, is false; so its not is true. In Rego that holds for a
//     negated rule but not for every negated expression, so ToRego puts what
//     it negates in a helper rule.
//
// ToRego writes the same policy as a Rego module (package katana, with
// data.katana.allow the decision), so OPA can be measured on exactly the same
// rules.
package policy
