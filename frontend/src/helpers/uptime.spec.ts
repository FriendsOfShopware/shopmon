import { describe, expect, it } from "vitest";
import { uptimeSummary } from "./uptime";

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
