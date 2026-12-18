import type { DatetimeResult } from "@/lib/normalize/types";

const TZ = "Asia/Ho_Chi_Minh";

// "2026-12-19" has no time or offset: read it as midnight in Vietnam.
const parse = (s: string) => new Date(s.length === 10 ? `${s}T00:00:00+07:00` : s);
const day = (s: string) =>
  new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short", timeZone: TZ }).format(parse(s));
const time = (s: string) =>
  new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: TZ }).format(parse(s));

const duration = (iso: string) => {
  const m = iso.match(/^P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/);
  if (!m) return iso;
  const parts = [[m[1], "d"], [m[2], "h"], [m[3], "min"], [m[4], "s"]].filter(([n]) => n);
  return parts.map(([n, u]) => `${n} ${u}`).join(" ");
};

/** A result as one or two short lines a person can read at a glance. */
export const readout = (r: DatetimeResult): string[] => {
  if (r.type === "duration") return [duration(r.duration ?? "")];
  if (!r.start) return [];
  const hasTime = r.start.length > 10;
  if (r.type === "range" && r.end) {
    if (day(r.start) === day(r.end) && hasTime) return [day(r.start), `${time(r.start)}–${time(r.end)}`];
    return [day(r.start), `to ${day(r.end)}`];
  }
  return hasTime ? [day(r.start), time(r.start)] : [day(r.start)];
};

export const describe = (r: DatetimeResult) =>
  readout(r).join(r.type === "range" ? " " : ", ");
