import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Badge, Bar, Empty, EnumSelect, ErrNote, PanelCard, SkeletonRows, Tile } from "../ui";
import { kindWord, pct, size } from "../format";
import type { DevicesResp, Hint, Summary } from "../types";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { Label } from "../components/ui/label";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../components/ui/table";

const ONLINE_AFTER_SEC = 10800; // сервер считает живость по этому порогу (spec §7)

function isOnline(dev: { last_report_at: string }): boolean {
  if (!dev.last_report_at) return false;
  const t = new Date(dev.last_report_at).getTime();
  return !isNaN(t) && Date.now() - t <= ONLINE_AFTER_SEC * 1000;
}

// второстепенные колонки прячутся на узком экране: таблица не растёт в ширину
const SEC = "hidden md:table-cell";

// DeviceTable: одна таблица для группы машин. Колонки подписаны по-человечески,
// память — «занято из всего» с полосой, значение пустое читается как «—».
function DeviceTable(props: { devices: any[]; hints: Record<string, Hint> }) {
  const { devices, hints } = props;
  return (
    <Table>
      <TableHeader>
        <TableRow className="border-b border-border">
          <TableHead className="h-10 fs-xs">Код</TableHead>
          <TableHead className="h-10 fs-xs">Имя машины</TableHead>
          <TableHead className="h-10 fs-xs">За компьютером</TableHead>
          <TableHead className={"h-10 fs-xs " + SEC}>Процессор</TableHead>
          <TableHead className="h-10 fs-xs">Память</TableHead>
          <TableHead className={"h-10 fs-xs " + SEC}>Владелец</TableHead>
          <TableHead className={"h-10 fs-xs " + SEC}>Город / помещение</TableHead>
          <TableHead className={"h-10 fs-xs " + SEC}>RustDesk</TableHead>
          <TableHead className="h-10 fs-xs">Агент</TableHead>
          <TableHead className="h-10 fs-xs">Последний репорт</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {devices.map((d) => {
          const h: Hint | undefined = hints[String(d.id)];
          const used = h ? h.used_mb : 0;
          return (
            <TableRow
              key={d.id}
              className="cursor-pointer"
              onClick={() => (location.hash = "#/device/" + d.code)}
            >
              <TableCell className="fs-s font-mono font-semibold text-link-code whitespace-nowrap">
                <a href={"#/device/" + d.code}>{d.code}</a>
              </TableCell>
              <TableCell className={"fs-s whitespace-nowrap " + (d.hostname ? "" : "text-muted-foreground/60")}>
                {d.hostname || "—"}
              </TableCell>
              <TableCell className={"fs-s " + (h?.user ? "" : "text-muted-foreground/60")}>{h?.user ?? "—"}</TableCell>
              <TableCell className={"fs-s " + SEC + " " + (h?.cpu ? "" : "text-muted-foreground/60")} title={h?.cpu}>
                {h?.cpu ?? "—"}
              </TableCell>
              <TableCell className="fs-s">
                {h?.memory_mb ? (
                  <div className="w-[130px]">
                    <div className="fs-xs text-muted-foreground mb-1">
                      {size(used)} из {size(h.memory_mb)}
                    </div>
                    <Bar pct={pct(used, h.memory_mb)} />
                  </div>
                ) : (
                  <span className="text-muted-foreground/60">—</span>
                )}
              </TableCell>
              <TableCell className={"fs-s " + SEC + " " + (h?.owner ? "" : "text-muted-foreground/60")}>
                {h?.owner ?? "—"}
              </TableCell>
              <TableCell className={"fs-s " + SEC + " " + (h?.city ? "" : "text-muted-foreground/60")}>
                {h?.city ? h.city + (h.room ? " / " + h.room : "") : "—"}
              </TableCell>
              <TableCell className={"fs-s font-mono " + SEC + " " + (h?.rustdesk_id ? "" : "text-muted-foreground/60")}>
                {h?.rustdesk_id ?? "—"}
              </TableCell>
              <TableCell className={"fs-s font-mono whitespace-nowrap " + (h?.agent_version ? "" : "text-muted-foreground/60")}>
                {h?.agent_version ?? "—"}
              </TableCell>
              <TableCell className="fs-s whitespace-nowrap">
                {ago(d.last_report_at)}
                {d.last_report_at ? <div className="fs-xs text-muted-foreground mt-0.5">{fmtStamp(d.last_report_at)}</div> : null}
              </TableCell>
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

export function Devices() {
  const [data, setData] = useState<DevicesResp | null>(null);
  const [summary, setSummary] = useState<Summary | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [q, setQ] = useState("");
  const [fState, setFState] = useState("");
  const [fCity, setFCity] = useState("");

  const load = useCallback(async () => {
    const params = new URLSearchParams();
    if (q) params.set("q", q);
    if (fState) params.set("state", fState);
    if (fCity) params.set("city", fCity);
    const qs = params.toString();
    try {
      const d = await api<DevicesResp>("GET", "/devices" + (qs ? "?" + qs : ""));
      setData(d);
      setErr(null);
      setState("ok");
    } catch (e) {
      setErr(e as ApiError);
      setState("ok");
    }
    try {
      setSummary(await api<Summary>("GET", "/summary"));
    } catch {
      /* сводка не срывает список: она своя секция */
    }
  }, [q, fState, fCity]);

  useEffect(() => {
    load();
    const t = setInterval(load, 60000);
    return () => clearInterval(t);
  }, [load]);

  const devices = data?.devices ?? [];
  const hints = data?.hints ?? {};

  // Группировка: сначала те, по кому нужно действие, потом живые, потом молчащие.
  const pending = devices.filter((d) => d.state === "pending");
  const blocked = devices.filter((d) => d.state === "blocked");
  const online = devices.filter((d) => d.state !== "pending" && d.state !== "blocked" && isOnline(d));
  const offline = devices.filter((d) => d.state !== "pending" && d.state !== "blocked" && !isOnline(d));
  const byTime = (a: any, b: any) => (a.last_report_at < b.last_report_at ? 1 : -1);
  online.sort(byTime);
  offline.sort(byTime);

  return (
    <>
      <div className="grid gap-3 mb-6 grid-cols-[repeat(auto-fit,minmax(180px,1fr))]">
        <Tile k="Всего машин" v={summary?.total ?? devices.length} />
        <Tile k="Онлайн" v={online.length} sub="репорт был за последние 3 часа" />
        <Tile k="Офлайн" v={offline.length} sub="тихих машин" />
        <Tile k="Ожидают одобрения" v={pending.length} sub="агент прислал, оператор ещё не решил" />
        {blocked.length > 0 ? <Tile k="Заблокировано" v={blocked.length} sub="агенту отказано" /> : null}
        {summary && summary.no_data_share > 0 ? (
          <Tile
            k="Машин без данных"
            v={Math.round(summary.no_data_share * 100) + "%"}
            sub="ни одного снимка"
          />
        ) : null}
      </div>

      <div className="mb-6 flex flex-wrap items-center gap-x-3 gap-y-2">
        <Label htmlFor="q" className="fs-xs">
          поиск
        </Label>
        <Input
          id="q"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="код, hostname, пользователь, MAC, серийник"
          className="w-[320px] fs-s"
        />
        <Label htmlFor="fs" className="fs-xs">
          состояние
        </Label>
        <EnumSelect
          value={fState}
          onChange={setFState}
          ariaLabel="состояние машины"
          className="w-[170px]"
          options={[
            { value: "", label: "все" },
            { value: "pending", label: "ожидает" },
            { value: "active", label: "одобрено" },
            { value: "blocked", label: "заблокировано" },
          ]}
        />
        <Label htmlFor="fc" className="fs-xs">
          город
        </Label>
        <Input id="fc" value={fCity} onChange={(e) => setFCity(e.target.value)} placeholder="город" className="w-[170px] fs-s" />
        <span className="fs-xs text-muted-foreground">обновление каждые 60 с</span>
      </div>

      <ErrNote err={err} />

      {state === "loading" ? <SkeletonRows rows={8} /> : null}

      {state === "ok" && devices.length === 0 ? (
        <Empty
          text="устройств нет"
          hint="агент регистрируется сам: установка одной командой. Ручные записи создаются в карточке."
        />
      ) : null}

      {state === "ok" && pending.length > 0 ? (
        <PanelCard title="Ожидают одобрения" hint="агент прислал данные, код закреплён. Одобрение открывает репорты.">
          <DeviceTable devices={pending} hints={hints} />
          <div className="flex flex-wrap gap-2 px-4 pt-4">
            {pending.map((d) => (
              <Button key={d.id} size="sm" onClick={() => (location.hash = "#/device/" + d.code)}>
                одобрить {d.code}
              </Button>
            ))}
          </div>
        </PanelCard>
      ) : null}

      {state === "ok" && online.length > 0 ? (
        <PanelCard title="Онлайн">
          <DeviceTable devices={online} hints={hints} />
        </PanelCard>
      ) : null}

      {state === "ok" && offline.length > 0 ? (
        <PanelCard title="Офлайн" hint="репорт не приходил больше 3 часов: машина выключена, сеть недоступна, агент остановлен">
          <DeviceTable devices={offline} hints={hints} />
        </PanelCard>
      ) : null}

      {state === "ok" && blocked.length > 0 ? (
        <PanelCard title="Заблокировано">
          <Table>
            <TableHeader>
              <TableRow className="border-b border-border">
                <TableHead className="h-10 fs-xs">Код</TableHead>
                <TableHead className="h-10 fs-xs">Имя машины</TableHead>
                <TableHead className="h-10 fs-xs">Причина</TableHead>
                <TableHead className="h-10 fs-xs">Последний репорт</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {blocked.map((d) => (
                <TableRow
                  key={d.id}
                  className="cursor-pointer"
                  onClick={() => (location.hash = "#/device/" + d.code)}
                >
                  <TableCell className="fs-s font-mono font-semibold text-link-code whitespace-nowrap">
                    <a href={"#/device/" + d.code}>{d.code}</a>
                  </TableCell>
                  <TableCell className="fs-s whitespace-nowrap">{d.hostname}</TableCell>
                  <TableCell className="fs-s">
                    <Badge className="border-warn/40 bg-warn/10 text-warn">{d.block_reason || "причина не указана"}</Badge>
                  </TableCell>
                  <TableCell className="fs-s text-muted-foreground">{ago(d.last_report_at)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </PanelCard>
      ) : null}

      {state === "ok" && summary && summary.by_city && summary.by_city.length > 0 ? (
        <PanelCard title="По городам и помещениям">
          <Table>
            <TableHeader>
              <TableRow className="border-b border-border">
                <TableHead className="h-10 fs-xs">Город</TableHead>
                <TableHead className="h-10 fs-xs">Помещение</TableHead>
                <TableHead className="h-10 fs-xs">Тип</TableHead>
                <TableHead className="h-10 fs-xs text-right tabular-nums">Машин</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {summary.by_city.map((c, i) => (
                <TableRow key={c.city + c.room + i}>
                  <TableCell className="fs-s">{c.city}</TableCell>
                  <TableCell className={"fs-s " + (c.room ? "" : "text-muted-foreground/60")}>{c.room || "—"}</TableCell>
                  <TableCell className="fs-s text-muted-foreground">{kindWord(c.kind)}</TableCell>
                  <TableCell className="fs-s text-right tabular-nums whitespace-nowrap">{c.count}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </PanelCard>
      ) : null}
    </>
  );
}

