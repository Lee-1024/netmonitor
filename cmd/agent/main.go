// Agent 当前提供只读环境诊断，真实采集后端接入前不启动伪采集循环。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"netmonitor/internal/buildinfo"
	"netmonitor/internal/collector"
	"netmonitor/internal/logging"
	"netmonitor/internal/pipeline"
	"os"
	"os/signal"
	"runtime"
	"syscall"
)

func main() { os.Exit(run()) }

func run() int {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	version := fs.Bool("version", false, "输出构建版本")
	managed := fs.Bool("run", false, "持续采集并通过持久队列上传管理平台")
	serverURL := fs.String("server", "", "管理平台 HTTPS 地址")
	hostID := fs.String("host-id", "", "已注册主机标识")
	clientCert := fs.String("client-cert", "", "客户端证书链 PEM")
	clientKey := fs.String("client-key", "", "客户端私钥 PEM")
	tokenFile := fs.String("token-file", "", "该主机令牌文件")
	spoolDir := fs.String("spool-dir", "data/spool", "持久队列目录")
	configFile := fs.String("config", "data/agent.json", "Agent 持久化配置文件")
	allowInsecure := fs.Bool("allow-insecure-http", false, "仅实验环境允许明文 HTTP")
	network := fs.Bool("watch-network", false, "同时追踪 TCP 状态与入站接收，任一模块失败停止整组")
	diagnose := fs.Bool("diagnose", false, "输出主机环境诊断 JSON 后退出")
	probe := fs.Bool("probe-ebpf", false, "实际探测 eBPF 能力（临时创建 BPF 对象）")
	watch := fs.Bool("watch-processes", false, "持续采集执行与线程退出事件")
	connects := fs.Bool("watch-connects", false, "实时采集 connect 目标和系统调用结果")
	accepts := fs.Bool("watch-accepts", false, "实时采集 accept/accept4 接收进程及新 FD")
	tcpAccepts := fs.Bool("watch-tcp-accepts", false, "从内核 socket 采集 TCP 入站端点与接收进程（需要 BTF）")
	acceptPID := fs.Uint64("accept-pid", 0, "accept 输出筛选：接收进程 PID，0 不限")
	acceptComm := fs.String("accept-comm", "", "accept 输出筛选：内核进程短名称，精确匹配")
	includeWouldBlock := fs.Bool("accept-include-would-block", false, "显示 accept 的 EAGAIN 暂无连接事件")
	tcpStates := fs.Bool("watch-tcp-states", false, "实时采集 TCP 状态变化和两端地址")
	remoteIP := fs.String("remote-ip", "", "TCP 状态输出筛选：远端 IP")
	remotePort := fs.Int("remote-port", 0, "TCP 状态输出筛选：远端端口，0 不限")
	localPort := fs.Int("local-port", 0, "TCP 输出筛选：本地端口，0 不限")
	eitherPort := fs.Int("port", 0, "TCP 输出筛选：本地或远端任一端口，0 不限")
	states := fs.String("states", "", "TCP 状态输出筛选：逗号分隔的新状态")
	tcpSnapshot := fs.Bool("tcp-snapshot", false, "查询当前网络命名空间 TCP 存量连接及进程")
	level := fs.String("log-level", "info", "日志级别 debug/info/warn/error")
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	logger, err := logging.New(os.Stderr, *level, "agent")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if fs.NArg() != 0 {
		logger.Error("不支持位置参数")
		return 2
	}
	if *version {
		fmt.Println(buildinfo.Version)
		return 0
	}
	if *managed {
		if *network || *watch || *connects || *tcpStates || *tcpSnapshot || *accepts || *tcpAccepts || *diagnose || *probe || *states != "" || *remoteIP != "" || *remotePort != 0 || *localPort != 0 || *eitherPort != 0 || *acceptPID != 0 || *acceptComm != "" {
			logger.Error("托管模式不能与诊断/过滤模式组合")
			return 2
		}
		if *hostID == "" {
			logger.Error("托管模式必须指定 host-id")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if err := runManaged(ctx, logger, pipeline.Options{ClientCert: *clientCert, ClientKey: *clientKey, ServerURL: *serverURL, HostID: *hostID, TokenFile: *tokenFile, SpoolDir: *spoolDir, ConfigFile: *configFile, AllowInsecure: *allowInsecure}); err != nil {
			logger.Error("托管采集退出", "error", err)
			return 1
		}
		return 0
	}
	if !*tcpStates && !*network && (*remoteIP != "" || *remotePort != 0 || *localPort != 0 || *eitherPort != 0 || *states != "") {
		logger.Error("地址和端口筛选适用于 --watch-tcp-states 或 --watch-network；状态筛选仅适用于前者")
		return 2
	}
	if *network {
		if *accepts || *tcpAccepts || *watch || *connects || *tcpStates || *tcpSnapshot || *diagnose || *probe {
			logger.Error("统一网络模式不能与其他模式同时使用")
			return 2
		}
		if *states != "" || *acceptPID != 0 || *acceptComm != "" || *includeWouldBlock {
			logger.Error("统一模式当前仅支持 remote-ip 和 remote-port 过滤，避免静默丢弃另一类事件")
			return 2
		}
		filter, err := collector.NewTCPFilterWithPorts(*remoteIP, *remotePort, *localPort, *eitherPort, "")
		if err != nil {
			logger.Error("网络筛选配置错误", "error", err)
			return 2
		}
		logger.Info("统一网络输出筛选", "remote_ip", *remoteIP, "remote_port", *remotePort, "local_port", *localPort, "port", *eitherPort, "scope", "用户态输出")
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		if err := collector.WatchNetwork(ctx, logger, filter, func(event any) error { return encoder.Encode(event) }); err != nil {
			logger.Error("统一网络观测失败", "error", err)
			return 1
		}
		return 0
	}
	if *tcpAccepts {
		if *accepts || *watch || *connects || *tcpStates || *tcpSnapshot || *diagnose || *probe {
			logger.Error("TCP 接收模式不能与其他模式同时使用")
			return 2
		}
		if *acceptPID > 4294967295 || *includeWouldBlock {
			logger.Error("TCP 接收模式 PID 非法或不支持 would-block 选项")
			return 2
		}
		filter := collector.AcceptFilter{PID: uint32(*acceptPID), Comm: *acceptComm}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		if err := collector.WatchTCPAccepts(ctx, logger, func(e collector.TCPAcceptEvent) error {
			if !filter.Match(collector.AcceptEvent{PID: e.PID, Comm: e.Comm, Status: "accepted"}) {
				return nil
			}
			return encoder.Encode(e)
		}); err != nil {
			logger.Error("TCP 接收端点追踪失败", "error", err)
			return 1
		}
		return 0
	}
	if *accepts {
		if *acceptPID > 4294967295 {
			logger.Error("accept-pid 超出 uint32 范围")
			return 2
		}
		acceptFilter := collector.AcceptFilter{PID: uint32(*acceptPID), Comm: *acceptComm, IncludeWouldBlock: *includeWouldBlock}
		if *watch || *connects || *tcpStates || *tcpSnapshot || *diagnose || *probe {
			logger.Error("accept 追踪不能与其他模式同时使用")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		logger.Info("accept 输出筛选", "pid", *acceptPID, "comm", *acceptComm, "include_would_block", *includeWouldBlock, "scope", "用户态输出")
		var shown, hidden uint64
		defer func() { logger.Info("accept 输出统计", "shown", shown, "filtered", hidden) }()
		if err := collector.WatchAccepts(ctx, logger, func(event collector.AcceptEvent) error {
			if !acceptFilter.Match(event) {
				hidden++
				return nil
			}
			if err := encoder.Encode(event); err != nil {
				return err
			}
			shown++
			return nil
		}); err != nil {
			logger.Error("accept 追踪失败", "error", err)
			return 1
		}
		return 0
	}
	if *acceptPID != 0 || *acceptComm != "" || *includeWouldBlock {
		logger.Error("accept 筛选参数仅适用于 --watch-accepts")
		return 2
	}
	filter, err := collector.NewTCPFilterWithPorts(*remoteIP, *remotePort, *localPort, *eitherPort, *states)
	if err != nil {
		logger.Error("TCP 筛选配置错误", "error", err)
		return 2
	}
	if *connects {
		if *tcpStates {
			logger.Error("只能选择一种实时采集模式")
			return 2
		}
		if *watch || *tcpSnapshot || *diagnose || *probe {
			logger.Error("connect 追踪不能与其他模式同时使用")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		if err := collector.WatchConnects(ctx, logger, func(event collector.ConnectEvent) error { return encoder.Encode(event) }); err != nil {
			logger.Error("connect 追踪失败", "error", err)
			return 1
		}
		return 0
	}
	if *tcpSnapshot {
		if *tcpStates {
			logger.Error("TCP 快照不能与状态追踪同时使用")
			return 2
		}
		if *watch || *diagnose || *probe {
			logger.Error("TCP 快照不能与其他模式同时使用")
			return 2
		}
		if runtime.GOOS != "linux" {
			logger.Error("TCP 快照仅支持 Linux")
			return 1
		}
		rows, err := collector.ReadTCPSnapshot(os.DirFS("/proc"))
		if err != nil {
			logger.Error("读取 TCP 快照失败", "error", err)
			return 1
		}
		if _, err := collector.AttachTCPOwners("/proc", rows); err != nil {
			logger.Warn("进程归属不完整", "error", err)
		}
		encoder := json.NewEncoder(os.Stdout)
		for _, row := range rows {
			if err := encoder.Encode(row); err != nil {
				logger.Error("输出快照失败", "error", err)
				return 1
			}
		}
		logger.Info("TCP 快照完成", "connections", len(rows), "scope", "当前网络命名空间", "note", "非原子快照，可能遗漏短连接；未实现实时 TCP 追踪")
		return 0
	}
	if *watch {
		if *tcpStates {
			logger.Error("只能选择一种实时采集模式")
			return 2
		}
		if *diagnose || *probe {
			logger.Error("采集模式不能与诊断模式同时使用")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		if err := collector.WatchProcesses(ctx, logger, func(event collector.ProcessEvent) error { return encoder.Encode(event) }); err != nil {
			logger.Error("进程采集失败", "error", err)
			return 1
		}
		return 0
	}
	if *tcpStates {
		if *diagnose || *probe {
			logger.Error("状态追踪不能与诊断同时使用")
			return 2
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		encoder := json.NewEncoder(os.Stdout)
		logger.Info("TCP 输出筛选", "remote_ip", *remoteIP, "remote_port", *remotePort, "local_port", *localPort, "port", *eitherPort, "states", *states, "scope", "用户态输出")
		if err := collector.WatchTCPStates(ctx, logger, func(event collector.TCPStateEvent) error {
			if !filter.Match(event) {
				return nil
			}
			return encoder.Encode(event)
		}); err != nil {
			logger.Error("TCP 状态追踪失败", "error", err)
			return 1
		}
		return 0
	}
	if !*diagnose && !*probe {
		logger.Error("请选择 --run 托管采集、--watch-network 本地采集或 --diagnose 环境诊断")
		return 2
	}
	report := collector.ProbeEnvironment(runtime.GOOS, runtime.GOARCH, os.DirFS("/"))
	for _, reason := range report.Diagnostics {
		logger.Warn("环境诊断提示", "reason", reason)
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	var output any = report
	if *probe {
		features := collector.ProbeFeatures()
		for name, result := range features.Checks {
			if result.Status != "supported" {
				logger.Warn("eBPF 能力受限", "feature", name, "status", result.Status, "reason", result.Reason)
			}
		}
		for _, note := range features.Notes {
			logger.Info("eBPF 探测说明", "reason", note)
		}
		output = struct {
			Environment collector.Environment   `json:"environment"`
			EBPF        collector.FeatureReport `json:"ebpf"`
		}{report, features}
	}
	if err := encoder.Encode(output); err != nil {
		logger.Error("输出诊断失败", "error", err)
		return 1
	}
	logger.Info("环境诊断完成", "os", report.OS, "arch", report.Arch, "collection_status", report.CollectionStatus)
	return 0
}
