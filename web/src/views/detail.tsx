import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Empty, ErrNote, KV, Section, Skeleton } from "../ui";
import { MODULES, type DetailResp, type FieldDef, type Location, type Person } from "../types";

type Session = { login: string; role: string };

// Значение поля пишет только оператор; агентные поля сюда не попадают (spec §18).
function FieldControl(props: {
  def: FieldDef;
  value: string;
  people: Person[];
  locations: Location[];
  canWrite: boolean;
  onSave: (defId: number, v: string) => void;
}) {
  const def = props.def;
  const [value, setValue] = useState(props.value);
  const [note, setNote] = useState("");

  useEffect(() => {
    setValue(props.value);
    setNote("");
  }, [props.value]);

  function commit(v: string) {
    // optimistic: поле меняется сразу, откат показывается сообщением
    setValue(v);
    setNote("сохраняем…");
    props.onSave(def.id, v);
    setNote("сохранено");
  }

  const opts = def.options.split("\n").filter((x) => x !== "");
  const id = "f" + def.id;

  return (
    <>
      <label className="label" htmlFor={id}>
        {def.name}
        {def.required ? " *" : ""}
      </label>
      <div className="rowfield">
        {def.type === "text" ? (
          <input id={id} value={value} onChange={(e) => setValue(e.target.value)} onBlur={() => commit(value)} />
        ) : null}
        {def.type === "number" ? (
          <input
            id={id}
            inputMode="decimal"
            value={value}
            onChange={(e) => setValue(e.target.value)}
            onBlur={() => commit(value)}
          />
        ) : null}
        {def.type === "date" ? (
          <input id={id} type="date" value={value} onChange={(e) => commit(e.target.value)} />
        ) : null}
        {def.type === "bool" ? (
          <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
            <option value="">—</option>
            <option value="true">да</option>
            <option value="false">нет</option>
          </select>
        ) : null}
        {def.type === "select" ? (
          <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
            <option value="">—</option>
            {opts.map((o) => (
              <option key={o} value={o}>
                {o}
              </option>
            ))}
          </select>
        ) : null}
        {def.type === "person" ? (
          <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
            <option value="">—</option>
            {props.people.map((p) => (
              <option key={p.id} value={String(p.id)}>
                {p.name}
              </option>
            ))}
          </select>
        ) : null}
        {def.type === "location" ? (
          <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
            <option value="">—</option>
            {props.locations.map((l) => (
              <option key={l.id} value={String(l.id)}>
                {l.city}
                {l.room ? " / " + l.room : ""}
              </option>
            ))}
          </select>
        ) : null}
        {!props.canWrite ? <span className="hint">только чтение</span> : null}
        {note ? <span className={note === "сохраняем…" ? "hint" : "ok-note"}>{note}</span> : null}
      </div>
    </>
  );
}

// Разбор снимка: «не собралось» и «пустой модуль» — разные строки (spec §18).
// Вложенность (memory.slots[], disks[]) разворачивается в пунктирные ключи:
// String(array) дал бы «[object Object]».
function flatten(v: unknown, prefix: string, out: { k: string; v: string }[]) {
  if (Array.isArray(v)) {
    if (v.length === 0) {
      out.push({ k: prefix + " (пустой список)", v: "" });
      return;
    }
    v.forEach((item, i) => {
      const p = prefix ? prefix + "." + (i + 1) : String(i + 1);
      if (item !== null && typeof item === "object") flatten(item, p, out);
      else out.push({ k: p, v: String(item) });
    });
    return;
  }
  if (v !== null && typeof v === "object") {
    const entries = Object.entries(v as Record<string, unknown>);
    if (entries.length === 0) {
      out.push({ k: prefix + " (пустой модуль)", v: "" });
      return;
    }
    for (const [k, x] of entries) {
      const p = prefix ? prefix + "." + k : k;
      if (x === "" || x === null || x === undefined) continue;
      if (typeof x === "object") flatten(x, p, out);
      else out.push({ k: p, v: String(x) });
    }
    return;
  }
  out.push({ k: prefix, v: String(v) });
}

function HwTable(props: { hw: Record<string, unknown> }) {
  const rows: { module: string; k: string; v: string }[] = [];
  for (const m of MODULES) {
    const body = props.hw[m];
    if (body === undefined) continue; // модуль не собирался: строки нет
    const local: { k: string; v: string }[] = [];
    flatten(body, "", local);
    for (const r of local) rows.push({ module: m, k: r.k, v: r.v });
  }
  if (rows.length === 0) return null;
  return (
    <table>
      <thead>
        <tr>
          <th>модуль</th>
          <th>поле</th>
          <th>значение</th>
        </tr>
      </thead>
      <tbody>
        {rows.map((r, i) => (
          <tr key={r.module + r.k + i}>
            <td className="small">{r.module}</td>
            <td className="label">{r.k}</td>
            <td className={r.v === "" ? "empty" : "mono"}>{r.v}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

export function DeviceDetail(props: { code: string; session: Session }) {
  const [data, setData] = useState<DetailResp | null>(null);
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
  const [events, setEvents] = useState<any[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [busy, setBusy] = useState(false);
  const [reason, setReason] = useState("");
  const [linkCode, setLinkCode] = useState("");

  const load = useCallback(async () => {
    setState("loading");
    try {
      const d = await api<DetailResp>("GET", "/devices/" + props.code);
      setData(d);
      setErr(null);
      const evs = await api<{ events: any[] | null }>("GET", "/events?device_id=" + d.device.id + "&limit=50");
      setEvents(evs.events);
    } catch (e) {
      setErr(e as ApiError);
    }
    try {
      const f = await api<{ fields: FieldDef[] | null }>("GET", "/fields");
      setDefs(f.fields);
      const p = await api<{ people: Person[] | null }>("GET", "/people");
      setPeople(p.people);
      const l = await api<{ locations: Location[] | null }>("GET", "/locations");
      setLocations(l.locations);
    } catch (e) {
      setErr(e as ApiError);
    }
    setState("ok");
  }, [props.code]);

  useEffect(() => {
    load();
  }, [load]);

  const can = props.session.role === "operator";

  async function act(path: string, body: Record<string, string> = {}) {
    setBusy(true);
    try {
      await api("POST", "/devices/" + props.code + path, body);
      setErr(null);
      await load();
    } catch (e) {
      setErr(e as ApiError);
    }
    setBusy(false);
  }

  async function saveField(defId: number, value: string) {
    try {
      await api("POST", "/devices/" + props.code + "/fields", { field_id: defId, value });
      setErr(null);
      await load();
    } catch (e) {
      setErr(e as ApiError);
    }
  }

  if (state === "loading") return <Skeleton rows={10} />;

  if (!data)
    return (
      <>
        <ErrNote err={err} />
        <Empty text="карточка не получена" hint="проверьте код машины" />
      </>
    );

  const dev = data.device;
  const hw = data.hardware ?? {};

  return (
    <>
      <ErrNote err={err} />
      <div className="crumbs">
        <a href="#/devices">[УСТРОЙСТВА]</a> / <span className="code">{dev.code}</span>
      </div>

      <Section label="device">
        <div className="grid">
          <KV k="код" v={dev.code} />
          <KV k="hostname" v={dev.hostname} />
          <KV k="источник" v={dev.source === "agent" ? "агент" : "ручная запись"} />
          <KV
            k="состояние"
            v={
              <span className={"dot " + dev.state}>
                <span>{dev.state === "active" ? "одобрено" : dev.state === "pending" ? "ожидает" : dev.state}</span>
              </span>
            }
          />
          {dev.block_reason ? <KV k="причина блока" v={dev.block_reason} /> : null}
          <KV k="агент uuid" v={dev.agent_uuid} />
          <KV k="живость" v={
            <span className={"dot " + (data.online ? "online" : "offline")}>
              <span>{data.online ? "живо" : "offline"}</span>
            </span>
          } />
          <KV k="последний репорт" v={ago(dev.last_report_at)} />
          <KV k="создано" v={fmtStamp(dev.created_at)} />
          <KV k="одобрено" v={fmtStamp(dev.approved_at)} />
        </div>
        {can ? (
          <div className="actions">
            {dev.state === "pending" ? (
              <button onClick={() => act("/approve")} disabled={busy}>
                одобрить
              </button>
            ) : null}
            {dev.state === "blocked" ? (
              <button onClick={() => act("/unblock")} disabled={busy}>
                разблокировать
              </button>
            ) : null}
            {dev.state !== "blocked" ? (
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  act("/block", { reason });
                }}
                className="inline-form"
              >
                <label className="label" htmlFor="reason">
                  причина блока
                </label>
                <input id="reason" value={reason} onChange={(e) => setReason(e.target.value)} />
                <button type="submit" disabled={busy || reason === ""}>
                  заблокировать
                </button>
              </form>
            ) : null}
            <button
              onClick={() => {
                if (confirm("отозвать credential? агент перестанет отправлять данные.")) act("/revoke");
              }}
              disabled={busy}
            >
              отозвать credential
            </button>
          </div>
        ) : null}
      </Section>

      <Section label="hardware">
        {Object.keys(hw).length === 0 ? <Empty text="железа нет" hint="агент ещё не прислал снимок" /> : <HwTable hw={hw} />}
      </Section>

      <Section label="account">
        {!defs || defs.length === 0 ? (
          <Empty text="полей нет" hint="определения создаются в [СПРАВОЧНИКАХ]" />
        ) : (
          <div className="form">
            {defs.map((d) => (
              <FieldControl
                key={d.id}
                def={d}
                value={data.fields?.find((v) => v.field_def_id === d.id)?.value ?? ""}
                people={people ?? []}
                locations={locations ?? []}
                canWrite={can}
                onSave={saveField}
              />
            ))}
          </div>
        )}
      </Section>

      <Section label="geo">
        <div className="grid">
          <KV k="наблюдаемый ip" v={dev.seen_public_ip} />
          <KV k="наблюдаемый город" v={dev.seen_geo} />
        </div>
        <div className="small">событие machine_left_office — в [СОБЫТИЯХ] ниже</div>
      </Section>

      <Section label="links">
        {dev.linked_device_id ? (
          <div className="dot linked">
            <span>связано с записью id {dev.linked_device_id}</span>
          </div>
        ) : (
          <div className="hint">связи с ручной записью нет</div>
        )}
        {can ? (
          <form
            onSubmit={(e) => {
              e.preventDefault();
              act("/link", { target_code: linkCode });
            }}
            className="inline-form"
          >
            <label className="label" htmlFor="link">
              код машины для связи
            </label>
            <input id="link" value={linkCode} onChange={(e) => setLinkCode(e.target.value)} placeholder="KR-XXXX" />
            <button type="submit" disabled={busy || linkCode === ""}>
              связать
            </button>
            {dev.linked_device_id ? (
              <button type="button" onClick={() => act("/unlink")} disabled={busy}>
                развязать
              </button>
            ) : null}
          </form>
        ) : null}
      </Section>

      <Section label="snapshots">
        {!data.snapshots || data.snapshots.length === 0 ? (
          <Empty text="снимков нет" />
        ) : (
          <table>
            <thead>
              <tr>
                <th>собрано</th>
                <th>принято</th>
                <th className="num">размер</th>
                <th>sha256</th>
              </tr>
            </thead>
            <tbody>
              {data.snapshots.map((s) => (
                <tr key={s.collected_at + s.sha256}>
                  <td>{fmtStamp(s.collected_at)}</td>
                  <td className="small">{fmtStamp(s.accepted_at)}</td>
                  <td className="num">{s.size} Б</td>
                  <td className="small mono">{s.sha256.slice(0, 16)}…</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
        {data.first_snapshot_at ? <div className="small">первый снимок: {fmtStamp(data.first_snapshot_at)}</div> : null}
      </Section>

      <Section label="events">
        {!events || events.length === 0 ? (
          <Empty text="событий по машине нет" />
        ) : (
          <table>
            <thead>
              <tr>
                <th>тип</th>
                <th>актор</th>
                <th>когда</th>
                <th>payload</th>
              </tr>
            </thead>
            <tbody>
              {events.map((e) => (
                <tr key={e.id}>
                  <td className="signal">{e.type}</td>
                  <td>{e.actor}</td>
                  <td className="small">{fmtStamp(e.at)}</td>
                  <td className="small mono">{e.payload}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Section>
    </>
  );
}
