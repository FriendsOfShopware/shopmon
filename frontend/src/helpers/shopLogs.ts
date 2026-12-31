import type { EnvironmentLogEntry } from "@/api/generated";

export type LogLevelGroup = "error" | "warning" | "info" | "plain";

export interface LogRecord {
  /** Index of the line. Older pages are appended, so it stays put while paging. */
  key: number;
  entry: EnvironmentLogEntry;
  /** Lines without their own header that follow the entry, such as a stack trace. */
  continuation: string[];
}

export function levelGroup(level?: string): LogLevelGroup {
  switch (level) {
    case "ERROR":
    case "CRITICAL":
    case "ALERT":
    case "EMERGENCY":
      return "error";
    case "WARNING":
      return "warning";
    case "NOTICE":
    case "INFO":
    case "DEBUG":
      return "info";
    default:
      return "plain";
  }
}

/** Monolog's levels, most severe first. */
export const LOG_LEVELS = [
  "EMERGENCY",
  "ALERT",
  "CRITICAL",
  "ERROR",
  "WARNING",
  "NOTICE",
  "INFO",
  "DEBUG",
] as const;

export type LogLevelFilter = "all" | "errors" | (typeof LOG_LEVELS)[number];

export function matchesLevel(level: string | undefined, filter: LogLevelFilter): boolean {
  if (filter === "all") return true;
  if (filter === "errors") return levelGroup(level) === "error";
  return level === filter;
}

/**
 * Folds multi-line records together. The shop returns lines newest first, so a
 * stack trace arrives before the line it belongs to. Lines with no header after
 * them stay on their own, either because the file isn't in Monolog's format or
 * because the header is on a page that isn't loaded yet.
 */
export function groupLogEntries(entries: EnvironmentLogEntry[]): LogRecord[] {
  const records: LogRecord[] = [];
  let pending: LogRecord[] = [];

  entries.forEach((entry, index) => {
    if (!entry.level) {
      pending.push({ key: index, entry, continuation: [] });
      return;
    }
    records.push({
      key: index,
      entry,
      continuation: pending.map((record) => record.entry.message).reverse(),
    });
    pending = [];
  });

  return [...records, ...pending];
}

function sameLine(a: EnvironmentLogEntry, b: EnvironmentLogEntry): boolean {
  return (
    a.date === b.date &&
    a.channel === b.channel &&
    a.level === b.level &&
    a.message === b.message &&
    a.context === b.context &&
    a.extra === b.extra
  );
}

/**
 * Appends an older page. Offsets count from the end of the file, so lines the
 * shop wrote since the last page push already loaded lines into the next one.
 * Those are dropped. An overlap only counts when it includes a dated line,
 * because undated lines can repeat for real.
 */
export function appendLogPage(
  loaded: EnvironmentLogEntry[],
  page: EnvironmentLogEntry[],
): EnvironmentLogEntry[] {
  for (let start = Math.max(0, loaded.length - 1000); start < loaded.length; start++) {
    const length = Math.min(loaded.length - start, page.length);
    let dated = false;
    let matches = true;
    for (let i = 0; i < length && matches; i++) {
      matches = sameLine(loaded[start + i], page[i]);
      dated ||= page[i].date !== undefined;
    }
    if (matches && dated) return [...loaded, ...page.slice(length)];
  }
  return [...loaded, ...page];
}

export function matchesSearch(record: LogRecord, query: string): boolean {
  const needle = query.trim().toLowerCase();
  if (!needle) return true;
  const { message, channel, context, extra } = record.entry;
  return [message, channel, context, extra, ...record.continuation].some((value) =>
    value?.toLowerCase().includes(needle),
  );
}

export function prettyJson(value: string): string {
  try {
    return JSON.stringify(JSON.parse(value), null, 2);
  } catch {
    return value;
  }
}

/** The record as text, for the clipboard. */
export function recordText({ entry, continuation }: LogRecord): string {
  const head = entry.level ? `[${entry.date}] ${entry.channel}.${entry.level}: ` : "";
  const line = [head + entry.message, entry.context, entry.extra].filter(Boolean).join(" ");
  return [line, ...continuation].join("\n");
}
