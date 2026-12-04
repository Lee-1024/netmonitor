// Agent 当前提供只读环境诊断，真实采集后端接入前不启动伪采集循环。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"netmonitor/internal/collector"
	"netmonitor/internal/logging"
	"os"
	"os/signal"
	"runtime"
	"syscall"
)

func main() { os.Exit(run()) }

func run() int {
	fs := flag.NewFlagSet("agent", flag.ContinueOnError)
	diagnose := fs.Bool("diagnose", false, "输出主机环境诊断 JSON 后退出")
	probe := fs.Bool("probe-ebpf", false, "实际探测 eBPF 能力（临时创建 BPF 对象）")
	watch := fs.Bool("watch-processes", false, "持续采集执行与线程退出事件")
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
	if *watch {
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
	if !*diagnose && !*probe {
		logger.Error("实际采集尚未实现，请使用 --diagnose 检查环境")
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
