// Package agenttoken issues and checks the short-lived tokens an AI agent
// carries when it acts for a user.
//
// A token is a JWT signed with Ed25519 (RFC 8037) in the access-token profile
// of RFC 9068. Its act claim (RFC 8693) names the agent, sub names the user,
// aud names the one tool it may be used at, and task_id ties it to one task.
// Tokens live five minutes.
//
// The Issuer signs tokens with a Keyring that rotates its keys and publishes
// them as a JWKS. The Verifier checks tokens locally: signature, issuer,
// expiry, audience and revocation, and remembers tokens it has already
// checked, so a token seen before costs a map lookup instead of a signature
// check.
package agenttoken
