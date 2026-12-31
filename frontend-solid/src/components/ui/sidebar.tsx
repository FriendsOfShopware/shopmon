// Port of the shadcn sidebar pieces AppLayout uses. Same classes and data
import type { JSX } from "@solidjs/web";
// attributes as the Vue version; state lives in a context created by the provider.
import { cva, type VariantProps } from "class-variance-authority";
import {
  createContext,
  createSignal,
  onSettled,
  omit,
  useContext,

  type ParentProps,
} from "solid-js";

import { cn } from "@/lib/utils";
import { t } from "~/i18n";
import { Button } from "./button";
import { Sheet } from "./overlays";
import { Separator } from "./primitives";
import IconPanelLeft from "~icons/lucide/panel-left";

const COOKIE = "sidebar_state";
const COOKIE_MAX_AGE = 60 * 60 * 24 * 7;

interface SidebarCtx {
  state: () => "expanded" | "collapsed";
  isMobile: () => boolean;
  openMobile: () => boolean;
  setOpenMobile: (v: boolean) => void;
  toggle: () => void;
}

const SidebarContext = createContext<SidebarCtx>();
export const useSidebar = () => useContext(SidebarContext);

type ClassProps = ParentProps<{ class?: string }>;

export function SidebarProvider(props: ClassProps) {
  const defaultOpen = import.meta.env.SSR || !document.cookie.includes(`${COOKIE}=false`);
  const [open, setOpen] = createSignal(defaultOpen);
  const [openMobile, setOpenMobile] = createSignal(false);
  const [isMobile, setIsMobile] = createSignal(false);

  onSettled(() => {
    const mq = matchMedia("(max-width: 768px)");
    setIsMobile(mq.matches);
    const onMq = (e: MediaQueryListEvent) => setIsMobile(e.matches);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "b" && (e.metaKey || e.ctrlKey)) {
        e.preventDefault();
        ctx.toggle();
      }
    };
    mq.addEventListener("change", onMq);
    window.addEventListener("keydown", onKey);
    return () => {
      mq.removeEventListener("change", onMq);
      window.removeEventListener("keydown", onKey);
    };
  });

  const ctx: SidebarCtx = {
    state: () => (open() ? "expanded" : "collapsed"),
    isMobile,
    openMobile,
    setOpenMobile,
    toggle() {
      if (isMobile()) return setOpenMobile(!openMobile());
      const next = !open();
      setOpen(next);
      document.cookie = `${COOKIE}=${next}; path=/; max-age=${COOKIE_MAX_AGE}`;
    },
  };

  return (
    <SidebarContext value={ctx}>
      <div
        data-slot="sidebar-wrapper"
        style={{ "--sidebar-width": "16rem", "--sidebar-width-icon": "3rem" }}
        class={cn("group/sidebar-wrapper has-data-[variant=inset]:bg-sidebar flex min-h-svh w-full", props.class)}
      >
        {props.children}
      </div>
    </SidebarContext>
  );
}

export function Sidebar(props: ClassProps & { collapsible?: "offcanvas" | "icon" }) {
  const sb = useSidebar();
  const collapsible = () => props.collapsible ?? "offcanvas";
  return (
    <>
      {sb.isMobile() ? (
        <Sheet
          open={sb.openMobile()}
          onOpenChange={sb.setOpenMobile}
          title={t("common.sidebar")}
          description={t("common.mobileSidebarDescription")}
          class="bg-sidebar text-sidebar-foreground w-(--sidebar-width) p-0"
          style={{ "--sidebar-width": "18rem" }}
        >
          <div class="flex h-full w-full flex-col">{props.children}</div>
        </Sheet>
      ) : (
        <div
          class="group peer text-sidebar-foreground hidden md:block"
          data-slot="sidebar"
          data-state={sb.state()}
          data-collapsible={sb.state() === "collapsed" ? collapsible() : ""}
          data-variant="sidebar"
          data-side="left"
        >
          <div class="relative w-(--sidebar-width) bg-transparent transition-[width] duration-200 ease-linear group-data-[collapsible=offcanvas]:w-0 group-data-[collapsible=icon]:w-(--sidebar-width-icon)" />
          <div
            class={cn(
              "fixed inset-y-0 z-10 hidden h-svh w-(--sidebar-width) transition-[left,right,width] duration-200 ease-linear md:flex",
              "left-0 group-data-[collapsible=offcanvas]:left-[calc(var(--sidebar-width)*-1)]",
              "group-data-[collapsible=icon]:w-(--sidebar-width-icon) group-data-[side=left]:border-r",
              props.class,
            )}
          >
            <div data-sidebar="sidebar" class="bg-sidebar flex h-full w-full flex-col">
              {props.children}
            </div>
          </div>
        </div>
      )}
    </>
  );
}

const slot = (name: string, base: string, tag: "div" | "ul" | "li" | "main" = "div") =>
  function SidebarSlot(props: ClassProps) {
    const attrs = { "data-slot": `sidebar-${name}`, "data-sidebar": name, class: cn(base, props.class) };
    switch (tag) {
      case "ul":
        return <ul {...attrs}>{props.children}</ul>;
      case "li":
        return <li {...attrs}>{props.children}</li>;
      case "main":
        return <main {...attrs}>{props.children}</main>;
      default:
        return <div {...attrs}>{props.children}</div>;
    }
  };

export const SidebarHeader = slot("header", "flex flex-col gap-2 p-2");
export const SidebarFooter = slot("footer", "flex flex-col gap-2 p-2");
export const SidebarContent = slot(
  "content",
  "flex min-h-0 flex-1 flex-col gap-2 overflow-auto group-data-[collapsible=icon]:overflow-hidden",
);
export const SidebarGroup = slot("group", "relative flex w-full min-w-0 flex-col p-2");
export const SidebarGroupContent = slot("group-content", "w-full text-sm");
export const SidebarGroupLabel = slot(
  "group-label",
  "text-sidebar-foreground/70 ring-sidebar-ring flex h-8 shrink-0 items-center rounded-md px-2 text-xs font-medium outline-hidden transition-[margin,opacity] duration-200 ease-linear focus-visible:ring-2 [&>svg]:size-4 [&>svg]:shrink-0 group-data-[collapsible=icon]:-mt-8 group-data-[collapsible=icon]:opacity-0",
);
export const SidebarMenu = slot("menu", "flex w-full min-w-0 flex-col gap-1", "ul");
export const SidebarMenuItem = slot("menu-item", "group/menu-item relative", "li");
export const SidebarMenuBadge = slot(
  "menu-badge",
  "text-sidebar-foreground pointer-events-none absolute right-1 flex h-5 min-w-5 items-center justify-center rounded-md px-1 text-xs font-medium tabular-nums select-none peer-hover/menu-button:text-sidebar-accent-foreground peer-data-[active=true]/menu-button:text-sidebar-accent-foreground peer-data-[size=sm]/menu-button:top-1 peer-data-[size=default]/menu-button:top-1.5 peer-data-[size=lg]/menu-button:top-2.5 group-data-[collapsible=icon]:hidden",
);
export const SidebarInset = slot(
  "inset",
  "bg-background relative flex min-w-0 w-full flex-1 flex-col overflow-x-hidden",
  "main",
);

export const SidebarSeparator = (props: { class?: string }) => (
  <Separator class={cn("bg-sidebar-border mx-2 w-auto data-[orientation=horizontal]:w-auto", props.class)} />
);

export const sidebarMenuButtonVariants = cva(
  "peer/menu-button flex w-full items-center gap-2 overflow-hidden rounded-md p-2 text-left text-sm outline-hidden ring-sidebar-ring transition-[width,height,padding] hover:bg-sidebar-accent hover:text-sidebar-accent-foreground focus-visible:ring-2 active:bg-sidebar-accent active:text-sidebar-accent-foreground disabled:pointer-events-none disabled:opacity-50 group-has-data-[sidebar=menu-action]/menu-item:pr-8 aria-disabled:pointer-events-none aria-disabled:opacity-50 data-[active=true]:bg-sidebar-accent data-[active=true]:font-medium data-[active=true]:text-sidebar-accent-foreground data-[expanded]:hover:bg-sidebar-accent data-[expanded]:hover:text-sidebar-accent-foreground group-data-[collapsible=icon]:size-8! group-data-[collapsible=icon]:p-2! [&>span:last-child]:truncate [&>svg]:size-4 [&>svg]:shrink-0",
  {
    variants: {
      size: { default: "h-8 text-sm", sm: "h-7 text-xs", lg: "h-12 text-sm group-data-[collapsible=icon]:p-0!" },
    },
    defaultVariants: { size: "default" },
  },
);

// Link flavour of SidebarMenuButton (replaces `as-child` + RouterLink).
export function SidebarMenuLink(
  props: JSX.AnchorHTMLAttributes<HTMLAnchorElement> &
    VariantProps<typeof sidebarMenuButtonVariants> & { isActive?: boolean },
) {
  const rest = omit(props, "class", "size", "isActive");
  return (
    <a
      data-slot="sidebar-menu-button"
      data-sidebar="menu-button"
      data-size={props.size ?? "default"}
      data-active={props.isActive ? "true" : undefined}
      {...rest}
      class={cn(sidebarMenuButtonVariants({ size: props.size }), props.class as string)}
    />
  );
}

export function SidebarTrigger(props: { class?: string }) {
  const sb = useSidebar();
  return (
    <Button
      data-sidebar="trigger"
      variant="ghost"
      size="icon"
      class={cn("h-7 w-7", props.class)}
      onClick={() => sb.toggle()}
    >
      <IconPanelLeft />
      <span class="sr-only">{t("common.toggleSidebar")}</span>
    </Button>
  );
}

export function SidebarRail() {
  const sb = useSidebar();
  return (
    <button
      type="button"
      data-sidebar="rail"
      aria-label={t("common.toggleSidebar")}
      tabindex={-1}
      title={t("common.toggleSidebar")}
      class="hover:after:bg-sidebar-border absolute inset-y-0 z-20 hidden w-4 -translate-x-1/2 transition-all ease-linear group-data-[side=left]:-right-4 after:absolute after:inset-y-0 after:left-1/2 after:w-[2px] sm:flex in-data-[side=left]:cursor-w-resize [[data-side=left][data-state=collapsed]_&]:cursor-e-resize hover:group-data-[collapsible=offcanvas]:bg-sidebar group-data-[collapsible=offcanvas]:translate-x-0 group-data-[collapsible=offcanvas]:after:left-full [[data-side=left][data-collapsible=offcanvas]_&]:-right-2"
      onClick={() => sb.toggle()}
    />
  );
}
