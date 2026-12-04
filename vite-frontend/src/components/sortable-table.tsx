/**
 * SortableTr — dnd-kit 的可排序表格行(与 MMWX 类似的平滑拖拽动画)。
 * 用法:把表格 tbody 放进 <SortableContext items={ids} strategy={verticalListSortingStrategy}>
 * 并将每个 <tr> 替换为 <SortableTr id={row.id}>。
 */
import React from "react";
import { useSortable } from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";

export function SortableTr({
  id,
  className = "",
  onClick,
  children,
  ...props
}: {
  id: number;
  className?: string;
  onClick?: (event: React.MouseEvent<HTMLTableRowElement>) => void;
  children: React.ReactNode;
} & Omit<React.HTMLAttributes<HTMLTableRowElement>, "id" | "children">) {
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id });

  const style: React.CSSProperties = {
    transform: transform ? CSS.Transform.toString(transform) : undefined,
    transition,
    opacity: isDragging ? 0.4 : 1,
    willChange: isDragging ? "transform" : undefined,
  };

  return (
    <tr
      ref={setNodeRef}
      style={style}
      className={`${className} ${isDragging ? "relative z-10 shadow-lg" : ""}`}
      onClick={onClick}
      {...attributes}
      {...listeners}
      {...props}
    >
      {children}
    </tr>
  );
}
