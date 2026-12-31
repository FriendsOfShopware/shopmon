import type { EnvironmentUptime } from "@/api/generated";

type Translate = (key: string, values?: Record<string, unknown>) => string;

/**
 * One line for the latest uptime check of the API health endpoint. The API
 * sends null until the first check ran, and "unknown" until enough checks
 * agree.
 */
export function uptimeSummary(
  uptime:
    | Pick<EnvironmentUptime, "status" | "lastLatencyMs" | "lastError" | "lastStatusCode">
    | null
    | undefined,
  t: Translate,
): string {
  if (!uptime || uptime.status === "unknown") return t("shopDetail.uptimePending");
  if (uptime.status === "up") {
    return t("shopDetail.uptimeUp", { latency: uptime.lastLatencyMs ?? 0 });
  }
  const reason =
    uptime.lastError ?? (uptime.lastStatusCode ? `HTTP ${uptime.lastStatusCode}` : "-");
  return t("shopDetail.uptimeDown", { reason });
}
