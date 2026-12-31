// Ports of the Vue composables used by the prototype slice. Each Vue `ref` at
// module scope becomes a Solid signal; the fetch/dedupe logic is unchanged.
//
// Solid 2 batches writes until the next microtask, so code that reads a value
// right after writing it calls flush() (see fetchSession).
import { createSignal, flush } from "solid-js";

import {
  deleteAllNotifications as apiDeleteAllNotifications,
  deleteNotification as apiDeleteNotification,
  getAccountEnvironments,
  getAccountShops,
  getInstanceConfig,
  getNotifications,
  getSession,
  markNotificationsRead as apiMarkNotificationsRead,
  type AccountEnvironment,
  type AccountShop,
  type InstanceConfig,
  type Notification,
} from "@/api/generated";
import { getToken } from "@/helpers/api";
import { t } from "~/i18n";

// ---------------------------------------------------------------- session

export interface SessionData {
  user: { id: string; name: string; email: string; role: string; image: string | null };
  session: { id: string; activeOrganizationId: string | null; impersonatedBy?: string };
}

const [session, setSession] = createSignal<SessionData | null>(null);
let sessionPending: Promise<SessionData | null> | null = null;
let sessionFetched = false;

export { session };

export function fetchSession(force = false): Promise<SessionData | null> {
  if (force) sessionPending = null;
  if (sessionPending) return sessionPending;
  if (!getToken()) {
    setSession(null);
    sessionFetched = true;
    return Promise.resolve(null);
  }
  sessionPending = getSession().then(({ data, error }) => {
    const value = error || !data?.user ? null : (data as SessionData);
    setSession(value);
    flush();
    sessionFetched = true;
    sessionPending = null;
    return value;
  });
  return sessionPending;
}

export function ensureSession() {
  return sessionFetched ? Promise.resolve(session()) : fetchSession();
}

export function clearSession() {
  setSession(null);
}

// ---------------------------------------------------------------- alert

export interface Alert {
  title: string;
  message: string;
  type: "success" | "info" | "error" | "warning";
}

const [alert, setAlert] = createSignal<Alert | null>(null);
let alertTimeout: ReturnType<typeof setTimeout> | undefined;

function showAlert(type: Alert["type"], message: string, autoDismiss: boolean) {
  clearTimeout(alertTimeout);
  setAlert({ title: t(`alert.${type}Title`), message, type });
  if (autoDismiss) alertTimeout = setTimeout(clearAlert, 5000);
}

export function clearAlert() {
  clearTimeout(alertTimeout);
  setAlert(null);
}

export const alerts = {
  alert,
  success: (m: string) => showAlert("success", m, true),
  info: (m: string) => showAlert("info", m, true),
  error: (m: string) => showAlert("error", m, false),
  warning: (m: string) => showAlert("warning", m, false),
  clear: clearAlert,
};

// ---------------------------------------------------------------- instance config

const [instanceConfig, setInstanceConfig] = createSignal<InstanceConfig | null>(null);
let configPending: Promise<void> | null = null;

export { instanceConfig };

export function loadInstanceConfig(): Promise<void> {
  if (instanceConfig()) return Promise.resolve();
  configPending ??= getInstanceConfig()
    .then(({ data }) => {
      if (data) setInstanceConfig(data);
    })
    .finally(() => {
      configPending = null;
    });
  return configPending;
}

// ---------------------------------------------------------------- return URL

export const [returnUrl, setReturnUrl] = createSignal<string | null>(null);

// ---------------------------------------------------------------- shops & environments

function cachedList<T>(load: () => Promise<{ data?: T[] }>) {
  const [items, setItems] = createSignal<T[]>([]);
  let fetched = false;
  let pending: Promise<T[]> | null = null;
  const fetch = () =>
    (pending ??= load().then(({ data }) => {
      setItems(data ?? []);
      fetched = true;
      pending = null;
      return data ?? [];
    }));
  return {
    items,
    fetch,
    use() {
      if (!fetched && !import.meta.env.SSR) void fetch();
      return items;
    },
    reset() {
      fetched = false;
      pending = null;
      setItems([]);
    },
  };
}

export const accountShops = cachedList<AccountShop>(() => getAccountShops());
export const accountEnvironments = cachedList<AccountEnvironment>(() => getAccountEnvironments());

// ---------------------------------------------------------------- notifications

const [notifications, setNotifications] = createSignal<Notification[]>([]);

export function useNotifications() {
  if (session()?.user && notifications().length === 0) {
    void getNotifications().then(({ data }) => setNotifications(data ?? []));
  }
  return {
    notifications,
    unread: () => notifications().filter((n) => !n.read).length,
    async markAllRead() {
      if (notifications().every((n) => n.read)) return;
      const { error } = await apiMarkNotificationsRead();
      if (error) return alerts.error("Failed to update notifications. Please try again.");
      setNotifications((list) => list.map((n) => ({ ...n, read: true })));
    },
    async deleteAll() {
      await apiDeleteAllNotifications();
      setNotifications([]);
    },
    async remove(id: number) {
      await apiDeleteNotification({ path: { notificationId: id } } as never);
      setNotifications((list) => list.filter((n) => n.id !== id));
    },
  };
}
