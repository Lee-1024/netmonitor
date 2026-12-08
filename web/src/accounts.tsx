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

function AccountForm({label, submit}: {label: string; submit: (data: object) => Promise<void>}) {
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
  return <form className="filters" onSubmit={handle}>
    <label>用户名<input name="username" autoComplete="username" required maxLength={64}/></label>
    <label>密码<input name="password" type="password" autoComplete={label === '登录' ? 'current-password' : 'new-password'} required maxLength={256}/></label>
    <button disabled={busy}>{label}</button>
    {error && <p role="alert">{error}</p>}
  </form>;
}

export function AccountGate({children}: {children: (username?: string) => ReactNode}) {
  const [session, setSession] = useState<{accounts: boolean; username: string}>();
  const [error, setError] = useState('');
  useEffect(() => {
    accountRequest('session').then(setSession).catch(error => setError(error.message));
  }, []);
  if (!session) return <main>{error || '正在检查登录状态…'}</main>;
  if (!session.accounts) return children();
  if (!session.username) return <main><section className="panel">
    <h1>登录 Netmonitor</h1>
    <AccountForm label="登录" submit={async data => {
      const user = await accountRequest('login', data);
      setSession({...session, username: user.username});
    }}/>
  </section></main>;
  return <>
    <div className="filters">
      <span>当前用户 {session.username}</span>
      <button onClick={async () => {
        try {
          await accountRequest('logout', {});
          setError('');
          setSession({...session, username: ''});
        } catch (error) { setError((error as Error).message); }
      }}>退出登录</button>
      {error && <span role="alert">{error}</span>}
    </div>
    {children(session.username)}
  </>;
}

export function UsersPage() {
  const [users, setUsers] = useState<string[]>([]);
  const [error, setError] = useState('');
  async function load() {
    setUsers((await accountRequest('users')).items);
  }
  useEffect(() => { void load().catch(error => setError(error.message)); }, []);
  return <section className="panel">
    <h2>用户管理</h2>
    <p>当前创建的账号均具有管理员权限。</p>
    <AccountForm label="添加管理员" submit={async data => {
      await accountRequest('users', data);
      await load();
    }}/>
    {error && <p role="alert">{error}</p>}
    <ul>{users.map(user => <li key={user}>{user}</li>)}</ul>
  </section>;
}
