import type { ReactNode } from "react";
import { ChevronRight } from "lucide-react";
import { Badge as ShBadge } from "./components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "./components/ui/card";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "./components/ui/collapsible";
import { Skeleton } from "./components/ui/skeleton";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "./components/ui/select";
import { cn } from "./lib/utils";
import { ApiError } from "./api";

// Карточка: заголовок, подсказка, содержимое. shadcn Card (p-6) — отступ есть
// у каждого блока карточки, в том числе у форм и рядов.
export function PanelCard(props: { title: string; hint?: string; children: ReactNode; className?: string }) {
  return (
    <Card className={cn("mb-6", props.className)}>
      <CardHeader>
        <CardTitle className="fs-m">{props.title}</CardTitle>
        {props.hint ? <CardDescription className="fs-xs">{props.hint}</CardDescription> : null}
      </CardHeader>
      <CardContent className="px-6 pb-6">
        {props.children}
      </CardContent>
    </Card>
  );
}

// Блок карточки, который сворачивается: заголовок — кнопка с aria-expanded,
// содержимое прячется. Состояние живёт в детали машины и запоминается
// (krot.sections), порядок блоков задаётся id.
export function Section(props: {
  id: string;
  title: string;
  hint?: string;
  open: boolean;
  onOpenChange: (v: boolean) => void;
  children: ReactNode;
}) {
  return (
    <Collapsible open={props.open} onOpenChange={props.onOpenChange} className="mb-6">
      <Card>
        <CollapsibleTrigger asChild>
          <button
            type="button"
            aria-label={(props.open ? "свернуть: " : "развернуть: ") + props.title}
            className="group flex w-full items-center justify-between gap-4 rounded-lg px-6 py-5 text-left transition-colors hover:bg-accent/40 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            <span className="min-w-0">
              <span className="fs-m font-semibold">{props.title}</span>
              {props.hint ? <span className="mt-1 block fs-xs text-muted-foreground">{props.hint}</span> : null}
            </span>
            <ChevronRight
              aria-hidden="true"
              className="size-4 shrink-0 text-muted-foreground transition-transform group-data-[state=open]:rotate-90"
            />
          </button>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <CardContent className="px-6 pb-6">{props.children}</CardContent>
        </CollapsibleContent>
      </Card>
    </Collapsible>
  );
}

// Row: слева название и описание, справа контрол или значение.
export function Row(props: { name: string; desc?: string; children: ReactNode; stack?: boolean }) {
  return (
    <div
      className={cn(
        "flex justify-between gap-6 border-t px-4 py-4 first:border-t-0",
        props.stack ? "items-start" : "items-center"
      )}
    >
      <div className="min-w-0">
        <div className="fs-s font-semibold">{props.name}</div>
        {props.desc ? <div className="fs-xs text-muted-foreground mt-1">{props.desc}</div> : null}
      </div>
      <div className="flex shrink-0 flex-wrap items-center justify-end gap-2">{props.children}</div>
    </div>
  );
}

export function GroupTitle(props: { text: string }) {
  return <div className="fs-s font-semibold text-muted-foreground pt-5 pb-2">{props.text}</div>;
}

export function KVGrid(props: { children: ReactNode }) {
  return <div className="grid grid-cols-[minmax(140px,max-content)_1fr] gap-x-5 gap-y-1.5 items-baseline">{props.children}</div>;
}

export function KV(props: { k: string; v: ReactNode }) {
  const empty = props.v === "" || props.v === undefined || props.v === null;
  return (
    <>
      <div className="fs-xs text-muted-foreground">{props.k}</div>
      <div className={cn("break-words", empty && "text-muted-foreground/60")}>{empty ? "—" : props.v}</div>
    </>
  );
}

// Полоса занятого места: порог меняет цвет (много занято → предупреждающий,
// почти весь диск → тревожный).
export function Bar(props: { pct: number }) {
  const p = Math.max(0, Math.min(100, Math.round(props.pct)));
  const color = p >= 90 ? "bg-offline" : p >= 75 ? "bg-warn" : "bg-primary";
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted" role="img" aria-label={"занято " + p + "%"}>
      <div className={cn("h-full rounded-full transition-all", color)} style={{ width: p + "%" }} />
    </div>
  );
}

export function Usage(props: { used: string; total: string; pct: number }) {
  return (
    <>
      <Bar pct={props.pct} />
      <div className="fs-xs text-muted-foreground mt-1">
        занято {props.used} из {props.total} · {props.pct}%
      </div>
    </>
  );
}

// Плитка сводки: подпись, значение, уточнение, полоса занятого места.
export function Tile(props: { k: string; v: ReactNode; sub?: ReactNode; pct?: number }) {
  return (
    <div className="rounded-md border bg-card p-4">
      <div className="fs-xs text-muted-foreground">{props.k}</div>
      <div className="fs-m font-semibold tabular-nums mt-1 text-balance">{props.v}</div>
      {props.sub ? <div className="fs-xs text-muted-foreground mt-1 break-words">{props.sub}</div> : null}
      {props.pct !== undefined ? <div className="mt-2.5">{<Bar pct={props.pct} />}</div> : null}
    </div>
  );
}

// Статус: точка + слово; цвет только как сигнал, слово читается без цвета (spec §6).
const WORDS: Record<string, string> = {
  active: "одобрено",
  pending: "ожидает одобрения",
  blocked: "заблокировано",
  online: "онлайн",
  offline: "офлайн",
  linked: "связано",
};

const DOT: Record<string, string> = {
  active: "bg-online",
  online: "bg-online",
  offline: "bg-offline",
  pending: "bg-warn",
  blocked: "bg-warn",
  linked: "bg-link-code",
};

const CHIP_INK: Record<string, string> = { offline: "text-offline" };

export function Chip(props: { state: string; text?: string; title?: string }) {
  const word = props.text ?? WORDS[props.state] ?? props.state;
  return (
    <span className={cn("inline-flex items-center gap-2 fs-xs whitespace-nowrap text-muted-foreground", CHIP_INK[props.state])} title={props.title}>
      <span className={cn("size-2 shrink-0 rounded-full", DOT[props.state] ?? "bg-muted-foreground/60")} />
      {word}
    </span>
  );
}

// Бейдж: обычное слово приглушено, заметное событие — акцентом.
export function Badge(props: { accent?: boolean; className?: string; children: ReactNode }) {
  return (
    <ShBadge
      variant="outline"
      className={cn(
        "fs-xs font-normal py-0.5",
        props.accent ? "border-primary/40 bg-primary/10 text-link-code" : "text-muted-foreground",
        props.className
      )}
    >
      {props.children}
    </ShBadge>
  );
}

export function SkeletonRows(props: { rows?: number }) {
  const n = props.rows ?? 6;
  const widths = ["w-[92%]", "w-[74%]", "w-[55%]"];
  return (
    <div role="status" aria-label="загрузка" className="space-y-2.5">
      {Array.from({ length: n }, (_, i) => (
        <Skeleton key={i} className={"h-3.5 rounded " + widths[i % widths.length]} />
      ))}
    </div>
  );
}

export function Empty(props: { text: string; hint?: string }) {
  return (
    <div className="rounded-md border border-dashed p-4 fs-s text-muted-foreground">
      {props.text}
      {props.hint ? <div className="fs-xs mt-1.5">{props.hint}</div> : null}
    </div>
  );
}

// Ошибка API: код, сообщение и request_id (spec §9).
export function ErrNote(props: { err: ApiError | null }) {
  if (!props.err) return null;
  return (
    <div className="mb-4 rounded-md border border-destructive/40 bg-destructive/10 p-4 fs-s" role="alert">
      <div className="font-semibold text-offline">{props.err.code}</div>
      <div className="mt-1">{props.err.message}</div>
      {props.err.retry_after > 0 ? (
        <div className="fs-xs text-muted-foreground mt-1">повтор через {props.err.retry_after} с (Retry-After)</div>
      ) : null}
      {props.err.request_id ? (
        <div className="fs-xs text-muted-foreground mt-1 font-mono">request_id: {props.err.request_id}</div>
      ) : null}
    </div>
  );
}

// Select со значением, которое может быть пустым: Radix не принимает пустой
// value у Item, поэтому пусто кладём под служебным значением.
const NONE = "\u0000none";

export function EnumSelect(props: {
  value: string;
  onChange: (v: string) => void;
  options: { value: string; label: string }[];
  ariaLabel: string;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
}) {
  return (
    <Select
      value={props.value === "" ? NONE : props.value}
      onValueChange={(v) => props.onChange(v === NONE ? "" : v)}
      disabled={props.disabled}
    >
      <SelectTrigger className={cn("w-[220px] fs-s", props.className)} aria-label={props.ariaLabel}>
        <SelectValue placeholder={props.placeholder ?? "—"} />
      </SelectTrigger>
      <SelectContent>
        {props.options.map((o) => (
          <SelectItem key={o.value === "" ? NONE : o.value} value={o.value === "" ? NONE : o.value} className="fs-s">
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
