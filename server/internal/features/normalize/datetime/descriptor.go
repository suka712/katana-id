package datetime

import (
	"encoding/json"

	"gitlab.com/nauri/katana-id/server/internal/features/normalize"
)

// Keep these in step with DatetimeOptions and DatetimeResult in api/openapi.yaml.
var descriptor = normalize.Descriptor{
	ID:          "datetime",
	Version:     version,
	Description: "Vietnamese and English dates, times, ranges and durations, resolved against a reference time and time zone.",
	OptionsSchema: json.RawMessage(`{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "prefer": { "type": "string", "enum": ["future", "past", "nearest"], "default": "future" },
    "week_start": { "type": "string", "enum": ["monday", "sunday"], "default": "monday" },
    "version": { "type": "string", "enum": ["1"] }
  }
}`),
	ResultSchema: json.RawMessage(`{
  "type": "object",
  "required": ["type", "timezone"],
  "properties": {
    "type": { "type": "string", "enum": ["instant", "date", "range", "duration"] },
    "start": { "type": "string" },
    "end": { "type": "string" },
    "duration": { "type": "string" },
    "granularity": { "type": "string", "enum": ["second", "minute", "hour", "day", "week", "month", "year"] },
    "timezone": { "type": "string" },
    "language": { "type": "string", "enum": ["vi", "en"] }
  }
}`),
	Examples: []normalize.Example{
		{Request: json.RawMessage(`{"input":"thứ 2 tuần sau lúc 3h chiều","context":{"timezone":"Asia/Ho_Chi_Minh"}}`)},
		{Request: json.RawMessage(`{"input":"next Fri 3pm","context":{"timezone":"Asia/Ho_Chi_Minh"}}`)},
		{Request: json.RawMessage(`{"input":"2 tiếng 30 phút"}`)},
	},
}
