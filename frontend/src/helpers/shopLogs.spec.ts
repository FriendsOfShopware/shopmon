import { describe, expect, it } from "vitest";
import type { EnvironmentLogEntry } from "@/api/generated";
import {
  appendLogPage,
  groupLogEntries,
  LOG_LEVELS,
  matchesLevel,
  matchesSearch,
  recordText,
} from "./shopLogs";

const line = (n: number): EnvironmentLogEntry => ({
  date: `2026-12-31T10:00:${String(n).padStart(2, "0")}+00:00`,
  channel: "app",
  level: "ERROR",
  message: `line ${n}`,
  truncated: false,
});
const raw = (message: string): EnvironmentLogEntry => ({ message, truncated: false });

describe("groupLogEntries", () => {
  it("attaches trace lines to the older header, in file order", () => {
    const records = groupLogEntries([line(2), raw("#1 b"), raw("#0 a"), line(1)]);
    expect(records).toHaveLength(2);
    expect(records[0].continuation).toEqual([]);
    expect(records[1].entry.message).toBe("line 1");
    expect(records[1].continuation).toEqual(["#0 a", "#1 b"]);
  });

  it("keeps lines without any header", () => {
    expect(groupLogEntries([raw("b"), raw("a")]).map((r) => r.entry.message)).toEqual(["b", "a"]);
  });
});

describe("appendLogPage", () => {
  it("appends a page without overlap", () => {
    expect(appendLogPage([line(4), line(3)], [line(2), line(1)])).toHaveLength(4);
  });

  it("drops lines pushed into the page by new writes", () => {
    const merged = appendLogPage([line(4), line(3), line(2)], [line(3), line(2), line(1)]);
    expect(merged.map((e) => e.message)).toEqual(["line 4", "line 3", "line 2", "line 1"]);
  });

  it("adds nothing when the whole page is already loaded", () => {
    expect(appendLogPage([line(4), line(3), line(2)], [line(4), line(3)])).toHaveLength(3);
  });

  it("keeps repeated undated lines", () => {
    expect(appendLogPage([raw("}")], [raw("}"), raw("{")])).toHaveLength(3);
  });
});

it("searches the message, the context and the trace", () => {
  const [record] = groupLogEntries([raw("#0 Kernel.php"), { ...line(1), context: '{"id":"abc"}' }]);
  expect(matchesSearch(record, "LINE 1")).toBe(true);
  expect(matchesSearch(record, "abc")).toBe(true);
  expect(matchesSearch(record, "kernel")).toBe(true);
  expect(matchesSearch(record, "nope")).toBe(false);
  expect(recordText(record)).toBe(
    '[2026-12-31T10:00:01+00:00] app.ERROR: line 1 {"id":"abc"}\n#0 Kernel.php',
  );
});

it("filters by a single level or by everything from error up", () => {
  expect(LOG_LEVELS.filter((level) => matchesLevel(level, "CRITICAL"))).toEqual(["CRITICAL"]);
  expect(LOG_LEVELS.filter((level) => matchesLevel(level, "errors"))).toEqual([
    "EMERGENCY",
    "ALERT",
    "CRITICAL",
    "ERROR",
  ]);
  expect(matchesLevel(undefined, "all")).toBe(true);
  expect(matchesLevel(undefined, "errors")).toBe(false);
});
