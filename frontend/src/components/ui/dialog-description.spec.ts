import { describe, expect, it } from "vitest";

const sources = import.meta.glob<string>("/src/**/*.vue", {
  query: "?raw",
  import: "default",
  eager: true,
});

const dialogs = Object.entries(sources).filter(
  ([path, source]) =>
    /<(Dialog|DialogScroll|Sheet)Content\b/.test(source) &&
    // The wrappers around reka-ui's own content component.
    !/\/ui\/(dialog|sheet)\//.test(path),
);

// Screen readers announce a dialog by its title and description. Use
// class="sr-only" when the text would add nothing for sighted users.
describe("dialogs and sheets", () => {
  it.each(dialogs)("%s has a title and a description", (_path, source) => {
    expect(source).toMatch(/<(Dialog|Sheet)Title\b/);
    expect(source).toMatch(/<(Dialog|Sheet)Description\b/);
  });
});
