import { Alert, Button, Dropdown, Form, Input, Table } from "antd";
import { Brand } from "./ConsoleLayout";
import {useEffect, useState, type ReactNode} from 'react';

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
  const [form] = Form.useForm<{username: string; password: string}>();

  async function handle(values: {username: string; password: string}) {
    setBusy(true);
    setError('');
    try {
      await submit(values);
      form.resetFields();
    } catch (error) {
      setError((error as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <Form form={form} layout="vertical" className={login ? 'login-form' : 'filters account-form'} onFinish={handle}>
    <Form.Item className="field-select" name="username" label="用户名" rules={[{required: true, whitespace: true, message: '请输入用户名'}]}>
      <Input autoComplete="username" maxLength={64}/>
    </Form.Item>
    <Form.Item className="field-text" name="password" label="密码" rules={[{required: true, message: '请输入密码'}]}>
      <Input.Password autoComplete={login ? 'current-password' : 'new-password'} maxLength={256}/>
    </Form.Item>
    <Button type="primary" htmlType="submit" loading={busy}>{label}</Button>
    {error && <Alert className="feedback" type="error" showIcon title={error}/>}
  </Form>;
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
  async function logout() {
    try {
      await accountRequest('logout', {});
      setError('');
      setSession({accounts: true, username: ''});
    } catch (error) {
      setError((error as Error).message);
    }
  }
  return children(session.username, <div className="account-controls">
    <Dropdown trigger={['click']} menu={{items: [{key: 'logout', label: '退出登录', onClick: logout}]}}>
      <Button aria-label={`账号设置，当前用户 ${session.username}`}>{session.username}</Button>
    </Dropdown>
    {error && <Alert type="error" title={error}/>}
  </div>);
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
    <Table className="data-table" size="small" pagination={false} rowKey="username"
      dataSource={users.map(username => ({username}))}
      columns={[{title: '用户名', dataIndex: 'username'}]}/>

  </section>;
}
