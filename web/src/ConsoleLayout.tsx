import {canOpen,zone} from './viewState';
import { Button } from 'antd';
import type { ReactNode } from "react";

const groups = [
  { label: "监控", pages: [
    { id: 0, title: "总览", description: "查看采集规模与主机在线状态。" },
    { id: 1, title: "主机资产", description: "查看 Agent 版本、心跳和采集丢失情况。" },
    { id: 2, title: "事件检索", description: "按时间、事件类型和端点查找采集记录。" },
  ] },
  { label: "网络", pages: [
    { id: 10, title: "HTTP 请求分析", description: "查看最近 24 小时的明文 HTTP 请求，按主机和请求 ID 关联响应。" },
    { id: 4, title: "连接列表", description: "追踪 TCP 通信的方向、端点和关联进程。" },
    { id: 5, title: "监听服务", description: "查看主机上的监听地址和关联进程。" },
    { id: 6, title: "连接趋势", description: "按时间查看连接活动和流量变化。" },
    { id: 7, title: "UDP 端点", description: "查看 UDP 套接字及其历史快照。" },
    { id: 8, title: "网卡质量", description: "检查接口收发速率、丢包和协议错误。" },
  ] },
  { label: "管理", pages: [
    { id: 3, title: "版本升级", description: "管理 Agent 发布版本和升级任务。" },
    { id: 9, title: "用户管理", description: "管理控制台登录账号。" },
    { id: 11, title: "Agent 配置", description: "管理 Agent 的 HTTP 采集策略。" },
  ] },
];

export function Brand() {
  return <div className="brand"><span className="logo" aria-hidden="true"><i/><i/><i/><i/></span>Netmonitor</div>;
}

interface ConsoleLayoutProps {
  page: number;
  onNavigate: (page: number) => void;
  onRefresh: () => void;
  refreshing: boolean;
  authenticated: boolean;
  role?:string;
  accountControls?: ReactNode;
  children: ReactNode;
}

export function ConsoleLayout({
  page, onNavigate, onRefresh, refreshing, role, authenticated, accountControls, children,
}: ConsoleLayoutProps) {
  const current = groups.flatMap(group => group.pages).find(item => item.id === page);
  return (
    <div className="app">
      <aside className="sidebar">
        <Brand/>
        <nav aria-label="控制台导航">
          {groups.filter(g=>g.pages.some(item=>canOpen(item.id,role,authenticated))).map(group => (
            <section className="nav-group" aria-label={group.label} key={group.label}>
              <h2>{group.label}</h2>
              {group.pages.filter(item => canOpen(item.id,role,authenticated)).map(item => (
                <Button type="text" key={item.id} aria-current={page === item.id ? "page" : undefined}
                  onClick={() => onNavigate(item.id)}>
                  {item.title}
                </Button>
              ))}
            </section>
          ))}
        </nav>
      </aside>
      <div className="console-content">
        {accountControls && <div className="console-topbar">{accountControls}</div>}
        <main>
          <header className="page-header">
            <div><h1>{current?.title}</h1><p>{current?.description} 时区 {zone}</p></div>
            <Button disabled={refreshing} onClick={onRefresh}>{refreshing ? "读取中…" : "刷新数据"}</Button>
          </header>
          {children}
        </main>
      </div>
    </div>
  );
}
