// Package buildinfo 提供发布版本标识，通过 -ldflags -X 设置，不读取 Git 或执行外部命令。
package buildinfo

var Version = "0.1.0-dev"
