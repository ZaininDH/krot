import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, ErrNote, Section, Skeleton } from "../ui";
import { MODULES, type ConfigDoc } from "../types";

type Session = { login: string; role: string };

// Конфигурация публикуется сервером: панель отправляет тело, сервер проверяет
// и подписывает ключом config (spec §4). Секретов в теле нет.
export function Config(props: { session: Session }) {
  const [current, setCurrent] = useState<{ config_version: number; published_by: string; config?: ConfigDoc } | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [doc, setDoc] = useState<ConfigDoc | null>(null);
  const [endpoints, setEndpoints] = useState("");
  const [modules, setModules] = useState<string[]>(MODULES);

  const can = props.session.role === "operator";

  useEffect(() => {
    setState("loading");
    api<{ config_version: number; published_by: string; config?: ConfigDoc }>("GET", "/config")
      .then((d) => {
        setCurrent(d);
        const base = d.config ?? {
          fleet_id: "krot-office",
          config_version: d.config_version + 1,
          interval_sec: 7200,
          offline_after_sec: 10800,
          modules: MODULES,
          endpoints: ["https://krot.zaininlab.ru"],
          panel: "https://krot.zaininlab.ru",
          channel: "stable",
        };
        setDoc({ ...base, config_version: d.config_version + 1 });
        setEndpoints((d.config?.endpoints ?? ["https://krot.zaininlab.ru"]).join("\n"));
        setModules(d.config?.modules ?? MODULES);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  }, []);

  async function publish() {
    if (!doc) return;
    const body = { ...doc, modules, endpoints: endpoints.split("\n").map((x) => x.trim()).filter((x) => x !== "") };
    try {
      await api("POST", "/config", body);
      setErr(null);
    } catch (e) {
      setErr(e as ApiError);
      return;
    }
  }

  if (state === "loading") return <Skeleton rows={8} />;

  return (
    <>
      <ErrNote err={err} />
      <Section label="published">
        {current && current.config ? (
          <>
            <pre className="body">{JSON.stringify(current.config, null, 2)}</pre>
            <div className="small">
              версия {current.config_version}, опубликовал {current.published_by || "—"}
            </div>
          </>
        ) : (
          <Empty text="конфигурации ещё нет" hint="первая публикация задаёт интервал, модули и адреса" />
        )}
      </Section>

      {doc ? (
        <Section label="config">
          <div className="form">
            <label htmlFor="cfleet">fleet_id</label>
            <input
              id="cfleet"
              value={doc.fleet_id}
              onChange={(e) => setDoc({ ...doc, fleet_id: e.target.value })}
              disabled={!can}
            />
            <label htmlFor="cver">config_version</label>
            <input
              id="cver"
              inputMode="numeric"
              value={doc.config_version}
              onChange={(e) => setDoc({ ...doc, config_version: Number(e.target.value) || 0 })}
            />
            <label htmlFor="cint">интервал (сек)</label>
            <input
              id="cint"
              inputMode="numeric"
              value={doc.interval_sec}
              onChange={(e) => setDoc({ ...doc, interval_sec: Number(e.target.value) || 0 })}
              disabled={!can}
            />
            <label htmlFor="coff">offline после (сек)</label>
            <input
              id="coff"
              inputMode="numeric"
              value={doc.offline_after_sec}
              onChange={(e) => setDoc({ ...doc, offline_after_sec: Number(e.target.value) || 0 })}
              disabled={!can}
            />
            <label htmlFor="cpanel">панель</label>
            <input id="cpanel" value={doc.panel} onChange={(e) => setDoc({ ...doc, panel: e.target.value })} disabled={!can} />
            <label htmlFor="cchannel">канал</label>
            <select
              id="cchannel"
              value={doc.channel}
              onChange={(e) => setDoc({ ...doc, channel: e.target.value })}
              disabled={!can}
            >
              <option value="stable">stable</option>
              <option value="beta">beta</option>
            </select>
            <label htmlFor="cend">адреса (по строке)</label>
            <textarea
              id="cend"
              rows={3}
              value={endpoints}
              onChange={(e) => setEndpoints(e.target.value)}
              disabled={!can}
            />
            <label htmlFor="cmod">модули</label>
            <div className="mods" id="cmod">
              {MODULES.map((m) => (
                <label key={m} className="check">
                  <input
                    type="checkbox"
                    checked={modules.includes(m)}
                    disabled={!can}
                    onChange={(e) =>
                      setModules(e.target.checked ? [...modules, m] : modules.filter((x) => x !== m))
                    }
                  />
                  {m}
                </label>
              ))}
            </div>
            {can ? (
              <div className="wide actions">
                <button onClick={publish}>опубликовать версию {doc.config_version}</button>
                <span className="hint">версия должна быть выше опубликованной</span>
              </div>
            ) : (
              <div className="wide hint">публикация — только для operator</div>
            )}
          </div>
        </Section>
      ) : null}
    </>
  );
}
