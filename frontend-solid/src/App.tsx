// Root: page title from the matched route (the Vue app's useHead + titleKey)
// and the locale reconciliation App.vue does on startup.
import { Title } from "@solidjs/meta";
import { createRouter, useRouteMatches } from "@solidjs/router";
import { onSettled, type ParentProps } from "solid-js";

import { getAccountMe } from "@/api/generated";
import { getToken } from "@/helpers/api";
import { t, type Locale } from "~/i18n";
import { routes } from "~/routes";
import { locale, setLocale } from "~/state/preferences";

export const Router = createRouter({ routes });

function Shell(props: ParentProps) {
  const matches = useRouteMatches();
  const title = () => {
    const key = matches().at(-1)?.route.info?.titleKey as string | undefined;
    return key ? `${t(key)} | Shopmon` : "Shopmon";
  };

  onSettled(() => {
    if (!getToken()) return;
    void getAccountMe().then(({ data }) => {
      if (!data) return;
      if (locale() !== data.locale) setLocale(locale(), true);
      else setLocale(data.locale as Locale, false);
    });
  });

  return (
    <>
      <Title>{title()}</Title>
      {props.children}
    </>
  );
}

// `url` is only read on the server. The router README says a server render
// without a request event follows the configured history (memoryHistory), but
// router 2.0.1 ignores history there and reads this prop instead.
export function App(props: { url?: string }) {
  return <Router url={props.url}>{(p) => <Shell>{p.children}</Shell>}</Router>;
}
