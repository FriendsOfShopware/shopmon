import type { NotificationPreference } from "@/api/generated";
// Mirrors the server: an opt-in event needs a row of its own to be on.
export function globalEventEnabled(
  preferences: NotificationPreference[],
  eventType: string,
  channel: string,
  optIn = false,
): boolean {
  const specific = preferences.find(
    (p) => p.scopeType === "global" && p.eventType === eventType && p.channel === channel,
  );
  if (specific) return specific.enabled;
  if (optIn) return false;
  return (
    preferences.find((p) => p.scopeType === "global" && p.eventType === "" && p.channel === channel)
      ?.enabled ?? true
  );
}
export function environmentEventState(
  preferences: NotificationPreference[],
  environmentId: number,
  eventType: string,
  channel: string,
): "inherit" | "on" | "off" {
  const row = preferences.find(
    (p) =>
      p.scopeType === "environment" &&
      p.scopeId === String(environmentId) &&
      p.eventType === eventType &&
      p.channel === channel,
  );
  return row ? (row.enabled ? "on" : "off") : "inherit";
}
