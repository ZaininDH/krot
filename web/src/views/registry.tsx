import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Card, Empty, ErrNote, Skeleton } from "../ui";
import { fieldWord, kindWord } from "../format";
import { FIELD_TYPES, type FieldDef, type Location, type Person } from "../types";

type Session = { login: string; role: string };

export function Registry(props: { session: Session }) {
  const [defs, setDefs] = useState<FieldDef[] | null>(null);
  const [people, setPeople] = useState<Person[] | null>(null);
  const [locations, setLocations] = useState<Location[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);

  const [name, setName] = useState("");
  const [ftype, setFtype] = useState("text");
  const [options, setOptions] = useState("");
  const [required, setRequired] = useState(false);
  const [personName, setPersonName] = useState("");
  const [personNote, setPersonNote] = useState("");
  const [city, setCity] = useState("");
  const [room, setRoom] = useState("");
  const [kind, setKind] = useState("office");

  const can = props.session.role === "operator";

  const load = () => {
    setState("loading");
    Promise.all([
      api<{ fields: FieldDef[] | null }>("GET", "/fields"),
      api<{ people: Person[] | null }>("GET", "/people"),
      api<{ locations: Location[] | null }>("GET", "/locations"),
    ])
      .then(([f, p, l]) => {
        setDefs(f.fields);
        setPeople(p.people);
        setLocations(l.locations);
        setErr(null);
      })
      .catch((e) => setErr(e as ApiError))
      .finally(() => setState("ok"));
  };

  useEffect(load, []);

  async function run(method: string, path: string, body: Record<string, unknown>) {
    try {
      await api(method, path, body);
      setErr(null);
      load();
    } catch (e) {
      setErr(e as ApiError);
    }
  }

  return (
    <>
      <ErrNote err={err} />
      {state === "loading" ? <Skeleton rows={10} /> : null}

      {state === "ok" ? (
        <>
          <Card title="Поля машины" hint="набор полей не зашит: панель работает с тем, что создаёт оператор">
            {!defs || defs.length === 0 ? (
              <Empty text="полей нет" hint="поле создаётся здесь и сразу появляется в карточке машины" />
            ) : (
              <div className="tblwrap">
                <table>
                  <thead>
                    <tr>
                      <th scope="col">Поле</th>
                      <th scope="col">Тип</th>
                      <th scope="col">Значения</th>
                      <th scope="col">Обязательное</th>
                      <th scope="col">Видимое</th>
                      <th scope="col"></th>
                    </tr>
                  </thead>
                  <tbody>
                    {defs.map((d) => (
                      <tr key={d.id}>
                        <td>{d.name}</td>
                        <td className="small">{fieldWord(d.type)}</td>
                        <td className="small mono">{d.options.split("\n").filter((x) => x).join(" · ")}</td>
                        <td>{d.required ? "да" : "нет"}</td>
                        <td>{d.visible ? "да" : "нет"}</td>
                        <td>
                          {can ? (
                            <button className="danger" onClick={() => run("DELETE", "/fields/" + d.id, {})}>
                              удалить
                            </button>
                          ) : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {can ? (
              <form
                className="form"
                style={{ marginTop: 16 }}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/fields", {
                    name,
                    type: ftype,
                    options,
                    required,
                    position: defs?.length ?? 0,
                    visible: true,
                  });
                  setName("");
                  setOptions("");
                }}
              >
                <label htmlFor="fname">имя поля</label>
                <input id="fname" value={name} onChange={(e) => setName(e.target.value)} required />
                <label htmlFor="ftype">тип</label>
                <select id="ftype" value={ftype} onChange={(e) => setFtype(e.target.value)}>
                  {FIELD_TYPES.map((t) => (
                    <option key={t} value={t}>
                      {fieldWord(t)}
                    </option>
                  ))}
                </select>
                <label htmlFor="fopts">значения списка</label>
                <textarea
                  id="fopts"
                  rows={3}
                  value={options}
                  onChange={(e) => setOptions(e.target.value)}
                  placeholder={"одно значение на строку"}
                />
                <label htmlFor="freq">обязательное</label>
                <input id="freq" type="checkbox" checked={required} onChange={(e) => setRequired(e.target.checked)} />
                <div className="wide actions">
                  <button type="submit" className="primary">
                    добавить поле
                  </button>
                </div>
              </form>
            ) : null}
          </Card>

          <Card title="Люди" hint="справочник для поля «владелец»">
            {!people || people.length === 0 ? (
              <Empty text="людей нет" hint="добавьте человека и выберите его в поле «владелец» карточки машины" />
            ) : (
              <div className="tblwrap">
                <table>
                  <thead>
                    <tr>
                      <th scope="col">Имя</th>
                      <th scope="col">Заметка</th>
                      <th scope="col">Работает удалённо</th>
                      <th scope="col"></th>
                    </tr>
                  </thead>
                  <tbody>
                    {people.map((p) => (
                      <tr key={p.id}>
                        <td>{p.name}</td>
                        <td className={p.note ? "small" : "empty"}>{p.note}</td>
                        <td>{p.remote ? "да" : "нет"}</td>
                        <td>
                          {can ? (
                            <button className="danger" onClick={() => run("DELETE", "/people/" + p.id, {})}>
                              удалить
                            </button>
                          ) : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {can ? (
              <form
                className="form"
                style={{ marginTop: 16 }}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/people", { name: personName, note: personNote, remote: false });
                  setPersonName("");
                  setPersonNote("");
                }}
              >
                <label htmlFor="pname">имя</label>
                <input id="pname" value={personName} onChange={(e) => setPersonName(e.target.value)} required />
                <label htmlFor="pnote">заметка</label>
                <input id="pnote" value={personNote} onChange={(e) => setPersonNote(e.target.value)} />
                <div className="wide actions">
                  <button type="submit" className="primary">
                    добавить человека
                  </button>
                </div>
              </form>
            ) : null}
          </Card>

          <Card title="Помещения" hint="город → помещение; машины привязываются через поле «местоположение»">
            {!locations || locations.length === 0 ? (
              <Empty text="помещений нет" hint="город, помещение и тип: офис, удалённо, склад, другое" />
            ) : (
              <div className="tblwrap">
                <table>
                  <thead>
                    <tr>
                      <th scope="col">Город</th>
                      <th scope="col">Помещение</th>
                      <th scope="col">Тип</th>
                      <th scope="col" className="num">Машин</th>
                      <th scope="col"></th>
                    </tr>
                  </thead>
                  <tbody>
                    {locations.map((l) => (
                      <tr key={l.id}>
                        <td>{l.city}</td>
                        <td className={l.room ? "" : "empty"}>{l.room}</td>
                        <td className="small">{kindWord(l.kind)}</td>
                        <td className="num">{l.devices}</td>
                        <td>
                          {can ? (
                            <button className="danger" onClick={() => run("DELETE", "/locations/" + l.id, {})}>
                              удалить
                            </button>
                          ) : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {can ? (
              <form
                className="form"
                style={{ marginTop: 16 }}
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/locations", { city, room, kind });
                  setCity("");
                  setRoom("");
                }}
              >
                <label htmlFor="lcity">город</label>
                <input id="lcity" value={city} onChange={(e) => setCity(e.target.value)} required />
                <label htmlFor="lroom">помещение</label>
                <input id="lroom" value={room} onChange={(e) => setRoom(e.target.value)} />
                <label htmlFor="lkind">тип</label>
                <select id="lkind" value={kind} onChange={(e) => setKind(e.target.value)}>
                  {["office", "remote", "storage", "other"].map((k) => (
                    <option key={k} value={k}>
                      {kindWord(k)}
                    </option>
                  ))}
                </select>
                <div className="wide actions">
                  <button type="submit" className="primary">
                    добавить помещение
                  </button>
                </div>
              </form>
            ) : null}
          </Card>
        </>
      ) : null}
    </>
  );
}
