import type { ReactNode } from "react";
import { ApiError } from "./api";

export function Section(props: { label: string; children: ReactNode }) {
  return (
    <section>
      <h2>{props.label}</h2>
      {props.children}
    </section>
  );
}

// Статус: цвет — только сигнал (spec §6). Текст читается без цвета.
export function Dot(props: { state: string }) {
  const words: Record<string, string> = {
    active: "одобрено",
    pending: "ожидает",
    blocked: "заблокировано",
    online: "живо",
    offline: "offline",
    linked: "связано",
  };
  const word = words[props.state] ?? props.state;
  return (
    <span className={"dot " + props.state}>
      <span>{word}</span>
    </span>
  );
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

// Ошибка API: код, сообщение и request_id — всё четыре поля тела (spec §9).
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

export function Field(props: {
  label: string;
  children: ReactNode;
}) {
  return (
    <>
      <div className="label">{props.label}</div>
      <div>{props.children}</div>
    </>
  );
}

export function KV(props: { k: string; v: ReactNode }) {
  return (
    <>
      <div className="k">{props.k}</div>
      <div className={props.v === "" || props.v === undefined ? "empty" : ""}>
        {props.v === "" || props.v === undefined ? "" : props.v}
      </div>
    </>
  );
}
