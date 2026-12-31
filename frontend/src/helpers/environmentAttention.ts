import type { EnvironmentCheck, EnvironmentDetail } from "@/api/generated";
import { isNewerExtensionVersion } from "@/helpers/extensionVersion";

/** "info" is worth knowing but does not affect the environment status. */
export type AttentionLevel = "red" | "yellow" | "info";

// Check id prefixes the API reserves for scheduled tasks and account findings.
const TASK_CHECK_PREFIX = "task.";
const ACCOUNT_CHECK_PREFIX = "account.";

type Attention = Pick<
  EnvironmentDetail,
  "checks" | "ignores" | "extensions" | "scheduledTasks" | "openAccountFindings"
>;

/** Failing checks the user has not ignored, most severe first. */
export function openChecks(environment: Pick<Attention, "checks" | "ignores">): EnvironmentCheck[] {
  return (environment.checks ?? [])
    .filter((check) => check.level !== "green" && !environment.ignores?.includes(check.id))
    .sort((a, b) => Number(b.level === "red") - Number(a.level === "red"));
}

/**
 * Open checks without the ones the overview reports as a group of their own
 * (overdue tasks, account findings), so nothing is listed twice.
 */
export function ungroupedChecks(
  environment: Pick<Attention, "checks" | "ignores">,
): EnvironmentCheck[] {
  return openChecks(environment).filter(
    (check) =>
      !check.id.startsWith(TASK_CHECK_PREFIX) && !check.id.startsWith(ACCOUNT_CHECK_PREFIX),
  );
}

export function accountFindingsLevel(
  environment: Pick<Attention, "checks" | "ignores">,
): AttentionLevel {
  return openChecks(environment).some(
    (check) => check.level === "red" && check.id.startsWith(ACCOUNT_CHECK_PREFIX),
  )
    ? "red"
    : "yellow";
}

export function overdueTasks(environment: Pick<Attention, "scheduledTasks" | "ignores">) {
  return (environment.scheduledTasks ?? []).filter(
    (task) =>
      task.overdue &&
      task.status !== "inactive" &&
      !environment.ignores?.includes(TASK_CHECK_PREFIX + task.name),
  );
}

export function outdatedExtensions(environment: Pick<Attention, "extensions">) {
  return (environment.extensions ?? []).filter(
    (extension) =>
      extension.installed && isNewerExtensionVersion(extension.version, extension.latestVersion),
  );
}
