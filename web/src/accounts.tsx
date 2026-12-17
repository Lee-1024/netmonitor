import { Input } from "antd";
import { Brand } from "./ConsoleLayout";
import {useEffect, useState, type FormEvent, type ReactNode} from 'react';

async function accountRequest(path: string, body?: object) {
  const response = await fetch('/api/v1/' + path, body === undefined ? {} : {
    method: 'POST',
    headers: {'Content-Type': 'application/json'},
    body: JSON.stringify(body),
  });
  if (!response.ok) {
    const result = await response.json().catch(() => ({}));
    throw new Error(result.error || `请求失败 (${response.status})`);
  }
  return response.status === 204 ? null : response.json();
}

function AccountForm({label, submit, login = false}: {label: string; submit: (data: object) => Promise<void>; login?: boolean}) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  async function handle(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = event.currentTarget;
    setBusy(true);
    setError('');
    try {
      const data = new FormData(form);
      await submit({username: data.get('username'), password: data.get('password')});
      form.reset();
    } catch (error) {
      setError(String((error as Error).message));
    } finally {
      setBusy(false);
    }
  }
  return <form className={login ? 'login-form' : 'filters'} onSubmit={handle} aria-busy={busy}>
    <label className="field-select">用户名<Input name="username" autoComplete="username" required maxLength={64}/></label>
    <label className="field-text">密码<Input.Password name="password" autoComplete={login ? 'current-password' : 'new-password'} required maxLength={256}/></label>
    {error && <p className="account-error" role="alert">{error}</p>}
    <button disabled={busy}>{busy ? (login ? '登录中…' : '保存中…') : label}</button>
  </form>;
}

export function AccountGate({children}: {children: (username?: string, accountControls?: ReactNode) => ReactNode}) {
  const [session, setSession] = useState<{accounts: boolean; username: string}>();
  const [error, setError] = useState('');
  useEffect(() => {
    accountRequest('session').then(setSession).catch(error => setError(error.message));
  }, []);
  if (!session) return <main className="login-page"><p role={error ? 'alert' : 'status'}>{error || '正在检查登录状态…'}</p></main>;
  if (!session.accounts) return children();
  if (!session.username) return <main className="login-page"><section className="login-card" aria-labelledby="login-title">
    <Brand/>
    <h1 id="login-title">登录管理平台</h1>
    <AccountForm login label="登录" submit={async data => {
      const user = await accountRequest('login', data);
      setSession({...session, username: user.username});
    }}/>
  </section></main>;
  return children(session.username, <details className="account-controls">
    <summary aria-label={`账号设置，当前用户 ${session.username}`}>
      <span>{session.username}</span>
    </summary>
    <div className="account-menu">
      <button onClick={async () => {
        try {
          await accountRequest('logout', {});
          setError('');
          setSession({...session, username: ''});
        } catch (error) { setError((error as Error).message); }
      }}>退出登录</button>
      {error && <span role="alert">{error}</span>}
    </div>
  </details>);
}

export function UsersPage() {
  const [users, setUsers] = useState<string[]>([]);
  const [error, setError] = useState('');
  async function load() {
    setUsers((await accountRequest('users')).items);
  }
  useEffect(() => { void load().catch(error => setError(error.message)); }, []);
  return <section className="panel">
    <div className="panel-head">
      <div><h2>添加管理员</h2><p>新账号拥有管理权限。</p></div>
    </div>
    <AccountForm label="添加管理员" submit={async data => {
      await accountRequest('users', data);
      await load();
    }}/>
    {error && <p role="alert">{error}</p>}
    <div className="panel-head"><h2>现有管理员</h2></div>
    {users.length ? <div className="table-wrap"><table>
      <thead><tr><th scope="col">用户名</th></tr></thead>
      <tbody>{users.map(user => <tr key={user}><td>{user}</td></tr>)}</tbody>
    </table></div> : !error && <p className="empty">暂无账号记录</p>}
  </section>;
}
