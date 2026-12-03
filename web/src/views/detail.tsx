import { useCallback, useEffect, useState } from "react";
import { api, ago, fmtStamp, ApiError } from "../api";
import { Badge, Card, Chip, Empty, ErrNote, GroupTitle, Row, Skeleton, Tile, Usage } from "../ui";
import { eventWord, moduleWord, pct, payloadText, size, uptime } from "../format";
import {
  type DetailResp,
  type FieldDef,
  type Hardware,
  type HwDisk,
  type HwIface,
  type HwMonitor,
  type HwUser,
  type Location,
  type Person,
} from "../types";

type Session = { login: string; role: string };

// NOTABLE: события, которые нужно видеть сразу. Рутинные приглушены.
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

  const control =
    def.type === "text" ? (
      <input id={id} value={value} onChange={(e) => setValue(e.target.value)} onBlur={() => commit(value)} />
    ) : def.type === "number" ? (
      <input id={id} inputMode="decimal" value={value} onChange={(e) => setValue(e.target.value)} onBlur={() => commit(value)} />
    ) : def.type === "date" ? (
      <input id={id} type="date" value={value} onChange={(e) => commit(e.target.value)} />
    ) : def.type === "bool" ? (
      <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
        <option value="">—</option>
        <option value="true">да</option>
        <option value="false">нет</option>
      </select>
    ) : def.type === "select" ? (
      <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
        <option value="">—</option>
        {opts.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    ) : def.type === "person" ? (
      <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
        <option value="">—</option>
        {props.people.map((p) => (
          <option key={p.id} value={String(p.id)}>
            {p.name}
          </option>
        ))}
      </select>
    ) : def.type === "location" ? (
      <select id={id} value={value} onChange={(e) => commit(e.target.value)} aria-label={def.name}>
        <option value="">—</option>
        {props.locations.map((l) => (
          <option key={l.id} value={String(l.id)}>
            {l.city}
            {l.room ? " / " + l.room : ""}
          </option>
        ))}
      </select>
    ) : (
      <span className="hint">тип {def.type}</span>
    );

  return (
    <Row name={def.name + (def.required ? " *" : "")} desc={!props.canWrite ? "только чтение" : undefined}>
      {control}
      {note ? (
        <span className={note === "сохраняем…" ? "hint" : "ok-note"} aria-live="polite">
          {note}
        </span>
      ) : null}
    </Row>
  );
}

// Модуль не прислан: это не «пусто», а «агент не собрал» (spec §18).
function Missing(props: { module: string }) {
  return (
    <div className="pad">
      <Empty
        text={"модуль «" + moduleWord(props.module) + "» агент не прислал"}
        hint="сбор отключён в конфигурации или закончился ошибкой; список модулей — в конфигурации"
      />
    </div>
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
            <th scope="col" className="num">
              Скорость
            </th>
            <th scope="col">DHCP</th>
          </tr>
        </thead>
        <tbody>
          {props.list.map((n) => (
            <tr key={n.name + n.mac}>
              <td>
                {n.name} {n.is_primary ? <Badge text="основной" accent /> : null}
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
              <td>{u.is_admin ? <Badge text="администратор" accent /> : <Badge text="обычная" />}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

// Диск рядом: название и характеристики слева, занятое место полосой справа.
function DiskRow(props: { d: HwDisk }) {
  const d = props.d;
  const used = d.size_mb - d.free_mb;
  return (
    <Row
      name={d.name || "накопитель"}
      desc={[d.type, "объём " + size(d.size_mb), "свободно " + size(d.free_mb), d.serial ? "серийник " + d.serial : ""]
        .filter((x) => x)
        .join(" · ")}
    >
      {d.system ? <Badge text="системный" accent /> : null}
      <div style={{ width: 210 }}>
        <Usage used={size(used)} total={size(d.size_mb)} pct={pct(used, d.size_mb)} />
      </div>
    </Row>
  );
}

function SlotRow(props: { s: { size_mb: number; type: string; speed: number; serial: string }; i: number }) {
  const s = props.s;
  return (
    <Row
      name={size(s.size_mb) + " " + s.type}
      desc={"слот " + (props.i + 1) + (s.speed ? " · " + s.speed + " МГц" : "") + (s.serial ? " · серийник " + s.serial : "")}
    >
      {null}
    </Row>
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
        <a href="#/devices">Машины</a> / <span className="mono">{dev.code}</span>
      </div>
      <div className="page-title">{dev.code}</div>
      <div className="page-sub">
        {dev.hostname || "имя не прислано"} · последний репорт {ago(dev.last_report_at)}
      </div>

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
        <Tile k="За компьютером" v={hw.base?.logged_user || "—"} sub={hw.base ? "консоль: " + (hw.base.console_user || "—") : ""} />
        <Tile k="RustDesk" v={hw.rustdesk?.id || "—"} sub={hw.rustdesk ? "версия " + (hw.rustdesk.version || "—") : ""} />
        <Tile k="Последний репорт" v={ago(dev.last_report_at)} sub={dev.last_report_at ? fmtStamp(dev.last_report_at) : "репортов не было"} />
      </div>

      <Card title="Машина">
        <Row name="Состояние">
          <div className="chips">
            {dev.state === "blocked" && dev.block_reason ? (
              <Chip state="blocked" text={"заблокировано: " + dev.block_reason} />
            ) : (
              <Chip state={dev.state} />
            )}
            <Chip state={data.online ? "online" : "offline"} />
            <span className="chip">источник: {dev.source === "agent" ? "агент" : "ручная запись"}</span>
          </div>
        </Row>
        <Row name="Создана" desc="запись завелась при первом репорте агента">
          <span className="mono">{fmtStamp(dev.created_at)}</span>
        </Row>
        <Row name="Одобрена">
          <span className="mono">{fmtStamp(dev.approved_at)}</span>
        </Row>
        <Row name="Узнаваемый код машины" desc="не меняется после одобрения">
          <span className="mono">{dev.code}</span>
        </Row>
        <Row name="Идентификатор агента" desc="uuid, по которому агент узнаёт себя после переустановки">
          <span className="mono">{dev.agent_uuid}</span>
        </Row>
        {can ? (
          <Row name="Действия" stack>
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
          </Row>
        ) : null}
      </Card>

      {hw.base ? (
        <Card title="Система">
          <Row name="Имя машины">
            <span>{hw.base.hostname}</span>
          </Row>
          <Row name="Операционная система">
            <span>{hw.base.os_name}</span>
          </Row>
          <Row name="Сборка">
            <span className="mono">{hw.base.os_build}</span>
          </Row>
          <Row name="Разрядность">
            <span>{hw.base.arch}</span>
          </Row>
          <Row name="Без перезагрузки">
            <span>{uptime(hw.base.uptime_sec)}</span>
          </Row>
          <Row name="Вошёл в систему">
            <span>{hw.base.logged_user}</span>
          </Row>
          <Row name="Консольный пользователь">
            <span>{hw.base.console_user}</span>
          </Row>
        </Card>
      ) : (
        <Card title="Система">
          <Missing module="base" />
        </Card>
      )}

      {cpu ? (
        <Card title="Процессор">
          <Row name={cpu.name}>
            <span className="mono">{cpu.speed_mhz} МГц</span>
          </Row>
          <Row name="Ядер и потоков">
            <span className="mono">
              {cpu.cores} / {cpu.logical}
            </span>
          </Row>
        </Card>
      ) : (
        <Card title="Процессор">
          <Missing module="cpu" />
        </Card>
      )}

      {mem ? (
        <Card title="Память">
          <Row name="Всего и занято">
            <div style={{ width: 240 }}>
              <Usage used={size(mem.used_mb)} total={size(mem.total_mb)} pct={pct(mem.used_mb, mem.total_mb)} />
            </div>
          </Row>
          {mem.slots && mem.slots.length > 0 ? (
            <>
              <GroupTitle text="Планки памяти" />
              {mem.slots.map((s, i) => (
                <SlotRow key={s.serial + i} s={s} i={i} />
              ))}
            </>
          ) : (
            <Row name="Планки памяти" desc="модуль собрался, но планок не нашёл">
              {null}
            </Row>
          )}
        </Card>
      ) : (
        <Card title="Память">
          <Missing module="memory" />
        </Card>
      )}

      {disks.length > 0 ? (
        <Card title="Накопители">
          {disks.map((d, i) => (
            <DiskRow key={d.serial + i} d={d} />
          ))}
        </Card>
      ) : (
        <Card title="Накопители">
          <Missing module="disks" />
        </Card>
      )}

      {hw.gpu && hw.gpu.length > 0 ? (
        <Card title="Видеокарты">
          {hw.gpu.map((g, i) => (
            <Row key={g.name + i} name={g.name} desc={"видеопамять " + size(g.vram_mb) + (g.driver_version ? " · драйвер " + g.driver_version : "")}>
              {null}
            </Row>
          ))}
        </Card>
      ) : (
        <Card title="Видеокарты">
          <Missing module="gpu" />
        </Card>
      )}

      {hw.network && hw.network.length > 0 ? (
        <Card title="Сеть">
          <NetworkTable list={hw.network} />
        </Card>
      ) : (
        <Card title="Сеть">
          <Missing module="network" />
        </Card>
      )}

      {hw.monitors && hw.monitors.length > 0 ? (
        <Card title="Мониторы">
          <MonitorsTable list={hw.monitors} />
        </Card>
      ) : (
        <Card title="Мониторы">
          <Missing module="monitors" />
        </Card>
      )}

      {hw.users && hw.users.length > 0 ? (
        <Card title="Пользователи Windows">
          <UsersTable list={hw.users} />
        </Card>
      ) : (
        <Card title="Пользователи Windows">
          <Missing module="users" />
        </Card>
      )}

      {hw.board || hw.bios ? (
        <Card title="Плата и BIOS">
          {hw.board ? (
            <>
              <Row name="Плата" desc={hw.board.product}>
                <span>{hw.board.manufacturer}</span>
              </Row>
              <Row name="Серийный номер платы">
                <span className="mono">{hw.board.serial}</span>
              </Row>
              <Row name="UUID">
                <span className="mono">{hw.board.uuid}</span>
              </Row>
            </>
          ) : (
            <Missing module="board" />
          )}
          {hw.bios ? (
            <>
              <Row name="BIOS" desc={hw.bios.version}>
                <span>{hw.bios.manufacturer}</span>
              </Row>
              <Row name="Дата релиза BIOS">
                <span className="mono">{hw.bios.release_date}</span>
              </Row>
            </>
          ) : (
            <Missing module="bios" />
          )}
        </Card>
      ) : null}

      <Card title="Удалённый доступ (RustDesk)">
        {hw.rustdesk ? (
          <>
            <Row name="ID">
              <span className="mono">{hw.rustdesk.id}</span>
            </Row>
            <Row name="Версия">
              <span className="mono">{hw.rustdesk.version}</span>
            </Row>
            <Row name="Путь конфигурации">
              <span className="mono">{hw.rustdesk.config_path}</span>
            </Row>
          </>
        ) : (
          <Missing module="rustdesk" />
        )}
      </Card>

      <Card title="Учёт" hint="поля заполняет оператор; агент их не трогает">
        {!defs || defs.length === 0 ? (
          <div className="pad">
            <Empty text="полей нет" hint="определения создаются в справочниках" />
          </div>
        ) : (
          defs.map((d) => (
            <FieldControl
              key={d.id}
              def={d}
              value={data.fields?.find((v) => v.field_def_id === d.id)?.value ?? ""}
              people={people ?? []}
              locations={locations ?? []}
              canWrite={can}
              onSave={saveField}
            />
          ))
        )}
      </Card>

      <Card title="Местоположение и связь">
        <Row name="Наблюдаемый ip" desc="агент присылает ip, с которого шёл репорт">
          <span className="mono">{dev.seen_public_ip}</span>
        </Row>
        <Row name="Наблюдаемый город">
          <span>{dev.seen_geo}</span>
        </Row>
        <Row name="Связь с ручной записью" desc="машина, заведенная руками, привязывается по коду">
          {dev.linked_device_id ? <Chip state="linked" text={"связано с записью id " + dev.linked_device_id} /> : <span className="hint">связи нет</span>}
        </Row>
        {can ? (
          <Row name="Привязать запись" stack>
            <form
              onSubmit={(e) => {
                e.preventDefault();
                act("/link", { target_code: linkCode });
              }}
              className="inline-form"
            >
              <label htmlFor="link">код машины</label>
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
          </Row>
        ) : null}
      </Card>

      <Card title="Снимки" hint="каждый репорт хранится отдельным снимком; повтор одного и того же тела не заводится">
        {!data.snapshots || data.snapshots.length === 0 ? (
          <div className="pad">
            <Empty text="снимков нет" />
          </div>
        ) : (
          <div className="tblwrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">Собрано</th>
                  <th scope="col">Принято</th>
                  <th scope="col" className="num">
                    Размер
                  </th>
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
        {data.first_snapshot_at ? (
          <div className="pad">
            <div className="small">первый снимок: {fmtStamp(data.first_snapshot_at)}</div>
          </div>
        ) : null}
      </Card>

      <Card title="Журнал машины">
        {!events || events.length === 0 ? (
          <div className="pad">
            <Empty text="событий по машине нет" />
          </div>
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
                      <Badge text={eventWord(e.type)} accent={NOTABLE.includes(e.type)} />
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
