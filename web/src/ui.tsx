import type { ReactNode } from "react";
import { ApiError } from "./api";

// Карточка-секция: заголовок по-русски, подписи и значения внутри.
export function Card(props: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="card">
      <h2>{props.title}</h2>
      {props.hint ? <div className="hint" style={{ marginBottom: 10 }}>{props.hint}</div> : null}
      {props.children}
    </section>
  );
}

// Группа внутри карточки (память, планки,slots) — отдельный подзаголовок.
export function Group(props: { title: string; children: ReactNode }) {
  return (
    <div className="group">
      <h3>{props.title}</h3>
      {props.children}
    </div>
  );
}

export function KV(props: { k: string; v: ReactNode }) {
  const empty = props.v === "" || props.v === undefined || props.v === null;
  return (
    <>
      <div className="k">{props.k}</div>
      <div className={"v" + (empty ? " empty" : "")}>{empty ? "—" : props.v}</div>
    </>
  );
}

export function KVGrid(props: { children: ReactNode }) {
  return <div className="kv">{props.children}</div>;
}

// Плитка сводки: подпись, значение, уточнение и полоса занятого места.
export function Tile(props: { k: string; v: ReactNode; sub?: ReactNode; pct?: number }) {
  return (
    <div className="tile">
      <div className="k">{props.k}</div>
      <div className="v">{props.v}</div>
      {props.sub ? <div className="sub">{props.sub}</div> : null}
      {props.pct !== undefined ? <Bar pct={props.pct} /> : null}
    </div>
  );
}

// Полоса: занятое место. Порог меняет цвет (много занято → предупреждающий,
// почти весь диск → тревожный), ноль — зелёный: место есть.
export function Bar(props: { pct: number }) {
  const p = Math.max(0, Math.min(100, props.pct));
  const cls = p >= 90 ? "bar crit" : p >= 75 ? "bar hot" : "bar";
  return (
    <div className={cls} role="img" aria-label={"занято " + p + "%"}>
      <div className={"fill" + (p === 0 ? " zero" : "")} style={{ width: p + "%" }} />
    </div>
  );
}

// Полоса с подписью: сколько занято и сколько всего.
export function Usage(props: { used: string; total: string; pct: number }) {
  return (
    <>
      <Bar pct={props.pct} />
      <div className="cap">
        занято {props.used} из {props.total} · {props.pct}%
      </div>
    </>
  );
}

// Статус: цвет только как сигнал, текст читается без цвета (spec §6).
const WORDS: Record<string, string> = {
  active: "одобрено",
  pending: "ожидает одобрения",
  blocked: "заблокировано",
  online: "онлайн",
  offline: "офлайн",
  linked: "связано",
};

export function Chip(props: { state: string; text?: string; title?: string }) {
  const word = props.text ?? WORDS[props.state] ?? props.state;
  return (
    <span className={"chip " + props.state} title={props.title}>
      {word}
    </span>
  );
}

export function Badge(props: { text: string; muted?: boolean }) {
  return <span className={"badge" + (props.muted ? " muted" : "")}>{props.text}</span>;
}

export function Skeleton(props: { rows?: number }) {
  const n = props.rows ?? 6;
  const widths = ["w1", "w2", "w3"];
  return (
    <div role="status" aria-label="загрузка">
      {Array.from({ length: n }, (_, i) => (
        <div key={i} className={"skel " + widths[i % widths.length]} />
      ))}
    </div>
  );
}

export function Empty(props: { text: string; hint?: string }) {
  return (
    <div className="empty-state">
      {props.text}
      {props.hint ? <div className="small">{props.hint}</div> : null}
    </div>
  );
}

// Ошибка API: код, сообщение и request_id (spec §9).
export function ErrNote(props: { err: ApiError | null }) {
  if (!props.err) return null;
  return (
    <div className="err" role="alert">
      <div className="code">{props.err.code}</div>
      <div>{props.err.message}</div>
      {props.err.retry_after > 0 ? (
        <div className="small">повтор через {props.err.retry_after} с (Retry-After)</div>
      ) : null}
      {props.err.request_id ? <div className="req">request_id: {props.err.request_id}</div> : null}
    </div>
  );
}
