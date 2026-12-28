# v1 接口契约

线上使用 HTTP JSON，见 openapi/openapi.yaml。Agent 使用独立 Bearer 令牌，主机身份由服务端绑定。批量上传仅当 accepted 等于整批事件数时确认。重发复用原事件 ID。能力和事件载荷允许扩展，原始 JSON 保留大整数精度。

proto 目录描述 v1 消息，生成的 BatchAck 在收发两端使用。没有启用 gRPC。用 protojson 导出时使用 UseProtoNames 保持蛇形字段名。不要用 Struct 中的浮点数转换高精度计数。

在根目录使用 Buf 1.70.0 和 protoc-gen-go v1.36.11 执行

```sh
buf generate api/proto --template api/buf.gen.yaml
go test ./api/... ./internal/pipeline ./internal/server
git diff --exit-code -- api/v1
```

新增字段保持向后兼容，删除字段保留原编号和名称。破坏性修改使用新版本路径和包名。
