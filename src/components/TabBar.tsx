import { Moon, Plus, Sun, X } from "lucide-react";
import { Button } from "@/components/ui/button";

interface TabItem {
  id: string;
}

interface TabBarProps {
  tabs: TabItem[];
  activeId: string;
  onSelect: (id: string) => void;
  onCreate: () => void;
  onClose: (id: string) => void;
  dark: boolean;
  toggleTheme: () => void;
}

export default function TabBar({
  tabs,
  activeId,
  onSelect,
  onCreate,
  onClose,
  dark,
  toggleTheme,
}: TabBarProps) {
  return (
    <div className="flex items-center gap-1 border-b border-border bg-background px-2 py-1">
      <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        {tabs.map((tab) => {
          const active = tab.id === activeId;

          return (
            <div
              key={tab.id}
              role="tab"
              tabIndex={0}
              aria-selected={active}
              onClick={() => onSelect(tab.id)}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") {
                  onSelect(tab.id);
                }
              }}
              className={[
                "flex shrink-0 cursor-pointer items-center gap-1 rounded-md px-2 py-1 text-xs select-none",
                active
                  ? "bg-muted text-foreground"
                  : "text-muted-foreground hover:bg-muted/60",
              ].join(" ")}
            >
              <span className="truncate">终端</span>

              <button
                type="button"
                aria-label="关闭窗口"
                onClick={(event) => {
                  event.stopPropagation();
                  onClose(tab.id);
                }}
                className="rounded p-0.5 opacity-60 hover:bg-destructive/10 hover:text-destructive hover:opacity-100"
              >
                <X className="size-3" />
              </button>
            </div>
          );
        })}

        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="size-6 shrink-0"
          onClick={onCreate}
          aria-label="新建窗口"
        >
          <Plus className="size-4" />
        </Button>
      </div>

      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="size-6 shrink-0"
        onClick={toggleTheme}
        aria-label={dark ? "切换到浅色主题" : "切换到深色主题"}
      >
        {dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
      </Button>
    </div>
  );
}
