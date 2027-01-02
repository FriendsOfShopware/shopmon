import { flushPromises, mount } from "@vue/test-utils";
import { expect, it, vi } from "vitest";

import { getEnvironmentStatusEvents } from "@/api/generated";
import { i18n } from "@/i18n";
import DetailStatusHistory from "./DetailStatusHistory.vue";

vi.mock("@/api/generated", () => ({ getEnvironmentStatusEvents: vi.fn() }));
vi.mock("vue-router", () => ({ useRoute: () => ({ params: { environmentId: "7" } }) }));

it("names new problems when the status stayed red", async () => {
  const event = { createdAt: "2027-01-02T00:00:00Z", reasons: [] };
  vi.mocked(getEnvironmentStatusEvents).mockResolvedValue({
    data: [
      { ...event, id: 2, oldStatus: "red", newStatus: "red" },
      { ...event, id: 1, oldStatus: "yellow", newStatus: "red" },
    ],
  } as never);

  const w = mount(DetailStatusHistory, { global: { plugins: [i18n] } });
  await flushPromises();

  expect(w.text()).toContain("New problem while already red");
  expect(w.text()).toContain("yellow → red");
  expect(w.text()).not.toContain("red → red");
});
