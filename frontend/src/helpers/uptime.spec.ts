import { describe, expect, it } from "vitest";
import { formatAvailability, formatUptimeDuration, uptimeDayTone, uptimeSummary } from "./uptime";

const t = (key: string, values?: Record<string, unknown>) =>
  values ? `${key} ${JSON.stringify(values)}` : key;

describe("uptimeSummary", () => {
  it("waits for the first checks", () => {
    expect(uptimeSummary(null, t)).toBe("shopDetail.uptimePending");
    expect(
      uptimeSummary(
        { status: "unknown", lastLatencyMs: 10, lastError: null, lastStatusCode: 200 },
        t,
      ),
    ).toBe("shopDetail.uptimePending");
  });

  it("shows the latency when up", () => {
    expect(
      uptimeSummary({ status: "up", lastLatencyMs: 87, lastError: null, lastStatusCode: 200 }, t),
    ).toBe('shopDetail.uptimeUp {"latency":87}');
  });

  it("says when the checks are refused", () => {
    expect(
      uptimeSummary(
        {
          status: "up",
          blocked: true,
          lastLatencyMs: 5,
          lastError: "HTTP 403",
          lastStatusCode: 403,
        },
        t,
      ),
    ).toBe('shopDetail.uptimeBlocked {"reason":"HTTP 403"}');
  });

  it("shows the reason when down", () => {
    expect(
      uptimeSummary(
        { status: "down", lastLatencyMs: 0, lastError: "timeout", lastStatusCode: null },
        t,
      ),
    ).toBe('shopDetail.uptimeDown {"reason":"timeout"}');
    expect(
      uptimeSummary({ status: "down", lastLatencyMs: 5, lastError: null, lastStatusCode: 503 }, t),
    ).toBe('shopDetail.uptimeDown {"reason":"HTTP 503"}');
  });
});

describe("uptimeDayTone", () => {
  it("marks days by how much downtime they had", () => {
    expect(uptimeDayTone(null)).toBe("none");
    expect(uptimeDayTone(1)).toBe("up");
    expect(uptimeDayTone(0.995)).toBe("minor");
    expect(uptimeDayTone(0.9)).toBe("major");
  });
});

describe("formatAvailability", () => {
  it("never rounds a day with downtime up to 100%", () => {
    expect(formatAvailability(0.99999)).toBe("99.999%");
    expect(formatAvailability(0.999999)).toBe("99.999%");
    expect(formatAvailability(1)).toBe("100%");
    expect(formatAvailability(null)).toBe("–");
  });
});

describe("formatUptimeDuration", () => {
  it("picks the two largest units", () => {
    expect(formatUptimeDuration(30)).toBe("30 s");
    expect(formatUptimeDuration(45 * 60)).toBe("45 min");
    expect(formatUptimeDuration(2 * 3600 + 5 * 60)).toBe("2 h 5 min");
    expect(formatUptimeDuration(3 * 3600)).toBe("3 h");
    expect(formatUptimeDuration(26 * 3600)).toBe("1 d 2 h");
  });
});
