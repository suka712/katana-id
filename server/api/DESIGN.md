# Normalization API: design (draft)

Status: draft for review. No handlers yet. The contract is in `openapi.yaml`.

## Goals

- One request and response shape for every normalizer, so adding one (address, phone, entity, custom) adds no new endpoint shape.
- Datetime first: Vietnamese and English text resolved against a reference time and time zone.
- Deterministic rules first. A model fallback can come later behind the same contract, reported in `meta.engine`.
- Every response is checked against the normalizer's output schema before it is returned.

## Endpoints

| Method | Path | Purpose |
|---|---|---|
| GET | `/v1/normalizers` | List normalizers with id, version, options schema, result schema, examples |
| GET | `/v1/normalizers/{id}` | One normalizer's descriptor |
| POST | `/v1/normalize/{id}` | Normalize one input |
| POST | `/v1/normalize/{id}/batch` | Normalize up to 100 inputs that share context and options |

Later, without changing the above: `POST /v1/normalizers` (schema + examples) creates `custom/<slug>`, served through the same `/v1/normalize/{id}`.

## Request

```json
{
  "input": "thứ 2 tuần sau lúc 3h chiều",
  "context": { "reference_time": "2026-12-16T17:00:00+07:00", "timezone": "Asia/Ho_Chi_Minh", "locales": ["vi", "en"] },
  "options": { "prefer": "future" }
}
```

- `context` holds fields any normalizer may use (time, zone, locales, country). Defaults: now, UTC, auto-detect.
- `options` is per normalizer and validated against its options schema.
- `input` is at most 2,000 characters.

## Response

```json
{
  "normalizer": "datetime",
  "version": "1",
  "status": "ok",
  "result": {
    "type": "instant",
    "start": "2026-12-21T15:00:00+07:00",
    "granularity": "minute",
    "timezone": "Asia/Ho_Chi_Minh",
    "language": "vi"
  },
  "confidence": 0.94,
  "alternatives": [],
  "spans": [{ "start": 0, "end": 27, "text": "thứ 2 tuần sau lúc 3h chiều" }],
  "warnings": [],
  "meta": { "engine": "rules", "cached": false, "latency_ms": 0.31, "request_id": "req_..." }
}
```

- `status`: `ok`, `partial` (some of the input was understood), `unparsed` (nothing found). `unparsed` is a 200, not an error: the request was valid.
- `spans` offsets count Unicode code points, not bytes, so Vietnamese diacritics don't shift them.
- `alternatives` holds other readings when the input is ambiguous (for example "3h" with no AM/PM).

## Datetime result

| `type` | Fields | Example input |
|---|---|---|
| `instant` | `start` | "next Fri 3pm", "15h30 thứ 6" |
| `date` | `start` (YYYY-MM-DD) | "ngày mai", "Dec 24" |
| `range` | `start`, `end` (end exclusive) | "cuối tháng", "từ 2 đến 4 giờ chiều" |
| `duration` | `duration` (ISO 8601, e.g. `PT2H`) | "2 tiếng", "in 3 days" |

Options: `prefer` (`future` default, `past`, `nearest`) for bare weekdays and times; `week_start` (`monday` default). Recurring times ("mỗi thứ 2") are out of scope for v1.

## Errors

RFC 9457 `application/problem+json` with a stable `code`: `invalid_request`, `unknown_normalizer`, `input_too_long`, `unauthorized`, `rate_limited`, `internal`.

## Auth and versioning

- API keys: `Authorization: Bearer ktn_...`. The dashboard keeps the current email OTP sessions.
- The site's playground calls without a key. The server allows a few anonymous calls per IP (start at 3 a day) and then returns `rate_limited`, which the site turns into a sign-in prompt. Signed-in sessions get a higher limit. The site already counts tries in the browser, but that is only UI.
- URL major version (`/v1`). Each normalizer carries its own `version`. A change that breaks a result shape bumps it, and `options.version` pins an older one.

## Server shape (Go)

```go
type Normalizer interface {
	Descriptor() Descriptor // id, version, options + result JSON Schema, examples
	Normalize(ctx context.Context, req Request) (Result, error)
}
```

A registry maps ids to normalizers. One generic handler does auth, limits, request validation, cache lookup (key: id, version, input, context, options), result schema validation, and per-normalizer metrics. Each normalizer is a pure function of its request, so it's table-tested and benchmarked in isolation.
