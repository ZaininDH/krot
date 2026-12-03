import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, ErrNote, Section, Skeleton } from "../ui";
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
          <Section label="поля">
            {!defs || defs.length === 0 ? (
              <Empty text="полей нет" hint="панель не ограничена набором: поле создаётся здесь" />
            ) : (
              <table>
                <thead>
                  <tr>
                    <th>id</th>
                    <th>имя</th>
                    <th>тип</th>
                    <th>значения</th>
                    <th>обязательное</th>
                    <th>видимое</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {defs.map((d) => (
                    <tr key={d.id}>
                      <td className="num">{d.id}</td>
                      <td>{d.name}</td>
                      <td className="label">{d.type}</td>
                      <td className="small mono">{d.options.split("\n").filter((x) => x).join(" · ")}</td>
                      <td>{d.required ? "да" : "—"}</td>
                      <td>{d.visible ? "да" : "—"}</td>
                      <td>
                        {can ? (
                          <button onClick={() => run("DELETE", "/fields/" + d.id, {})}>удалить</button>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {can ? (
              <form
                className="form"
                onSubmit={(e) => {
                  e.preventDefault();
                  run("POST", "/fields", { name, type: ftype, options, required, position: defs?.length ?? 0, visible: true });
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
                      {t}
                    </option>
                  ))}
                </select>
                <label htmlFor="fopts">значения select</label>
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
                  <button type="submit">добавить поле</button>
                </div>
              </form>
            ) : null}
          </Section>

          <Section label="people">
            {!people || people.length === 0 ? <Empty text="людей нет" hint="справочник «владелец»" /> : (
              <table>
                <thead>
                  <tr>
                    <th>id</th>
                    <th>имя</th>
                    <th>заметка</th>
                    <th>удалённо</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {people.map((p) => (
                    <tr key={p.id}>
                      <td className="num">{p.id}</td>
                      <td>{p.name}</td>
                      <td className="small">{p.note}</td>
                      <td>{p.remote ? "да" : "—"}</td>
                      <td>
                        {can ? (
                          <button onClick={() => run("DELETE", "/people/" + p.id, {})}>удалить</button>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {can ? (
              <form
                className="form"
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
                  <button type="submit">добавить человека</button>
                </div>
              </form>
            ) : null}
          </Section>

          <Section label="locations">
            {!locations || locations.length === 0 ? (
              <Empty text="помещений нет" hint="город → помещение; kind: office/remote/storage/other" />
            ) : (
              <table>
                <thead>
                  <tr>
                    <th>id</th>
                    <th>город</th>
                    <th>помещение</th>
                    <th>тип</th>
                    <th className="num">машин</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {locations.map((l) => (
                    <tr key={l.id}>
                      <td className="num">{l.id}</td>
                      <td>{l.city}</td>
                      <td className={l.room ? "" : "empty"}>{l.room}</td>
                      <td className="label">{l.kind}</td>
                      <td className="num">{l.devices}</td>
                      <td>
                        {can ? (
                          <button onClick={() => run("DELETE", "/locations/" + l.id, {})}>удалить</button>
                        ) : null}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {can ? (
              <form
                className="form"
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
                      {k}
                    </option>
                  ))}
                </select>
                <div className="wide actions">
                  <button type="submit">добавить помещение</button>
                </div>
              </form>
            ) : null}
          </Section>
        </>
      ) : null}
    </>
  );
}
