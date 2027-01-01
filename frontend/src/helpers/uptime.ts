import type { EnvironmentUptime } from "@/api/generated";

type Translate = (key: string, values?: Record<string, unknown>) => string;

/**
 * One line for the latest uptime check of the API health endpoint. The API
 * sends null until the first check ran, and "unknown" until enough checks
 * agree.
 */
export function uptimeSummary(
  uptime:
    | (Pick<EnvironmentUptime, "status" | "lastLatencyMs" | "lastError" | "lastStatusCode"> &
        Partial<Pick<EnvironmentUptime, "blocked">>)
    | null
    | undefined,
  t: Translate,
): string {
  if (uptime?.blocked && uptime.status !== "down") {
    const code = uptime.lastStatusCode ? `HTTP ${uptime.lastStatusCode}` : "-";
    return t("shopDetail.uptimeBlocked", { reason: uptime.lastError ?? code });
  }
  if (!uptime || uptime.status === "unknown") return t("shopDetail.uptimePending");
  if (uptime.status === "up") {
    return t("shopDetail.uptimeUp", { latency: uptime.lastLatencyMs ?? 0 });
  }
  const reason =
    uptime.lastError ?? (uptime.lastStatusCode ? `HTTP ${uptime.lastStatusCode}` : "-");
  return t("shopDetail.uptimeDown", { reason });
}

export type UptimeTone = "up" | "minor" | "major" | "none";

/**
 * Colour of one day in the 90-day bar. Any downtime makes a day yellow, and
 * more than 1% of the day (about 15 minutes) makes it red.
 */
export function uptimeDayTone(availability: number | null | undefined): UptimeTone {
  if (availability === null || availability === undefined) return "none";
  if (availability >= 1) return "up";
  if (availability >= 0.99) return "minor";
  return "major";
}

/** Availability as a percentage with up to three decimals, never rounded up to 100. */
export function formatAvailability(availability: number | null | undefined): string {
  if (availability === null || availability === undefined) return "–";
  const percent = Math.floor(availability * 100_000) / 1000;
  return `${percent.toLocaleString(undefined, { maximumFractionDigits: 3 })}%`;
}

/** Whether a maintenance window is open at the given time (milliseconds). */
export function maintenanceRunning(window: { startsAt: string; endsAt: string }, now: number) {
  return Date.parse(window.startsAt) <= now && Date.parse(window.endsAt) > now;
}

/** A UTC calendar date (YYYY-MM-DD) shown as that same day in every time zone. */
export function formatUtcDay(date: string): string {
  return new Intl.DateTimeFormat("de-DE", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    timeZone: "UTC",
  }).format(new Date(`${date}T00:00:00Z`));
}

/** A duration like "2 h 5 min", "45 min" or "30 s". */
export function formatUptimeDuration(seconds: number): string {
  if (seconds < 60) return `${Math.max(0, Math.round(seconds))} s`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} min`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours < 24) return rest ? `${hours} h ${rest} min` : `${hours} h`;
  const days = Math.floor(hours / 24);
  const restHours = hours % 24;
  return restHours ? `${days} d ${restHours} h` : `${days} d`;
}
