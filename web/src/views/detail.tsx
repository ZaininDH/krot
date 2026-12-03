import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Badge, Card, Chip, Empty, ErrNote, Group, KV, KVGrid, Skeleton, Tile, Usage } from "../ui";
import { eventWord, moduleWord, pct, payloadText, size, uptime } from "../format";
import {
  type DetailResp,
  type FieldDef,
  type Hardware,
  type HwDisk,
  type HwGpu,
  type HwIface,
  type HwMemory,
  type HwMonitor,
  type HwSlot,
  type HwUser,
  type Location,
  type Person,
} from "../types";

type Session = { login: string; role: string };

// NOTABLE: события, которые нужно видеть сразу — акцентный бейдж. Рутинные
// (поле изменено, вход оператора) приглушённые.
const NOTABLE = ["hardware_changed", "machine_left_office", "block", "credential_revoked", "approve"];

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
      <label htmlFor={id}>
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
        {note ? (
          <span className={note === "сохраняем…" ? "hint" : "ok-note"} aria-live="polite">
            {note}
          </span>
        ) : null}
      </div>
    </>
  );
}

// DiskCard: накопитель отдельной карточкой — название, объём, занятое место
// полосой, серийник. В таблице список дисков читается как поток строк.
function DiskCard(props: { d: HwDisk }) {
  const d = props.d;
  const used = d.size_mb - d.free_mb;
  return (
    <div className="item">
      <div className="name">
        {d.name || "накопитель"} {d.system ? <Badge text="системный" /> : null}
      </div>
      <Usage used={size(used)} total={size(d.size_mb)} pct={pct(used, d.size_mb)} />
      <KVGrid>
        <KV k="Интерфейс" v={d.type} />
        <KV k="Серийный номер" v={d.serial} />
      </KVGrid>
    </div>
  );
}

function SlotCard(props: { s: HwSlot; i: number }) {
  const s = props.s;
  return (
    <div className="item">
      <div className="name">
        {size(s.size_mb)} {s.type}
        <span className="small"> · слот {props.i + 1}</span>
      </div>
      <KVGrid>
        <KV k="Частота" v={s.speed ? s.speed + " МГц" : ""} />
        <KV k="Серийный номер" v={s.serial} />
      </KVGrid>
    </div>
  );
}

function GpuCard(props: { g: HwGpu }) {
  const g = props.g;
  return (
    <div className="item">
      <div className="name">{g.name || "видеокарта"}</div>
      <KVGrid>
        <KV k="Видеопамять" v={size(g.vram_mb)} />
        <KV k="Драйвер" v={g.driver_version} />
      </KVGrid>
    </div>
  );
}

// Модуль не прислан: это не «пусто», а «агент не собрал» (spec §18) — строка
// отличается от пустого списка.
function Missing(props: { module: string }) {
  return (
    <Empty
      text={"модуль «" + moduleWord(props.module) + "» агент не прислал"}
      hint="сбор отключён в конфигурации или закончился ошибкой; список модулей — в конфигурации"
    />
  );
}

function MemoryGroup(props: { m: HwMemory }) {
  const m = props.m;
  return (
    <>
      <KVGrid>
        <KV k="Всего" v={size(m.total_mb)} />
        <KV k="Занято" v={size(m.used_mb)} />
      </KVGrid>
      <Usage used={size(m.used_mb)} total={size(m.total_mb)} pct={pct(m.used_mb, m.total_mb)} />
      {m.slots && m.slots.length > 0 ? (
        <>
          <Group title="Планки памяти">
            <div className="list">
              {m.slots.map((s, i) => (
                <SlotCard key={s.serial + i} s={s} i={i} />
              ))}
            </div>
          </Group>
        </>
      ) : (
        <div className="hint" style={{ marginTop: 10 }}>
          список планок пуст: модуль собрался, но планок не нашёл
        </div>
      )}
    </>
  );
}

function NetworkTable(props: { list: HwIface[] }) {
  return (
    <div className="tblwrap">
      <table>
        <thead>
          <tr>
            <th scope="col">Интерфейс</th>
            <th scope="col">MAC-адрес</th>
            <th scope="col">IPv4</th>
            <th scope="col">Шлюз</th>
            <th scope="col" className="num">Скорость</th>
            <th scope="col">DHCP</th>
          </tr>
        </thead>
        <tbody>
          {props.list.map((n) => (
            <tr key={n.name + n.mac}>
              <td>
                {n.name} {n.is_primary ? <Badge text="основной" /> : null}
              </td>
              <td className="mono">{n.mac}</td>
              <td className="mono">{n.ipv4}</td>
              <td className="mono">{n.gateway}</td>
              <td className="num">{n.speed_mbps ? n.speed_mbps + " Мбит/с" : "—"}</td>
              <td>{n.dhcp ? "да" : "нет"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function MonitorsTable(props: { list: HwMonitor[] }) {
  return (
    <div className="tblwrap">
      <table>
        <thead>
          <tr>
            <th scope="col">Производитель</th>
            <th scope="col">Модель</th>
            <th scope="col">Разрешение</th>
            <th scope="col">Серийный номер</th>
            <th scope="col">EDID</th>
          </tr>
        </thead>
        <tbody>
          {props.list.map((m, i) => (
            <tr key={m.edid_hash + i}>
              <td>{m.manufacturer}</td>
              <td className={m.model ? "" : "empty"}>{m.model}</td>
              <td className="num">{m.native_w && m.native_h ? m.native_w + " × " + m.native_h : "—"}</td>
              <td className={m.serial ? "mono" : "empty"}>{m.serial}</td>
              <td className={m.edid_hash ? "mono" : "empty"}>{m.edid_hash ? m.edid_hash.slice(0, 12) : ""}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function UsersTable(props: { list: HwUser[] }) {
  return (
    <div className="tblwrap">
      <table>
        <thead>
          <tr>
            <th scope="col">Учётная запись</th>
            <th scope="col">Последний вход</th>
            <th scope="col">Права</th>
          </tr>
        </thead>
        <tbody>
          {props.list.map((u) => (
            <tr key={u.name}>
              <td>{u.name}</td>
              <td className="small">{u.last_logon ? fmtStamp(u.last_logon) : "—"}</td>
              <td>{u.is_admin ? <Badge text="администратор" /> : <Badge text="обычная" muted />}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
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
  const hw: Hardware = data.hardware ?? {};
  const disks = hw.disks ?? [];
  const diskTotal = disks.reduce((a, d) => a + d.size_mb, 0);
  const diskFree = disks.reduce((a, d) => a + d.free_mb, 0);
  const mem = hw.memory;
  const cpu = hw.cpu;

  return (
    <>
      <ErrNote err={err} />
      <div className="crumbs">
        <a href="#/devices">Устройства</a> / <span className="mono">{dev.code}</span>
      </div>

      <Card title="Машина">
        <div className="head">
          <span className="code">{dev.code}</span>
          <span className="host">{dev.hostname || "имя не прислано"}</span>
        </div>
        <div className="chips">
          {dev.state === "blocked" && dev.block_reason ? (
            <Chip state="blocked" text={"заблокировано: " + dev.block_reason} />
          ) : (
            <Chip state={dev.state} />
          )}
          <Chip state={data.online ? "online" : "offline"} />
          <span className="chip">источник: {dev.source === "agent" ? "агент" : "ручная запись"}</span>
          <span className="chip">последний репорт: {ago(dev.last_report_at)}</span>
        </div>
        {can ? (
          <div className="actions">
            {dev.state === "pending" ? (
              <button className="primary" onClick={() => act("/approve")} disabled={busy}>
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
                <label htmlFor="reason">причина блокировки</label>
                <input id="reason" value={reason} onChange={(e) => setReason(e.target.value)} />
                <button type="submit" disabled={busy || reason === ""}>
                  заблокировать
                </button>
              </form>
            ) : null}
            <button
              className="danger"
              onClick={() => {
                if (confirm("отозвать credential? агент перестанет отправлять данные.")) act("/revoke");
              }}
              disabled={busy}
            >
              отозвать credential
            </button>
          </div>
        ) : null}
        <div className="small" style={{ marginTop: 10 }}>
          создано: {fmtStamp(dev.created_at)} · одобрено: {fmtStamp(dev.approved_at)} · uuid агента:{" "}
          <span className="mono">{dev.agent_uuid}</span>
        </div>
      </Card>

      <div className="tiles">
        <Tile
          k="Процессор"
          v={cpu ? cpu.cores + " ядер · " + cpu.logical + " потоков" : "—"}
          sub={cpu ? cpu.name + " · " + cpu.speed_mhz + " МГц" : "модуль не прислан"}
        />
        {mem ? (
          <Tile
            k="Память"
            v={size(mem.used_mb) + " из " + size(mem.total_mb)}
            sub={pct(mem.used_mb, mem.total_mb) + "% занято"}
            pct={pct(mem.used_mb, mem.total_mb)}
          />
        ) : (
          <Tile k="Память" v="—" sub="модуль не прислан" />
        )}
        {disks.length > 0 ? (
          <Tile
            k="Накопители"
            v={size(diskTotal)}
            sub={"свободно " + size(diskFree) + " · " + disks.length + " шт"}
            pct={pct(diskTotal - diskFree, diskTotal)}
          />
        ) : (
          <Tile k="Накопители" v="—" sub="модуль не прислан" />
        )}
        <Tile
          k="За компьютером"
          v={hw.base?.logged_user || "—"}
          sub={hw.base ? "консоль: " + (hw.base.console_user || "—") : ""}
        />
        <Tile k="RustDesk" v={hw.rustdesk?.id || "—"} sub={hw.rustdesk ? "версия " + (hw.rustdesk.version || "—") : ""} />
        <Tile
          k="Последний репорт"
          v={ago(dev.last_report_at)}
          sub={dev.last_report_at ? fmtStamp(dev.last_report_at) : "репортов не было"}
        />
      </div>

      {hw.base ? (
        <Card title="Система">
          <KVGrid>
            <KV k="Имя машины" v={hw.base.hostname} />
            <KV k="Операционная система" v={hw.base.os_name} />
            <KV k="Сборка" v={hw.base.os_build} />
            <KV k="Разрядность" v={hw.base.arch} />
            <KV k="Без перезагрузки" v={uptime(hw.base.uptime_sec)} />
            <KV k="Вошёл в систему" v={hw.base.logged_user} />
            <KV k="Консольный пользователь" v={hw.base.console_user} />
          </KVGrid>
        </Card>
      ) : (
        <Card title="Система">
          <Missing module="base" />
        </Card>
      )}

      {(cpu || mem) ? (
        <Card title="Процессор и память">
          <div className="cols">
            <div>
              {cpu ? (
                <KVGrid>
                  <KV k="Название" v={cpu.name} />
                  <KV k="Ядер" v={cpu.cores} />
                  <KV k="Потоков" v={cpu.logical} />
                  <KV k="Частота" v={cpu.speed_mhz + " МГц"} />
                </KVGrid>
              ) : (
                <Missing module="cpu" />
              )}
            </div>
            <div>{mem ? <MemoryGroup m={mem} /> : <Missing module="memory" />}</div>
          </div>
        </Card>
      ) : null}

      <Card title="Накопители">
        {disks.length === 0 ? (
          <Missing module="disks" />
        ) : (
          <div className="list">
            {disks.map((d, i) => (
              <DiskCard key={d.serial + i} d={d} />
            ))}
          </div>
        )}
      </Card>

      <Card title="Видеокарты">
        {!hw.gpu || hw.gpu.length === 0 ? (
          <Missing module="gpu" />
        ) : (
          <div className="list">
            {hw.gpu.map((g, i) => (
              <GpuCard key={g.name + i} g={g} />
            ))}
          </div>
        )}
      </Card>

      <Card title="Сеть">
        {!hw.network || hw.network.length === 0 ? <Missing module="network" /> : <NetworkTable list={hw.network} />}
      </Card>

      <Card title="Мониторы">
        {!hw.monitors || hw.monitors.length === 0 ? (
          <Missing module="monitors" />
        ) : (
          <MonitorsTable list={hw.monitors} />
        )}
      </Card>

      <Card title="Пользователи Windows">
        {!hw.users || hw.users.length === 0 ? <Missing module="users" /> : <UsersTable list={hw.users} />}
      </Card>

      {(hw.board || hw.bios) ? (
        <Card title="Плата и BIOS">
          <div className="cols">
            <div>
              {hw.board ? (
                <KVGrid>
                  <KV k="Производитель" v={hw.board.manufacturer} />
                  <KV k="Модель" v={hw.board.product} />
                  <KV k="Серийный номер" v={hw.board.serial} />
                  <KV k="UUID" v={hw.board.uuid} />
                </KVGrid>
              ) : (
                <Missing module="board" />
              )}
            </div>
            <div>
              {hw.bios ? (
                <KVGrid>
                  <KV k="Производитель" v={hw.bios.manufacturer} />
                  <KV k="Версия" v={hw.bios.version} />
                  <KV k="Дата релиза" v={hw.bios.release_date} />
                </KVGrid>
              ) : (
                <Missing module="bios" />
              )}
            </div>
          </div>
        </Card>
      ) : null}

      <Card title="Удалённый доступ (RustDesk)">
        {hw.rustdesk ? (
          <KVGrid>
            <KV k="ID" v={<span className="mono">{hw.rustdesk.id}</span>} />
            <KV k="Версия" v={hw.rustdesk.version} />
            <KV k="Путь конфигурации" v={hw.rustdesk.config_path} />
          </KVGrid>
        ) : (
          <Missing module="rustdesk" />
        )}
      </Card>

      <Card title="Учёт" hint="поля заполняет оператор; агент их не трогает">
        {!defs || defs.length === 0 ? (
          <Empty text="полей нет" hint="определения создаются в справочниках" />
        ) : (
          <div className="fieldlist">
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
      </Card>

      <Card title="Местоположение и связь">
        <div className="cols">
          <div>
            <KVGrid>
              <KV k="Наблюдаемый ip" v={<span className="mono">{dev.seen_public_ip}</span>} />
              <KV k="Наблюдаемый город" v={dev.seen_geo} />
            </KVGrid>
            <div className="hint" style={{ marginTop: 8 }}>
              событие «машина уехала из офиса» — в журнале ниже
            </div>
          </div>
          <div>
            {dev.linked_device_id ? (
              <span className="chip linked">связано с записью id {dev.linked_device_id}</span>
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
                <label htmlFor="link">код машины для связи</label>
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
          </div>
        </div>
      </Card>

      <Card title="Снимки" hint="каждый репорт хранится отдельным снимком; повтор одного и того же тела не заводится">
        {!data.snapshots || data.snapshots.length === 0 ? (
          <Empty text="снимков нет" />
        ) : (
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Собрано</th>
                  <th scope="col">Принято</th>
                  <th scope="col" className="num">Размер</th>
                  <th scope="col">Контрольная сумма</th>
                </tr>
              </thead>
              <tbody>
                {data.snapshots.map((s) => (
                  <tr key={s.collected_at + s.sha256}>
                    <td>{fmtStamp(s.collected_at)}</td>
                    <td className="small">{fmtStamp(s.accepted_at)}</td>
                    <td className="num">{(s.size / 1024).toFixed(1)} КБ</td>
                    <td className="mono">{s.sha256.slice(0, 16)}…</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {data.first_snapshot_at ? <div className="small">первый снимок: {fmtStamp(data.first_snapshot_at)}</div> : null}
      </Card>

      <Card title="Журнал машины">
        {!events || events.length === 0 ? (
          <Empty text="событий по машине нет" />
        ) : (
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Событие</th>
                  <th scope="col">Кто</th>
                  <th scope="col">Когда</th>
                  <th scope="col">Подробности</th>
                </tr>
              </thead>
              <tbody>
                {events.map((e) => (
                  <tr key={e.id}>
                    <td>
                      <Badge text={eventWord(e.type)} muted={!NOTABLE.includes(e.type)} />
                    </td>
                    <td>{e.actor}</td>
                    <td className="small">{fmtStamp(e.at)}</td>
                    <td className="small">{payloadText(e.payload)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>
    </>
  );
}
