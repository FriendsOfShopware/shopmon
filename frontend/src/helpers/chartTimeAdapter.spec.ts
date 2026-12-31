import { describe, expect, it } from "vitest";
import { _adapters } from "chart.js";
import { add, diff, endOf, formatDate, startOf } from "./chartTimeAdapter";

const at = (...parts: [number, number, number?, number?, number?, number?]) =>
  new Date(
    parts[0],
    parts[1],
    parts[2] ?? 1,
    parts[3] ?? 0,
    parts[4] ?? 0,
    parts[5] ?? 0,
  ).getTime();

describe("chartTimeAdapter", () => {
  it("formats the tokens the charts use", () => {
    const time = at(2026, 0, 5, 9, 7, 3);
    expect(formatDate(time, "yyyy-MM-dd HH:mm:ss")).toBe("2026-01-05 09:07:03");
    expect(formatDate(time, "d.M. h a")).toBe("5.1. 9 AM");
    expect(formatDate(at(2026, 7, 1, 15), "qqq - yyyy, hh")).toBe("Q3 - 2026, 03");
    expect(formatDate(time, "'at' HH")).toBe("at 09");
    expect(formatDate(time, "MMM")).toMatch(/\S/);
  });

  it("adds calendar units and clamps month ends", () => {
    expect(add(at(2026, 0, 31), 1, "month")).toBe(at(2026, 1, 28));
    expect(add(at(2024, 0, 31), 1, "month")).toBe(at(2024, 1, 29));
    expect(add(at(2026, 0, 1), 1, "quarter")).toBe(at(2026, 3, 1));
    expect(add(at(2026, 0, 1), 2, "week")).toBe(at(2026, 0, 15));
    expect(add(at(2026, 0, 1), 90, "minute")).toBe(at(2026, 0, 1, 1, 30));
  });

  it("counts whole units between two times", () => {
    expect(diff(at(2026, 1, 27), at(2026, 0, 31), "month")).toBe(0);
    expect(diff(at(2026, 1, 28), at(2026, 0, 31), "month")).toBe(1);
    expect(diff(at(2026, 2, 1), at(2026, 0, 31), "month")).toBe(1);
    expect(diff(at(2026, 0, 3, 1), at(2026, 0, 1, 2), "day")).toBe(1);
    expect(diff(at(2026, 0, 1, 3), at(2026, 0, 1, 1, 30), "hour")).toBe(1);
    expect(diff(at(2027, 0, 1), at(2026, 0, 1), "year")).toBe(1);
  });

  it("finds unit boundaries", () => {
    const time = at(2026, 4, 14, 13, 45, 10);
    expect(startOf(time, "day")).toBe(at(2026, 4, 14));
    expect(startOf(time, "hour")).toBe(at(2026, 4, 14, 13));
    expect(startOf(time, "quarter")).toBe(at(2026, 3, 1));
    expect(new Date(startOf(time, "week")).getDay()).toBe(0);
    expect(new Date(startOf(time, "isoWeek", 1)).getDay()).toBe(1);
    expect(endOf(time, "month")).toBe(at(2026, 5, 1) - 1);
  });

  it("registers itself as Chart.js' date adapter", () => {
    const adapter = new _adapters._date({});
    expect(adapter.parse("2026-01-05T00:00:00Z")).toBe(Date.parse("2026-01-05T00:00:00Z"));
    expect(adapter.parse("nope")).toBeNull();
    expect(adapter.formats().day).toBe("MMM d");
  });
});
