// Package server 提供中央服务 HTTP 生命周期和路由。
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// NewHandler 区分存活与就绪：尚未接入存储，不能把存活冒充业务就绪。
func NewHandler(logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("{\"status\":\"not_ready\",\"reason\":\"storage_not_configured\"}\n"))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		mux.ServeHTTP(w, r)
		// 不记录原始 URL/查询参数，避免敏感信息及高基数日志；探活仅写 DEBUG。
		logger.Debug("HTTP 请求处理完成", "method", r.Method, "duration_ms", time.Since(start).Milliseconds())
	})
}

// Run 负责监听及优雅退出。取消上下文后停止接收新请求，最多等待十秒。
func Run(ctx context.Context, address string, logger *slog.Logger) error {
	return RunHandler(ctx, address, logger, NewHandler(logger), "", "", nil)
}

// RunHandler 共用优雅退出逻辑，TLS 证书配置由启动层验证。
func RunHandler(ctx context.Context, address string, logger *slog.Logger, handler http.Handler, cert, key string, tlsConfig *tls.Config) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return err
	}
	return serveListener(ctx, listener, logger, handler, cert, key, tlsConfig)
}

func serveListener(ctx context.Context, listener net.Listener, logger *slog.Logger, handler http.Handler, cert, key string, tlsConfig *tls.Config) error {
	// 终止长期订阅，同时允许普通请求在 Shutdown 期限内完成。
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/live" {
			stream, cancel := context.WithCancel(r.Context())
			defer cancel()
			stop := context.AfterFunc(ctx, cancel)
			defer stop()
			r = r.WithContext(stream)
		}
		handler.ServeHTTP(w, r)
	})
	srv := &http.Server{TLSConfig: tlsConfig, Handler: wrapped, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	done := make(chan error, 1)
	go func() {
		if cert != "" {
			done <- srv.ServeTLS(listener, cert, key)
		} else {
			done <- srv.Serve(listener)
		}
	}()
	logger.Info("中央服务已启动", "listen", listener.Addr().String())
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		logger.Info("正在停止中央服务")
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
			return err
		}
		err := <-done
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		logger.Info("中央服务已停止")
		return nil
	}
}
