import { useLocation } from "@solidjs/router";

export default function NotPorted() {
  const location = useLocation();
  return (
    <div class="rounded-xl border border-dashed p-8 text-center text-sm text-muted-foreground">
      <code>{location.pathname}</code> is not part of the Solid 2 prototype. Ported pages:{" "}
      <a class="text-primary underline" href="/account/login">/account/login</a> and{" "}
      <a class="text-primary underline" href="/app/shops">/app/shops</a>.
    </div>
  );
}
