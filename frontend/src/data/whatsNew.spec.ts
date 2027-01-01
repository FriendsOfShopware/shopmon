import { describe, expect, it } from "vitest";
import { routes } from "@/router/routes";
import { whatsNewEntries } from "./whatsNew";

describe("whatsNewEntries", () => {
  it("has unique ids and lists the newest entry first", () => {
    const ids = whatsNewEntries.map((entry) => entry.id);
    expect(new Set(ids).size).toBe(ids.length);

    const dates = whatsNewEntries.map((entry) => entry.date);
    expect(dates).toEqual([...dates].sort().reverse());
    for (const date of dates) expect(date).toMatch(/^\d{4}-\d{2}-\d{2}$/);
  });

  it("links only to pages with a title", () => {
    const titled = new Set(
      routes
        .flatMap((route) => [route, ...(route.children ?? [])])
        .filter((route) => route.meta?.titleKey)
        .map((route) => route.name),
    );
    for (const { to } of whatsNewEntries) {
      if (!to) continue;
      expect(typeof to === "object" && "name" in to && titled.has(to.name)).toBe(true);
    }
  });
});
