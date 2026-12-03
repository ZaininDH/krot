import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtSize, ApiError } from "../api";
import { Empty, ErrNote, Section, Skeleton } from "../ui";
import type { DevicesResp, Hint, Summary } from "../types";

const ONLINE_AFTER_SEC = 10800; // сервер считает живость по этому порогу (spec §7)

function isOnline(dev: { last_report_at: string }): boolean {
  if (!dev.last_report_at) return false;
  const t = new Date(dev.last_report_at).getTime();
  return !isNaN(t) && Date.now() - t <= ONLINE_AFTER_SEC * 1000;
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
      /* сводка не срывает таблицу: она своя секция */
    }
  }, [q, fState, fCity]);

  useEffect(() => {
    load();
    const t = setInterval(load, 60000);
    return () => clearInterval(t);
  }, [load]);

  const devices = data?.devices ?? [];
  const hints = data?.hints ?? {};
  const online = devices.filter(isOnline).length;
  const offline = summary?.offline?.length ?? devices.length - online;
  const left = summary?.machine_left_office?.length ?? 0;

  return (
    <>
      <div className="signal" style={{ marginBottom: 12 }}>
        <span className="label">всего</span> {summary?.total ?? devices.length}
        <span className="label" style={{ marginLeft: 16 }}>живо</span> {online}
        <span className="label" style={{ marginLeft: 16 }}>offline</span> {offline}
        <span className="label" style={{ marginLeft: 16 }}>machine_left_office</span> {left}
        {summary && summary.no_data_share > 0 ? (
          <span className="label" style={{ marginLeft: 16 }}>
            нет данных {Math.round(summary.no_data_share * 100)}%
          </span>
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
          hint="агент регистрируется сам: krot-agent install. Ручные записи создаются в карточке."
        />
      ) : null}

      {state === "ok" && devices.length > 0 ? (
        <div className="tblwrap">
          <table>
          <thead>
            <tr>
              <th>код</th>
              <th>hostname</th>
              <th>состояние</th>
              <th>живость</th>
              <th>город / помещение</th>
              <th>владелец</th>
              <th>пользователь</th>
              <th>CPU</th>
              <th className="num">RAM</th>
              <th className="num">свободно</th>
              <th>RustDesk</th>
              <th>последний репорт</th>
            </tr>
          </thead>
          <tbody>
            {devices.map((d) => {
              const h: Hint | undefined = hints[String(d.id)];
              return (
                <tr
                  key={d.id}
                  className="clickable"
                  onClick={() => (location.hash = "#/device/" + d.code)}
                >
                  <td className="code">
                    <a href={"#/device/" + d.code}>{d.code}</a>
                  </td>
                  <td className="host">{d.hostname || "—"}</td>
                  <td>
                    {d.state === "blocked" && d.block_reason ? (
                      <span className="dot blocked" title={d.block_reason}>
                        <span>заблокировано: {d.block_reason}</span>
                      </span>
                    ) : (
                      <span className={"dot " + d.state}>
                        <span>{d.state === "active" ? "одобрено" : d.state === "pending" ? "ожидает" : d.state}</span>
                      </span>
                    )}
                  </td>
                  <td>
                    <span className={"dot " + (isOnline(d) ? "online" : "offline")}>
                      <span>{isOnline(d) ? "живо" : "offline"}</span>
                    </span>
                  </td>
                  <td className={h?.city ? "" : "empty"}>{h?.city ? h.city + (h.room ? " / " + h.room : "") : ""}</td>
                  <td className={h?.owner ? "" : "empty"}>{h?.owner ?? ""}</td>
                  <td className={"c-sec " + (h?.user ? "" : "empty")}>{h?.user ?? ""}</td>
                  <td className={"c-sec " + (h?.cpu ? "" : "empty")}>{h?.cpu ?? ""}</td>
                  <td className="c-sec num">{h?.memory_mb ? fmtSize(h.memory_mb) : "—"}</td>
                  <td className="c-sec num">{h?.free_mb ? fmtSize(h.free_mb) : "—"}</td>
                  <td className={"c-sec " + (h?.rustdesk_id ? "" : "empty")}>
                    {h?.rustdesk_id ? h.rustdesk_id + " " + (h.rustdesk_version ?? "") : ""}
                  </td>
                  <td className="small">{ago(d.last_report_at)}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
        </div>
      ) : null}

      {summary && summary.offline && summary.offline.length > 0 ? (
        <Section label="offline">
          <table>
            <thead>
              <tr>
                <th>код</th>
                <th>hostname</th>
                <th>последний репорт</th>
              </tr>
            </thead>
            <tbody>
              {summary.offline.map((o) => (
                <tr key={o.id}>
                  <td className="code">
                    <a href={"#/device/" + o.code}>{o.code}</a>
                  </td>
                  <td className="host">{o.hostname}</td>
                  <td className="small">{ago(o.last_report_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Section>
      ) : null}

      {summary && summary.by_city && summary.by_city.length > 0 ? (
        <Section label="по городам">
          <table>
            <thead>
              <tr>
                <th>город</th>
                <th>помещение</th>
                <th>тип</th>
                <th className="num">машин</th>
              </tr>
            </thead>
            <tbody>
              {summary.by_city.map((c, i) => (
                <tr key={c.city + c.room + i}>
                  <td>{c.city}</td>
                  <td className={c.room ? "" : "empty"}>{c.room}</td>
                  <td className="small">{c.kind}</td>
                  <td className="num">{c.count}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </Section>
      ) : null}
    </>
  );
}
