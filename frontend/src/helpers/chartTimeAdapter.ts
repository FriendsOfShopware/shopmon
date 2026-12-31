import { _adapters } from "chart.js";

// A small date adapter for Chart.js time scales, built on Date and Intl.
// It replaces chartjs-adapter-date-fns, which pulled about 12 KB gzipped of
// date-fns into the sitespeed page. Format strings use date-fns style tokens
// (yyyy, MMM, MM, dd, d, HH, H, hh, h, mm, ss, SSS, a, qqq, q), which is all
// the charts' displayFormats and Chart.js' defaults need.

type Unit =
  | "millisecond"
  | "second"
  | "minute"
  | "hour"
  | "day"
  | "week"
  | "isoWeek"
  | "month"
  | "quarter"
  | "year";

const FORMATS = {
  datetime: "MMM d, yyyy, h:mm:ss a",
  millisecond: "h:mm:ss.SSS a",
  second: "h:mm:ss a",
  minute: "h:mm a",
  hour: "ha",
  day: "MMM d",
  week: "MMM d",
  month: "MMM yyyy",
  quarter: "qqq - yyyy",
  year: "yyyy",
};

const MS = { millisecond: 1, second: 1e3, minute: 6e4, hour: 36e5 } as const;

const monthNames = new Map<string | undefined, Intl.DateTimeFormat>();
function shortMonth(date: Date): string {
  const locale =
    typeof document !== "undefined" ? document.documentElement.lang || undefined : undefined;
  let formatter = monthNames.get(locale);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat(locale, { month: "short" });
    monthNames.set(locale, formatter);
  }
  return formatter.format(date);
}

const pad = (value: number, length = 2) => String(value).padStart(length, "0");

const TOKEN = /yyyy|MMM|MM|M|dd|d|HH|H|hh|h|mm|ss|SSS|aaaa|a|qqq|q|'[^']*'/g;

export function formatDate(time: number, fmt: string): string {
  const date = new Date(time);
  return fmt.replace(TOKEN, (token) => {
    const hours = date.getHours();
    switch (token) {
      case "yyyy":
        return String(date.getFullYear());
      case "MMM":
        return shortMonth(date);
      case "MM":
        return pad(date.getMonth() + 1);
      case "M":
        return String(date.getMonth() + 1);
      case "dd":
        return pad(date.getDate());
      case "d":
        return String(date.getDate());
      case "HH":
        return pad(hours);
      case "H":
        return String(hours);
      case "hh":
        return pad(hours % 12 || 12);
      case "h":
        return String(hours % 12 || 12);
      case "mm":
        return pad(date.getMinutes());
      case "ss":
        return pad(date.getSeconds());
      case "SSS":
        return pad(date.getMilliseconds(), 3);
      case "a":
      case "aaaa":
        return hours < 12 ? "AM" : "PM";
      case "qqq":
        return `Q${Math.floor(date.getMonth() / 3) + 1}`;
      case "q":
        return String(Math.floor(date.getMonth() / 3) + 1);
      default:
        // A quoted literal, such as 'at'.
        return token.slice(1, -1);
    }
  });
}

function addMonths(time: number, months: number): number {
  const date = new Date(time);
  const day = date.getDate();
  date.setDate(1);
  date.setMonth(date.getMonth() + months);
  // Clamp to the last day of the target month (Jan 31 + 1 month = Feb 28/29).
  const lastDay = new Date(date.getFullYear(), date.getMonth() + 1, 0).getDate();
  date.setDate(Math.min(day, lastDay));
  return date.getTime();
}

export function add(time: number, amount: number, unit: Unit): number {
  switch (unit) {
    case "millisecond":
    case "second":
    case "minute":
    case "hour":
      return time + amount * MS[unit];
    case "day":
    case "week":
    case "isoWeek": {
      const date = new Date(time);
      date.setDate(date.getDate() + amount * (unit === "day" ? 1 : 7));
      return date.getTime();
    }
    case "month":
      return addMonths(time, amount);
    case "quarter":
      return addMonths(time, amount * 3);
    case "year":
      return addMonths(time, amount * 12);
    default:
      return time;
  }
}

function monthsBetween(max: number, min: number): number {
  const a = new Date(max);
  const b = new Date(min);
  let months = (a.getFullYear() - b.getFullYear()) * 12 + a.getMonth() - b.getMonth();
  // Count only whole months, like date-fns' differenceInMonths.
  if (months > 0 && add(min, months, "month") > max) months--;
  if (months < 0 && add(min, months, "month") < max) months++;
  return months;
}

function daysBetween(max: number, min: number): number {
  // Calendar days in local time, so a DST change doesn't lose a day.
  const a = new Date(max);
  const b = new Date(min);
  const utcA = Date.UTC(a.getFullYear(), a.getMonth(), a.getDate());
  const utcB = Date.UTC(b.getFullYear(), b.getMonth(), b.getDate());
  let days = Math.round((utcA - utcB) / 864e5);
  const timeA = max - new Date(a.getFullYear(), a.getMonth(), a.getDate()).getTime();
  const timeB = min - new Date(b.getFullYear(), b.getMonth(), b.getDate()).getTime();
  if (days > 0 && timeA < timeB) days--;
  if (days < 0 && timeA > timeB) days++;
  return days;
}

export function diff(max: number, min: number, unit: Unit): number {
  switch (unit) {
    case "millisecond":
    case "second":
    case "minute":
    case "hour":
      return Math.trunc((max - min) / MS[unit]);
    case "day":
      return daysBetween(max, min);
    case "week":
    case "isoWeek":
      return Math.trunc(daysBetween(max, min) / 7);
    case "month":
      return monthsBetween(max, min);
    case "quarter":
      return Math.trunc(monthsBetween(max, min) / 3);
    case "year":
      return Math.trunc(monthsBetween(max, min) / 12);
    default:
      return 0;
  }
}

export function startOf(time: number, unit: Unit, weekday?: number | boolean): number {
  const date = new Date(time);
  switch (unit) {
    case "second":
      date.setMilliseconds(0);
      break;
    case "minute":
      date.setSeconds(0, 0);
      break;
    case "hour":
      date.setMinutes(0, 0, 0);
      break;
    case "day":
      date.setHours(0, 0, 0, 0);
      break;
    case "week":
    case "isoWeek": {
      const weekStartsOn = unit === "isoWeek" ? Number(weekday) || 0 : 0;
      const offset = (date.getDay() - weekStartsOn + 7) % 7;
      date.setDate(date.getDate() - offset);
      date.setHours(0, 0, 0, 0);
      break;
    }
    case "month":
      date.setDate(1);
      date.setHours(0, 0, 0, 0);
      break;
    case "quarter":
      date.setMonth(date.getMonth() - (date.getMonth() % 3), 1);
      date.setHours(0, 0, 0, 0);
      break;
    case "year":
      date.setMonth(0, 1);
      date.setHours(0, 0, 0, 0);
      break;
    default:
      return time;
  }
  return date.getTime();
}

export function endOf(time: number, unit: Unit): number {
  switch (unit) {
    case "second":
    case "minute":
    case "hour":
    case "day":
    case "week":
    case "month":
    case "quarter":
    case "year":
      return add(startOf(time, unit), 1, unit) - 1;
    default:
      return time;
  }
}

_adapters._date.override({
  formats: () => FORMATS,
  parse(value: unknown) {
    if (value === null || value === undefined) return null;
    const time =
      typeof value === "number"
        ? value
        : value instanceof Date
          ? value.getTime()
          : typeof value === "string"
            ? Date.parse(value)
            : NaN;
    return Number.isFinite(time) ? time : null;
  },
  format: (time: number, fmt: string) => formatDate(time, fmt),
  add: (time: number, amount: number, unit: string) => add(time, amount, unit as Unit),
  diff: (max: number, min: number, unit: string) => diff(max, min, unit as Unit),
  startOf: (time: number, unit: string, weekday?: number | boolean) =>
    startOf(time, unit as Unit, weekday),
  endOf: (time: number, unit: string) => endOf(time, unit as Unit),
});
