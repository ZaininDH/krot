import { useEffect, useState } from "react";
import { api, fmtStamp, ApiError } from "../api";
import { Empty, ErrNote, Section, Skeleton } from "../ui";

const TYPES = [
  "",
  "enroll",
  "approve",
  "block",
  "unblock",
  "credential_revoked",
  "link",
  "unlink",
  "field_updated",
  "machine_left_office",
  "hardware_changed",
  "user_login",
  "user_logout",
  "user_added",
  "user_deleted",
  "config_published",
];

type Codes = Record<string, string>;

export function Events() {
  const [events, setEvents] = useState<any[] | null>(null);
  const [codes, setCodes] = useState<Codes>({});
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [type, setType] = useState("");
  const [actor, setActor] = useState("");
  const [device, setDevice] = useState("");

  useEffect(() => {
    api<{ devices: { id: number; code: string }[] | null }>("GET", "/devices?per_page=500")
      .then((d) => {
        const map: Codes = {};
        for (const dev of d.devices ?? []) map[String(dev.id)] = dev.code;
        setCodes(map);
      })
      .catch(() => {
        /* карта кодов украшение: лента читается и без неё */
      });
  }, []);

  useEffect(() => {
    setState("loading");
    const p = new URLSearchParams();
    if (type) p.set("type", type);
    if (actor) p.set("actor", actor);
    if (device) p.set("device_id", device);
    p.set("limit", "200");
    api<{ events: any[] | null }>("GET", "/events?" + p.toString())
      .then((d) => {
        setEvents(d.events);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  }, [type, actor, device]);

  return (
    <>
      <ErrNote err={err} />
      <div className="filters">
        <label htmlFor="etype">тип</label>
        <select id="etype" value={type} onChange={(e) => setType(e.target.value)}>
          {TYPES.map((t) => (
            <option key={t} value={t}>
              {t === "" ? "все" : t}
            </option>
          ))}
        </select>
        <label htmlFor="eactor">актор</label>
        <input id="eactor" value={actor} onChange={(e) => setActor(e.target.value)} placeholder="имя оператора" />
        <label htmlFor="edev">id устройства</label>
        <input id="edev" inputMode="numeric" value={device} onChange={(e) => setDevice(e.target.value)} />
        <span className="hint">200 последних</span>
      </div>

      {state === "loading" ? <Skeleton rows={8} /> : null}

      {state === "ok" && (!events || events.length === 0) ? (
        <Empty text="событий нет" hint="журнал пишется на каждое изменение и на каждый репорт" />
      ) : null}

      {state === "ok" && events && events.length > 0 ? (
        <Section label="events">
          <table>
            <thead>
              <tr>
                <th>id</th>
                <th>тип</th>
                <th>машина</th>
                <th>актор</th>
                <th>когда</th>
                <th>payload</th>
              </tr>
            </thead>
            <tbody>
              {events.map((e) => {
                const code = codes[String(e.device_id)];
                return (
                  <tr key={e.id}>
                    <td className="num">{e.id}</td>
                    <td className="signal">{e.type}</td>
                    <td className="code">
                      {e.device_id ? (code ? <a href={"#/device/" + code}>{code}</a> : e.device_id) : "—"}
                    </td>
                    <td>{e.actor}</td>
                    <td className="small">{fmtStamp(e.at)}</td>
                    <td className="small mono">{e.payload}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </Section>
      ) : null}
    </>
  );
}
