import type { Dashboard, DashboardWidget } from "@/api/generated";

export type StatusFilter = "green" | "yellow" | "red";
export type WidgetType = DashboardWidget["type"];
export type WidgetWidth = DashboardWidget["width"];

/** The built-in dashboard: always all shops, cannot be renamed or deleted. */
export const DEFAULT_DASHBOARD_ID = "default";

// Every widget with the width it gets when added, in the standard order.
const WIDGETS: Record<WidgetType, WidgetWidth> = {
  status: "full",
  extensionUpdates: "full",
  attention: "half",
  advisories: "half",
  statusHistory: "twoThirds",
  shopwareVersions: "third",
  phpVersions: "third",
  recentChanges: "full",
  shops: "full",
};

export const WIDGET_TYPES = Object.keys(WIDGETS) as WidgetType[];
export const WIDGET_WIDTHS: WidgetWidth[] = ["third", "half", "twoThirds", "full"];

export const WIDGET_TITLES: Record<WidgetType, string> = {
  status: "dashboard.shopStatus",
  extensionUpdates: "dashboard.extensionUpdates",
  attention: "dashboard.needsAttention",
  advisories: "dashboard.securityAdvisories",
  statusHistory: "dashboard.statusHistory",
  shopwareVersions: "dashboard.shopwareVersions",
  phpVersions: "dashboard.phpVersions",
  recentChanges: "dashboard.lastChanges",
  shops: "dashboard.shops",
};

// Spans of the six-column grid.
export const WIDTH_CLASSES: Record<WidgetWidth, string> = {
  third: "lg:col-span-2",
  half: "lg:col-span-3",
  twoThirds: "lg:col-span-4",
  full: "lg:col-span-6",
};

export function newWidget(type: WidgetType): DashboardWidget {
  return { type, width: WIDGETS[type] };
}

export function defaultWidgets(): DashboardWidget[] {
  return WIDGET_TYPES.filter((type) => type !== "phpVersions").map(newWidget);
}

export function defaultDashboard(): Dashboard {
  return {
    id: DEFAULT_DASHBOARD_ID,
    name: "",
    allShops: true,
    shopIds: [],
    widgets: defaultWidgets(),
  };
}
