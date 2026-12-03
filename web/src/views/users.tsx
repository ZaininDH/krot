import { useEffect, useState } from "react";
import { api, ApiError } from "../api";
import { Empty, ErrNote, Section, Skeleton } from "../ui";
import type { PanelUser } from "../types";

type Session = { login: string; role: string };

export function Users(props: { session: Session }) {
  const [users, setUsers] = useState<PanelUser[] | null>(null);
  const [state, setState] = useState<"loading" | "ok">("loading");
  const [err, setErr] = useState<ApiError | null>(null);
  const [login, setLogin] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("viewer");

  const can = props.session.role === "operator";

  const load = () => {
    setState("loading");
    api<{ users: PanelUser[] | null }>("GET", "/users")
      .then((d) => {
        setUsers(d.users);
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
      {state === "loading" ? <Skeleton rows={5} /> : null}

      {state === "ok" ? (
        <Section label="users">
          {!users || users.length === 0 ? <Empty text="аккаунтов нет" /> : (
            <table>
              <thead>
                <tr>
                  <th>id</th>
                  <th>имя</th>
                  <th>роль</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {users.map((u) => (
                  <tr key={u.id}>
                    <td className="num">{u.id}</td>
                    <td>{u.login}</td>
                    <td className="label">{u.role}</td>
                    <td>
                      {can ? (
                        <div className="actions">
                          <button
                            onClick={() =>
                              run("PUT", "/users/" + u.id, { role: u.role === "operator" ? "viewer" : "operator", password: "" })
                            }
                          >
                            {u.role === "operator" ? "сделать viewer" : "сделать operator"}
                          </button>
                          <button
                            onClick={() => {
                              const p = prompt("новый пароль (не короче 10 знаков):");
                              if (p) run("PUT", "/users/" + u.id, { role: u.role, password: p });
                            }}
                          >
                            сменить пароль
                          </button>
                          <button onClick={() => run("DELETE", "/users/" + u.id, {})}>удалить</button>
                        </div>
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
                run("POST", "/users", { login, password, role });
                setLogin("");
                setPassword("");
              }}
            >
              <label htmlFor="ulogin">имя</label>
              <input id="ulogin" value={login} onChange={(e) => setLogin(e.target.value)} required />
              <label htmlFor="upw">пароль</label>
              <input id="upw" type="password" value={password} onChange={(e) => setPassword(e.target.value)} required />
              <label htmlFor="urole">роль</label>
              <select id="urole" value={role} onChange={(e) => setRole(e.target.value)}>
                <option value="viewer">viewer</option>
                <option value="operator">operator</option>
              </select>
              <div className="wide actions">
                <button type="submit">создать аккаунт</button>
                <span className="hint">пароль не короче 10 знаков</span>
              </div>
            </form>
          ) : null}
        </Section>
      ) : null}
    </>
  );
}
