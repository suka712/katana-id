// Sample responses for the playground until the API is live.
// Only the inputs in DATETIME_SAMPLES resolve; anything else comes back "unparsed".
// Times are computed against the reference time in Asia/Ho_Chi_Minh (UTC+7, no DST).

import type { DatetimeResult, NormalizeRequest, NormalizeResponse, Locale } from "./types";

const TZ = "Asia/Ho_Chi_Minh";
const OFFSET_MS = 7 * 60 * 60 * 1000;
const DAY_MS = 24 * 60 * 60 * 1000;

// Wall-clock fields in UTC+7, read through the UTC getters.
type Wall = { y: number; m: number; d: number; dow: number };

const wall = (ref: Date): Wall => {
  const t = new Date(ref.getTime() + OFFSET_MS);
  return { y: t.getUTCFullYear(), m: t.getUTCMonth(), d: t.getUTCDate(), dow: t.getUTCDay() };
};

const addDays = (w: Wall, n: number): Wall => {
  const t = new Date(Date.UTC(w.y, w.m, w.d) + n * DAY_MS);
  return { y: t.getUTCFullYear(), m: t.getUTCMonth(), d: t.getUTCDate(), dow: t.getUTCDay() };
};

const pad = (n: number) => String(n).padStart(2, "0");
const date = (w: Wall) => `${w.y}-${pad(w.m + 1)}-${pad(w.d)}`;
const at = (w: Wall, h: number, min = 0) => `${date(w)}T${pad(h)}:${pad(min)}:00+07:00`;

// Next given weekday strictly after today (0 = Sunday).
const nextWeekday = (today: Wall, dow: number) => addDays(today, ((dow - today.dow + 6) % 7) + 1);
// The given weekday at h:min, today if that time is still ahead, otherwise the next one.
const upcomingAt = (ref: Date, dow: number, h: number, min = 0) => {
  const today = wall(ref);
  if (today.dow === dow && new Date(at(today, h, min)).getTime() > ref.getTime()) return at(today, h, min);
  return at(nextWeekday(today, dow), h, min);
};
// Monday of next week, weeks starting Monday.
const mondayNextWeek = (today: Wall) => addDays(today, 7 - ((today.dow + 6) % 7));

type Resolved = {
  result: DatetimeResult;
  confidence: number;
  alternatives?: { result: DatetimeResult; confidence: number }[];
  warnings?: string[];
};

const base = (language: Locale): Pick<DatetimeResult, "timezone" | "language"> => ({ timezone: TZ, language });

export const DATETIME_SAMPLES: { input: string; resolve: (ref: Date) => Resolved }[] = [
  {
    input: "thứ 2 tuần sau lúc 3h chiều",
    resolve: (ref) => ({
      result: { type: "instant", start: at(mondayNextWeek(wall(ref)), 15), granularity: "hour", ...base("vi") },
      confidence: 0.94,
    }),
  },
  {
    input: "next Fri 3pm",
    resolve: (ref) => {
      const fri = nextWeekday(wall(ref), 5);
      return {
        result: { type: "instant", start: at(fri, 15), granularity: "hour", ...base("en") },
        confidence: 0.71,
        alternatives: [
          { result: { type: "instant", start: at(addDays(fri, 7), 15), granularity: "hour", ...base("en") }, confidence: 0.29 },
        ],
        warnings: ['"next Fri" can mean this coming Friday or the one after.'],
      };
    },
  },
  {
    input: "ngày mai",
    resolve: (ref) => ({
      result: { type: "date", start: date(addDays(wall(ref), 1)), granularity: "day", ...base("vi") },
      confidence: 0.99,
    }),
  },
  {
    input: "từ 2 đến 4 giờ chiều mai",
    resolve: (ref) => {
      const tomorrow = addDays(wall(ref), 1);
      return {
        result: { type: "range", start: at(tomorrow, 14), end: at(tomorrow, 16), granularity: "hour", ...base("vi") },
        confidence: 0.9,
      };
    },
  },
  {
    input: "15h30 thứ 6",
    resolve: (ref) => ({
      result: { type: "instant", start: upcomingAt(ref, 5, 15, 30), granularity: "minute", ...base("vi") },
      confidence: 0.88,
    }),
  },
  {
    input: "cuối tháng",
    resolve: (ref) => {
      const w = wall(ref);
      const firstOfNext = { ...wall(new Date(Date.UTC(w.y, w.m + 1, 1) - OFFSET_MS)) };
      return {
        result: { type: "range", start: date({ ...w, d: 21 }), end: date(firstOfNext), granularity: "day", ...base("vi") },
        confidence: 0.62,
        warnings: ["Vague period. The range covers the 21st to the end of the month."],
      };
    },
  },
  {
    input: "2 tiếng 30 phút",
    resolve: () => ({
      result: { type: "duration", duration: "PT2H30M", ...base("vi") },
      confidence: 0.97,
    }),
  },
];

const key = (s: string) => s.trim().toLowerCase().normalize("NFC");
const codePoints = (s: string) => [...s].length;
const requestId = () => "req_mock_" + Math.random().toString(36).slice(2, 10);

export const mockNormalizeDatetime = (req: NormalizeRequest): NormalizeResponse<DatetimeResult> => {
  const ref = req.context?.reference_time ? new Date(req.context.reference_time) : new Date();
  const sample = DATETIME_SAMPLES.find((s) => key(s.input) === key(req.input));
  const meta = { engine: "rules" as const, cached: false, request_id: requestId() };

  if (!sample) {
    return {
      normalizer: "datetime",
      version: "1",
      status: "unparsed",
      result: null,
      confidence: 0,
      alternatives: [],
      spans: [],
      warnings: ["Sample mode: only the example inputs resolve until the API is live."],
      meta,
    };
  }

  const r = sample.resolve(ref);
  const input = req.input.trim();
  return {
    normalizer: "datetime",
    version: "1",
    status: "ok",
    result: r.result,
    confidence: r.confidence,
    alternatives: r.alternatives ?? [],
    spans: [{ start: 0, end: codePoints(input), text: input }],
    warnings: r.warnings ?? [],
    meta,
  };
};
