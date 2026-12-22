# Why not just SPIFFE?

Because it answers a different question. **SPIFFE says which program is calling.
KatanaID says for whom, and what that person allowed.** An agent that books a
meeting needs both answered. They fit together, and KatanaID takes
SPIFFE's word for the first.

## What each one signs

| | SPIFFE (JWT-SVID) | KatanaID token |
|---|---|---|
| Says | "This is workload `spiffe://acme.com/scheduler`" | "This is `scheduler-7`, acting for this user, at the calendar, to create events, for this task" |
| Who decides it | Whoever runs the servers, by describing workloads | The person, by granting an agent scopes on tools |
| How the caller proves itself | The platform vouches for it: SPIRE checks the machine and the process. No secret to store. | It holds a secret the person was given. **Alone, this is the weak part**, so a grant can ask for an SVID as well. |
| Taking it back | Stop issuing, and wait for what is out to expire | Pushed to every verifier: one token, one grant, one agent, or everything for a person |
| Needs | SPIRE, or a platform like it, wherever the workload runs | A grant, and any HTTP client |

## Couldn't the user go into the SVID?

A JWT-SVID may carry extra claims, so in principle, yes. The standard advises
against what that would mean here. What an SVID asserts holds until it expires,
and changing or
[revoking it "will be protracted as all SVIDs with the old assertion must first expire"](https://github.com/spiffe/spiffe/blob/main/standards/SPIFFE-ID.md#411-temporal-accuracy).
If something may change in the meantime, it says to leave it out. What a person
allows an agent to do is just that kind of thing: they can change their mind in
the middle of a task.

It would also put every user's every permission into the hands of whoever runs
the servers. SPIFFE describes the parts of a system, which an operator knows. It
has no step where a person agrees to something.

## Where agents run

SPIRE vouches for a workload through an agent of its own on the same machine.
That fits a company's own cluster. An assistant on someone's laptop, or one that
another company hosts, has no such thing that the calendar could rely on. A grant
works from anywhere, which is why KatanaID started there.

## What KatanaID lacks without it

A grant's secret lasts up to 90 days, and whoever holds it is that agent. The
IETF's draft on agent identity
([draft-ietf-wimse-aims-01](https://datatracker.ietf.org/doc/html/draft-ietf-wimse-aims-01),
section 7) is plain about this: static keys "are an antipattern for agent
identity", since they are "not cryptographically bound, do not convey identity,
are typically long-lived". The limits around it are real, but they are limits and
not a cure: a stolen secret buys only the scopes and tools of that one grant, as
five-minute tokens, until the person revokes it. Tools that keep the audit log can
see what was done with them.

The same draft divides the work as this page does. The agent gets an identity as a
workload, which may be a SPIFFE ID, with short-lived credentials. The person's
permission comes separately, over OAuth, in a token that names both.

## Both at once

So a grant can name the workload it is for:

```json
{"agent_id": "scheduler-7", "scopes": ["events:create"], "audiences": ["calendar"],
 "workload": "spiffe://acme.com/scheduler"}
```

To use it, the agent sends its JWT-SVID along with the grant's secret, as the
`actor_token` that OAuth token exchange
([RFC 8693](https://datatracker.ietf.org/doc/html/rfc8693#section-2.1)) has a place
for. KatanaID checks it with the trust domain's own keys. Now a thief needs the
secret and also the agent's place on the machine it runs on.

[`scripts/test-spire.sh`](../scripts/test-spire.sh) shows it with a real SPIRE:

```
the scheduler: 200 a token for events:create
a thief with the secret: 400 the grant is for one workload: send its JWT, ...
the mailer, with the secret: 400 the grant is not for this workload
```

A JWT-SVID can itself be stolen, and used until it expires, which is minutes. It is
no use without the grant's secret. What this doesn't cover is the token KatanaID
gives out: it works for whoever holds it, at that one tool, for five minutes.

## So which one?

| You have | Use |
|---|---|
| Services calling each other, with no person behind the call | SPIFFE. KatanaID adds nothing. |
| Agents acting for people, on machines you don't run | KatanaID |
| Agents acting for people, in your own cluster | Both: grants that name a workload |

The draft is a working document and may change. Read on December 23, 2026.
