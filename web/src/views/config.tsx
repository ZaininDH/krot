import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows } from "../ui";
import { moduleWord } from "../format";
import { MODULES, type ConfigDoc } from "../types";
import { Button } from "../components/ui/button";
import { Checkbox } from "../components/ui/checkbox";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Textarea } from "../components/ui/textarea";

type Session = { login: string; role: string };

const FORM = "grid max-w-[620px] grid-cols-[minmax(180px,max-content)_1fr] items-center gap-x-4 gap-y-3";

// Конфигурация живёт на сервере: панель задаёт её в этом разделе, сервер
// сохраняет и отдаёт агенту с каждым репортом (план переезда 2026-12-16).
// Публикация в git — переходный шаг, если на сервере задан токен.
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

  if (state === "loading") return <SkeletonRows rows={8} />;

  return (
    <>
      <ErrNote err={err} />
      <PanelCard title="Текущая конфигурация" hint="агент получает её при каждом репорте; версия строго растёт">
        {current && current.config ? (
          <>
            <div className="fs-xs text-muted-foreground mb-3">
              версия {current.config_version}, опубликовал {current.published_by || "—"}
            </div>
            <pre className="rounded-md bg-secondary p-4 fs-xs font-mono text-muted-foreground whitespace-pre-wrap break-words m-0">
              {JSON.stringify(current.config, null, 2)}
            </pre>
          </>
        ) : (
          <Empty text="конфигурации ещё нет" hint="первое сохранение задаёт интервал, модули и адреса" />
        )}
      </PanelCard>

      {doc ? (
        <PanelCard title="Новая версия">
          <div className={FORM}>
            <Label htmlFor="cfleet" className="fs-xs">
              идентификатор парка
            </Label>
            <Input
              id="cfleet"
              value={doc.fleet_id}
              onChange={(e) => setDoc({ ...doc, fleet_id: e.target.value })}
              disabled={!can}
            />
            <Label htmlFor="cver" className="fs-xs">
              версия конфигурации
            </Label>
            <Input
              id="cver"
              inputMode="numeric"
              value={doc.config_version}
              onChange={(e) => setDoc({ ...doc, config_version: Number(e.target.value) || 0 })}
            />
            <Label htmlFor="cint" className="fs-xs">
              как часто агент отправляет данные (секунд)
            </Label>
            <Input
              id="cint"
              inputMode="numeric"
              value={doc.interval_sec}
              onChange={(e) => setDoc({ ...doc, interval_sec: Number(e.target.value) || 0 })}
              disabled={!can}
            />
            <Label htmlFor="coff" className="fs-xs">
              считать офлайн после (секунд)
            </Label>
            <Input
              id="coff"
              inputMode="numeric"
              value={doc.offline_after_sec}
              onChange={(e) => setDoc({ ...doc, offline_after_sec: Number(e.target.value) || 0 })}
              disabled={!can}
            />
            <Label htmlFor="cpanel" className="fs-xs">
              адрес панели
            </Label>
            <Input id="cpanel" value={doc.panel} onChange={(e) => setDoc({ ...doc, panel: e.target.value })} disabled={!can} />
            <Label htmlFor="cchannel" className="fs-xs">
              канал обновлений
            </Label>
            <EnumSelect
              value={doc.channel}
              onChange={(v) => setDoc({ ...doc, channel: v })}
              ariaLabel="канал обновлений"
              disabled={!can}
              className="w-[220px]"
              options={[
                { value: "stable", label: "stable" },
                { value: "beta", label: "beta" },
              ]}
            />
            <Label htmlFor="cend" className="fs-xs">
              адреса серверов (по строке)
            </Label>
            <Textarea
              id="cend"
              rows={3}
              value={endpoints}
              onChange={(e) => setEndpoints(e.target.value)}
              disabled={!can}
            />
            <div className="fs-xs" id="cmod-label">
              модули сбора
            </div>
            <div className="flex flex-wrap gap-x-4 gap-y-2" role="group" aria-labelledby="cmod-label">
              {MODULES.map((m) => (
                <div key={m} className="flex items-center gap-2.5">
                  <Checkbox
                    id={"cmod-" + m}
                    checked={modules.includes(m)}
                    disabled={!can}
                    onCheckedChange={(v) => setModules(v === true ? [...modules, m] : modules.filter((x) => x !== m))}
                  />
                  <label htmlFor={"cmod-" + m} className="fs-xs text-muted-foreground">
                    {moduleWord(m)}
                  </label>
                </div>
              ))}
            </div>
          </div>
          <div className="flex flex-wrap items-center gap-3 pt-5">
            {can ? (
              <>
                <Button onClick={publish}>сохранить версию {doc.config_version}</Button>
                <span className="fs-xs text-muted-foreground">версия должна быть выше текущей</span>
              </>
            ) : (
              <div className="fs-xs text-muted-foreground">изменение конфигурации — только для оператора</div>
            )}
          </div>
        </PanelCard>
      ) : null}
    </>
  );
}
