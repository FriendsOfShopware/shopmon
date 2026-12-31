// shadcn-style wrappers over Kobalte 2 (the Solid 2 counterpart of reka-ui).
// Kobalte marks open state with data-expanded / data-closed rather than
// reka's data-[state=open|closed], so the animation classes are adjusted.
import { Dialog } from "@kobalte/core/dialog";
import { DropdownMenu as KDropdown } from "@kobalte/core/dropdown-menu";
import { Popover as KPopover } from "@kobalte/core/popover";
import { type ComponentProps, omit, type ParentProps } from "solid-js";

import { cn } from "@/lib/utils";

const popoverAnim =
  "data-[expanded]:animate-in data-[closed]:animate-out data-[closed]:fade-out-0 data-[expanded]:fade-in-0 data-[closed]:zoom-out-95 data-[expanded]:zoom-in-95 origin-(--kb-menu-content-transform-origin)";

// ---------------------------------------------------------------- dropdown menu

export const DropdownMenu = KDropdown;
export const DropdownMenuTrigger = KDropdown.Trigger;

export function DropdownMenuContent(props: ParentProps<{ class?: string }>) {
  return (
    <KDropdown.Portal>
      <KDropdown.Content
        class={cn(
          "bg-popover text-popover-foreground z-50 min-w-[8rem] overflow-x-hidden overflow-y-auto rounded-md border p-1 shadow-md outline-none",
          popoverAnim,
          props.class,
        )}
      >
        {props.children}
      </KDropdown.Content>
    </KDropdown.Portal>
  );
}

export function DropdownMenuItem(props: ComponentProps<typeof KDropdown.Item> & { class?: string }) {
  const rest = omit(props, "class");
  return (
    <KDropdown.Item
      {...rest}
      class={cn(
        "focus:bg-accent focus:text-accent-foreground data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground relative flex cursor-default items-center gap-2 rounded-sm px-2 py-1.5 text-sm outline-hidden select-none data-[disabled]:pointer-events-none data-[disabled]:opacity-50 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4 [&_svg:not([class*='text-'])]:text-muted-foreground",
        props.class,
      )}
    />
  );
}

export const DropdownMenuLabel = (props: ParentProps<{ class?: string }>) => (
  <div class={cn("px-2 py-1.5 text-sm font-medium", props.class)}>{props.children}</div>
);

export const DropdownMenuSeparator = (props: { class?: string }) => (
  <KDropdown.Separator class={cn("bg-border -mx-1 my-1 h-px border-none", props.class)} />
);

// ---------------------------------------------------------------- popover

export const Popover = KPopover;
export const PopoverTrigger = KPopover.Trigger;

export function PopoverContent(props: ParentProps<{ class?: string }>) {
  return (
    <KPopover.Portal>
      <KPopover.Content
        class={cn(
          "bg-popover text-popover-foreground z-50 w-72 rounded-md border p-4 shadow-md outline-hidden",
          popoverAnim.replace("--kb-menu", "--kb-popover"),
          props.class,
        )}
      >
        {props.children}
      </KPopover.Content>
    </KPopover.Portal>
  );
}

// ---------------------------------------------------------------- sheet (dialog)

export function Sheet(
  props: ParentProps<{
    open: boolean;
    onOpenChange: (open: boolean) => void;
    title: string;
    description: string;
    class?: string;
    style?: Record<string, string>;
  }>,
) {
  return (
    <Dialog open={props.open} onOpenChange={props.onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay class="data-[expanded]:animate-in data-[closed]:animate-out data-[closed]:fade-out-0 data-[expanded]:fade-in-0 fixed inset-0 z-50 bg-black/80" />
        <Dialog.Content
          style={props.style}
          class={cn(
            "bg-background data-[expanded]:animate-in data-[closed]:animate-out fixed inset-y-0 left-0 z-50 flex h-full w-3/4 flex-col gap-4 border-r shadow-lg transition ease-in-out data-[closed]:slide-out-to-left data-[expanded]:slide-in-from-left data-[closed]:duration-300 data-[expanded]:duration-500 sm:max-w-sm",
            props.class,
          )}
        >
          <div class="sr-only">
            <Dialog.Title>{props.title}</Dialog.Title>
            <Dialog.Description>{props.description}</Dialog.Description>
          </div>
          {props.children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog>
  );
}
