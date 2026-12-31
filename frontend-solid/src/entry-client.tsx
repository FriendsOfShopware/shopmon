import { hydrate, render } from "@solidjs/web";

import "./app.css";
import { App } from "./App";

const root = document.getElementById("app")!;

// Prerendered pages (/account/login) hydrate; the /app shell is client-rendered
// into an empty fallback page, like the Vue build's dist/app/index.html.
if (root.firstElementChild) {
  hydrate(() => <App />, root);
} else {
  render(() => <App />, root);
}
