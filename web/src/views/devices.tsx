import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Bar, Card, Chip, Empty, ErrNote, Skeleton, Tile } from "../ui";
import { kindWord, pct, size } from "../format";
import type { DevicesResp, Hint, Summary } from "../types";

const ONLINE_AFTER_SEC = 10800; // сервер считает живость по этому порогу (spec §7)

function isOnline(dev: { last_report_at: string }): boolean {
  if (!dev.last_report_at) return false;
  const t = new Date(dev.last_report_at).getTime();
  return !isNaN(t) && Date.now() - t <= ONLINE_AFTER_SEC * 1000;
}

// DeviceTable: одна таблица для группы машин. Колонки подписаны по-человечески,
// память — «занято из всего» с полосой, значение пустое читается как «—».
function DeviceTable(props: { devices: any[]; hints: Record<string, Hint> }) {
  const { devices, hints } = props;
  return (
    <div className="tblwrap">
      <table>
        <thead>
          <tr>
            <th scope="col">Код</th>
            <th scope="col">Имя машины</th>
            <th scope="col">За компьютером</th>
            <th scope="col">Процессор</th>
            <th scope="col">Память</th>
            <th className="c-sec">Владелец</th>
            <th className="c-sec">Город / помещение</th>
            <th className="c-sec">RustDesk</th>
            <th scope="col">Последний репорт</th>
          </tr>
        </thead>
        <tbody>
          {devices.map((d) => {
            const h: Hint | undefined = hints[String(d.id)];
            const used = h ? h.memory_mb - h.free_mb : 0;
            return (
              <tr key={d.id} className="clickable" onClick={() => (location.hash = "#/device/" + d.code)}>
                <td className="code">
                  <a href={"#/device/" + d.code}>{d.code}</a>
                </td>
                <td className="host">{d.hostname || "—"}</td>
                <td className={h?.user ? "" : "empty"}>{h?.user ?? ""}</td>
                <td className={"c-sec " + (h?.cpu ? "" : "empty")} title={h?.cpu}>
                  {h?.cpu ?? ""}
                </td>
                <td>
                  {h?.memory_mb ? (
                    <>
                      <div className="small" style={{ marginBottom: 3 }}>
                        {size(used)} из {size(h.memory_mb)}
                      </div>
                      <Bar pct={pct(used, h.memory_mb)} />
                    </>
                  ) : (
                    "—"
                  )}
                </td>
                <td className={"c-sec " + (h?.owner ? "" : "empty")}>{h?.owner ?? ""}</td>
                <td className={"c-sec " + (h?.city ? "" : "empty")}>
                  {h?.city ? h.city + (h.room ? " / " + h.room : "") : ""}
                </td>
                <td className={"c-sec mono " + (h?.rustdesk_id ? "" : "empty")}>{h?.rustdesk_id ? h.rustdesk_id : ""}</td>
                <td className="small">
                  {ago(d.last_report_at)}
                  {d.last_report_at ? <div className="small">{fmtStamp(d.last_report_at)}</div> : null}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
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
      <div className="tiles">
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

      <div className="filters">
        <label htmlFor="q">поиск</label>
        <input
          id="q"
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="код, hostname, пользователь, MAC, серийник"
        />
        <label htmlFor="fs">состояние</label>
        <select id="fs" value={fState} onChange={(e) => setFState(e.target.value)}>
          <option value="">все</option>
          <option value="pending">ожидает</option>
          <option value="active">одобрено</option>
          <option value="blocked">заблокировано</option>
        </select>
        <label htmlFor="fc">город</label>
        <input id="fc" value={fCity} onChange={(e) => setFCity(e.target.value)} placeholder="город" />
        <span className="hint">обновление каждые 60 с</span>
      </div>

      <ErrNote err={err} />

      {state === "loading" ? <Skeleton rows={8} /> : null}

      {state === "ok" && devices.length === 0 ? (
        <Empty
          text="устройств нет"
          hint="агент регистрируется сам: установка одной командой. Ручные записи создаются в карточке."
        />
      ) : null}

      {state === "ok" && pending.length > 0 ? (
        <Card title="Ожидают одобрения" hint="агент прислал данные, код закреплён. Одобрение открывает репорты.">
          <DeviceTable devices={pending} hints={hints} />
          <div className="actions">
            {pending.map((d) => (
              <button key={d.id} onClick={() => (location.hash = "#/device/" + d.code)}>
                одобрить {d.code}
              </button>
            ))}
          </div>
        </Card>
      ) : null}

      {state === "ok" && online.length > 0 ? (
        <Card title="Онлайн">
          <DeviceTable devices={online} hints={hints} />
        </Card>
      ) : null}

      {state === "ok" && offline.length > 0 ? (
        <Card title="Офлайн" hint="репорт не приходил больше 3 часов: машина выключена, сеть недоступна, агент остановлен">
          <DeviceTable devices={offline} hints={hints} />
        </Card>
      ) : null}

      {state === "ok" && blocked.length > 0 ? (
        <Card title="Заблокировано">
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Код</th>
                  <th scope="col">Имя машины</th>
                  <th scope="col">Причина</th>
                  <th scope="col">Последний репорт</th>
                </tr>
              </thead>
              <tbody>
                {blocked.map((d) => (
                  <tr key={d.id} className="clickable" onClick={() => (location.hash = "#/device/" + d.code)}>
                    <td className="code">
                      <a href={"#/device/" + d.code}>{d.code}</a>
                    </td>
                    <td className="host">{d.hostname}</td>
                    <td>
                      <Chip state="blocked" text={d.block_reason || "причина не указана"} />
                    </td>
                    <td className="small">{ago(d.last_report_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      ) : null}

      {state === "ok" && summary && summary.by_city && summary.by_city.length > 0 ? (
        <Card title="По городам и помещениям">
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Город</th>
                  <th scope="col">Помещение</th>
                  <th scope="col">Тип</th>
                  <th scope="col" className="num">Машин</th>
                </tr>
              </thead>
              <tbody>
                {summary.by_city.map((c, i) => (
                  <tr key={c.city + c.room + i}>
                    <td>{c.city}</td>
                    <td className={c.room ? "" : "empty"}>{c.room}</td>
                    <td className="small">{kindWord(c.kind)}</td>
                    <td className="num">{c.count}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      ) : null}
    </>
  );
}
