// Small shadcn ports with no headless behaviour: card, input, badge, separator.
import type { JSX } from "@solidjs/web";
import { cva, type VariantProps } from "class-variance-authority";
import { omit, type ParentProps } from "solid-js";
import { Dynamic } from "@solidjs/web";

import { cn } from "@/lib/utils";

type ClassProps = ParentProps<{ class?: string }>;

export const Card = (props: ClassProps) => (
  <div
    data-slot="card"
    class={cn("bg-card text-card-foreground flex flex-col gap-6 rounded-xl border py-6 shadow-sm", props.class)}
  >
    {props.children}
  </div>
);

export const CardHeader = (props: ClassProps) => (
  <div
    data-slot="card-header"
    class={cn(
      "@container/card-header grid auto-rows-min grid-rows-[auto_auto] items-start gap-1.5 px-6 has-data-[slot=card-action]:grid-cols-[1fr_auto] [.border-b]:pb-6",
      props.class,
    )}
  >
    {props.children}
  </div>
);

export const CardTitle = (props: ClassProps & { as?: string }) => (
  <Dynamic component={props.as ?? "h2"} data-slot="card-title" class={cn("leading-none font-semibold", props.class)}>
    {props.children}
  </Dynamic>
);

export const CardDescription = (props: ClassProps & { "data-testid"?: string }) => (
  <p data-slot="card-description" data-testid={props["data-testid"]} class={cn("text-muted-foreground text-sm", props.class)}>
    {props.children}
  </p>
);

export const CardContent = (props: ClassProps) => (
  <div data-slot="card-content" class={cn("px-6", props.class)}>
    {props.children}
  </div>
);

export function Input(props: JSX.InputHTMLAttributes<HTMLInputElement>) {
  const rest = omit(props, "class");
  return (
    <input
      data-slot="input"
      {...rest}
      class={cn(
        "file:text-foreground placeholder:text-muted-foreground selection:bg-primary selection:text-primary-foreground dark:bg-input/30 border-input h-9 w-full min-w-0 rounded-md border bg-transparent px-3 py-1 text-base shadow-xs transition-[color,box-shadow] outline-none file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm",
        "focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px]",
        "aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive",
        props.class as string,
      )}
    />
  );
}

export const badgeVariants = cva(
  "inline-flex items-center justify-center rounded-full border px-2 py-0.5 text-xs font-medium w-fit whitespace-nowrap shrink-0 [&>svg]:size-3 gap-1 [&>svg]:pointer-events-none focus-visible:border-ring focus-visible:ring-ring/50 focus-visible:ring-[3px] transition-[color,box-shadow] overflow-hidden",
  {
    variants: {
      variant: {
        default: "border-transparent bg-primary text-primary-foreground",
        secondary: "border-transparent bg-secondary text-secondary-foreground",
        destructive: "border-transparent bg-destructive text-white dark:bg-destructive/60",
        outline: "text-foreground",
      },
    },
    defaultVariants: { variant: "default" },
  },
);

export const Badge = (props: ClassProps & VariantProps<typeof badgeVariants>) => (
  <span data-slot="badge" class={cn(badgeVariants({ variant: props.variant }), props.class)}>
    {props.children}
  </span>
);

// Decorative separator; reka's Separator renders the same markup.
export const Separator = (props: { class?: string; orientation?: "horizontal" | "vertical" }) => (
  <div
    role="none"
    data-slot="separator"
    data-orientation={props.orientation ?? "horizontal"}
    class={cn(
      "bg-border shrink-0 data-[orientation=horizontal]:h-px data-[orientation=horizontal]:w-full data-[orientation=vertical]:h-full data-[orientation=vertical]:w-px",
      props.class,
    )}
  />
);

export const Label = (props: ClassProps & { for?: string }) => (
  <label
    data-slot="label"
    for={props.for}
    class={cn(
      "flex items-center gap-2 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50",
      props.class,
    )}
  >
    {props.children}
  </label>
);
