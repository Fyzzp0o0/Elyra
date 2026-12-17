// 就地展开式下拉(与入口服务器选择框同款交互):触发器点击后,
// 面板在触发器下方就地展开(非浮层 Portal),样式与桥接 Select
// 的列表一致。保留 Dropdown/DropdownTrigger/DropdownMenu/
// DropdownItem API,原调用方零改动。
import * as React from "react";

import { cn } from "@/lib/utils";

type Placement = "bottom-start" | "bottom-end" | "top-start" | "top-end";

interface DropdownContextValue {
  align: "start" | "end";
  isExpanded: boolean;
  setIsExpanded: (value: boolean) => void;
  containerRef: React.RefObject<HTMLDivElement>;
  menuRef: React.RefObject<HTMLDivElement>;
}

const DropdownContext = React.createContext<DropdownContextValue | null>(null);

export interface DropdownProps {
  children: React.ReactNode;
  placement?: Placement;
}

export function Dropdown({
  children,
  placement = "bottom-start",
}: DropdownProps) {
  const containerRef = React.useRef<HTMLDivElement>(null);
  const menuRef = React.useRef<HTMLDivElement>(null);
  const [isExpanded, setIsExpanded] = React.useState(false);

  React.useEffect(() => {
    if (!isExpanded) {
      return;
    }

    const handlePointerDown = (event: MouseEvent | TouchEvent) => {
      const container = containerRef.current;
      const menu = menuRef.current;

      if (!container) {
        return;
      }

      const target = event.target;

      if (!(target instanceof Node)) {
        return;
      }

      if (container.contains(target) || menu?.contains(target)) {
        return;
      }

      setIsExpanded(false);
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setIsExpanded(false);
      }
    };

    document.addEventListener("mousedown", handlePointerDown);
    document.addEventListener("touchstart", handlePointerDown);
    document.addEventListener("keydown", handleKeyDown);

    return () => {
      document.removeEventListener("mousedown", handlePointerDown);
      document.removeEventListener("touchstart", handlePointerDown);
      document.removeEventListener("keydown", handleKeyDown);
    };
  }, [isExpanded]);

  return (
    <DropdownContext.Provider
      value={{
        align: placement.endsWith("end") ? "end" : "start",
        isExpanded,
        setIsExpanded,
        containerRef,
        menuRef,
      }}
    >
      <div ref={containerRef} className="relative inline-flex max-w-full">
        {children}
      </div>
    </DropdownContext.Provider>
  );
}

export function DropdownTrigger({ children }: { children: React.ReactNode }) {
  const ctx = React.useContext(DropdownContext);

  if (!ctx) {
    return <>{children}</>;
  }

  return (
    <button
      aria-expanded={ctx.isExpanded}
      aria-haspopup="menu"
      className="inline-flex max-w-full items-center border-0 bg-transparent p-0 text-left"
      type="button"
      onClick={(e) => {
        // 在触发器自身消费点击:既能展开,又不会冒泡触发所在行的
        // onClick;子内容不得再调用 stopPropagation(会吞掉本次 toggle)。
        e.stopPropagation();
        ctx.setIsExpanded(!ctx.isExpanded);
      }}
      onKeyDown={(e) => e.stopPropagation()}
    >
      {children}
    </button>
  );
}

export interface DropdownMenuProps {
  "aria-label"?: string;
  className?: string;
  children: React.ReactNode;
}

export function DropdownMenu({ children, className }: DropdownMenuProps) {
  const ctx = React.useContext(DropdownContext);

  if (!ctx || !ctx.isExpanded) {
    return null;
  }

  return (
    <div
      ref={ctx.menuRef}
      aria-label="菜单"
      className={cn(
        "absolute z-50 max-h-72 w-full min-w-40 overflow-y-auto rounded-md border border-divider bg-background p-1 shadow-md [&::-webkit-scrollbar]:hidden [-ms-overflow-style:none] [scrollbar-width:none]",
        ctx.align === "end" ? "right-0" : "left-0",
        "top-full mt-1",
        className,
      )}
      role="menu"
    >
      {children}
    </div>
  );
}

export interface DropdownItemProps {
  children: React.ReactNode;
  className?: string;
  color?: "default" | "danger";
  /** Close the menu after pressing (it stays open by default). */
  closeOnSelect?: boolean;
  onPress?: () => void;
  startContent?: React.ReactNode;
}

export function DropdownItem({
  children,
  className,
  color = "default",
  closeOnSelect,
  onPress,
  startContent,
}: DropdownItemProps) {
  const ctx = React.useContext(DropdownContext);

  return (
    <button
      className={cn(
        "flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm text-foreground hover:bg-default-100",
        color === "danger" ? "text-danger hover:bg-danger/10" : "",
        className,
      )}
      type="button"
      onClick={() => {
        onPress?.();
        if (closeOnSelect) {
          ctx?.setIsExpanded(false);
        }
      }}
    >
      {startContent}
      <span className="min-w-0 flex-1 truncate">{children}</span>
    </button>
  );
}

export function DropdownMenuLabel({ children }: { children: React.ReactNode }) {
  return (
    <div className="px-2 pb-1 pt-1.5 text-xs text-default-500">{children}</div>
  );
}

export function DropdownMenuSeparator() {
  return <div className="my-1 h-px w-full bg-divider" />;
}
