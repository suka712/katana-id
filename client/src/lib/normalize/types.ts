// Mirrors server/api/openapi.yaml. Keep the two in step.

export type Locale = "vi" | "en";

export interface NormalizeContext {
  reference_time?: string;
  timezone?: string;
  locales?: Locale[];
  country?: string;
}

export interface NormalizeRequest {
  input: string;
  context?: NormalizeContext;
  options?: Record<string, unknown>;
}

export type NormalizeStatus = "ok" | "partial" | "unparsed";

export interface Span {
  start: number;
  end: number;
  text: string;
}

export interface DatetimeResult {
  type: "instant" | "date" | "range" | "duration";
  start?: string;
  end?: string;
  duration?: string;
  granularity?: "second" | "minute" | "hour" | "day" | "week" | "month" | "year";
  timezone: string;
  language?: Locale;
}

export interface NormalizeResponse<R = unknown> {
  normalizer: string;
  version: string;
  status: NormalizeStatus;
  result: R | null;
  confidence: number;
  alternatives?: { result: R; confidence: number }[];
  spans?: Span[];
  warnings?: string[];
  meta: {
    engine: "rules" | "model";
    cached: boolean;
    latency_ms?: number;
    request_id: string;
  };
}
