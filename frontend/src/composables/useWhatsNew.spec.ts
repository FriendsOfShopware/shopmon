import { beforeEach, describe, expect, it, vi } from "vitest";
import { whatsNewEntries } from "@/data/whatsNew";

const KEY = "shopmon-whats-new";
const latest = whatsNewEntries[0].id;

describe("useWhatsNew", () => {
  let store: Map<string, string>;

  beforeEach(() => {
    vi.resetModules();
    store = new Map();
    vi.stubGlobal("localStorage", {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => store.set(key, value),
    });
  });

  async function setup() {
    const { useWhatsNew } = await import("./useWhatsNew");
    const whatsNew = useWhatsNew();
    await whatsNew.load();
    return whatsNew;
  }

  it("marks newer entries without opening on its own", async () => {
    store.set(KEY, whatsNewEntries[2].id);
    const { isOpen, hasUnseen } = await setup();

    expect(hasUnseen.value).toBe(true);
    expect(isOpen.value).toBe(false);
  });

  it("recognizes what the former dialog stored", async () => {
    store.set(KEY, "2026-03-packages-mirror");
    const { hasUnseen, newIds, open } = await setup();

    expect(hasUnseen.value).toBe(true);
    await open();
    expect(newIds.value).not.toContain("2026-03-packages-mirror");
  });

  it("shows nothing as new on the first visit", async () => {
    const { hasUnseen } = await setup();

    expect(hasUnseen.value).toBe(false);
    expect(store.get(KEY)).toBe(latest);
  });

  it("shows nothing as new for an unknown stored entry", async () => {
    store.set(KEY, "gone");
    const { hasUnseen } = await setup();

    expect(hasUnseen.value).toBe(false);
  });

  it("marks entries as seen on opening but still labels them", async () => {
    store.set(KEY, whatsNewEntries[2].id);
    const { isOpen, hasUnseen, newIds, open } = await setup();
    await open();

    expect(isOpen.value).toBe(true);
    expect(hasUnseen.value).toBe(false);
    expect(newIds.value).toEqual([whatsNewEntries[0].id, whatsNewEntries[1].id]);
    expect(store.get(KEY)).toBe(latest);
  });

  it("keeps the entries new when the panel fails to load", async () => {
    store.set(KEY, whatsNewEntries[2].id);
    vi.doMock("@/components/layout/WhatsNewPanel.vue", () => {
      throw new Error("offline");
    });
    const { isOpen, hasUnseen, open } = await setup();
    await open();

    expect(isOpen.value).toBe(false);
    expect(hasUnseen.value).toBe(true);
    expect(store.get(KEY)).toBe(whatsNewEntries[2].id);

    vi.doUnmock("@/components/layout/WhatsNewPanel.vue");
    await open();
    expect(isOpen.value).toBe(true);
  });

  it("works without storage", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("blocked");
      },
      setItem: () => {
        throw new Error("blocked");
      },
    });
    const { isOpen, hasUnseen, open } = await setup();
    await open();

    expect(isOpen.value).toBe(true);
    expect(hasUnseen.value).toBe(false);
  });
});
