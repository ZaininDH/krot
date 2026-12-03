import { useEffect, useState } from "react";
import { api, fmtStamp, ApiError } from "../api";
import { Badge, Card, Empty, ErrNote, Skeleton } from "../ui";
import { eventWord, payloadText } from "../format";

const TYPES = [
  "",
  "enroll",
  "approve",
  "block",
  "unblock",
  "credential_revoked",
  "credential_reissued",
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
        <label htmlFor="etype">событие</label>
        <select id="etype" value={type} onChange={(e) => setType(e.target.value)}>
          {TYPES.map((t) => (
            <option key={t} value={t}>
              {t === "" ? "все" : eventWord(t)}
            </option>
          ))}
        </select>
        <label htmlFor="eactor">кто</label>
        <input id="eactor" value={actor} onChange={(e) => setActor(e.target.value)} placeholder="имя оператора" />
        <label htmlFor="edev">код машины (id)</label>
        <input id="edev" inputMode="numeric" value={device} onChange={(e) => setDevice(e.target.value)} />
        <span className="hint">200 последних</span>
      </div>

      {state === "loading" ? <Skeleton rows={8} /> : null}

      {state === "ok" && (!events || events.length === 0) ? (
        <Empty text="событий нет" hint="журнал пишется на каждое изменение и на каждый репорт" />
      ) : null}

      {state === "ok" && events && events.length > 0 ? (
        <Card title="Журнал" hint="обыдные события приглушены, заметные (железо, уезд, блок, отзыв) — акцентом">
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Событие</th>
                  <th scope="col">Машина</th>
                  <th scope="col">Кто</th>
                  <th scope="col">Когда</th>
                  <th scope="col">Подробности</th>
                </tr>
              </thead>
              <tbody>
                {events.map((e) => {
                  const code = codes[String(e.device_id)];
                  return (
                    <tr key={e.id}>
                      <td>
                        <Badge
                          text={eventWord(e.type)}
                          muted={!["hardware_changed", "machine_left_office", "block", "credential_revoked", "approve"].includes(e.type)}
                        />
                      </td>
                      <td className="code">
                        {e.device_id ? (code ? <a href={"#/device/" + code}>{code}</a> : e.device_id) : "—"}
                      </td>
                      <td>{e.actor}</td>
                      <td className="small">{fmtStamp(e.at)}</td>
                      <td className="small">{payloadText(e.payload)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </Card>
      ) : null}
    </>
  );
}
