//go:build linux

package collector

import (
	"fmt"
	"github.com/cilium/ebpf/btf"
	"runtime"
)

// btfField 只穿透匿名结构/联合体，处理 sock_common 中匿名地址与端口联合体。
func btfField(t btf.Type, name string) (int, int, error) {
	var members []btf.Member
	switch v := btf.UnderlyingType(t).(type) {
	case *btf.Struct:
		members = v.Members
	case *btf.Union:
		members = v.Members
	default:
		return 0, 0, fmt.Errorf("非复合类型")
	}
	for _, m := range members {
		if m.Offset%8 != 0 || m.BitfieldSize != 0 {
			continue
		}
		if m.Name == name {
			size, err := btf.Sizeof(m.Type)
			return int(m.Offset / 8), size, err
		}
		if m.Name == "" {
			offset, size, err := btfField(m.Type, name)
			if err == nil {
				return int(m.Offset/8) + offset, size, nil
			}
		}
	}
	return 0, 0, fmt.Errorf("BTF 缺少字段 %s", name)
}

func loadSocketLayout() (socketLayout, int, int, error) {
	var l socketLayout
	spec, err := btf.LoadKernelSpec()
	if err != nil {
		return l, 0, 0, fmt.Errorf("加载内核 BTF: %w", err)
	}
	var sock, common, regs *btf.Struct
	for name, target := range map[string]**btf.Struct{"sock": &sock, "sock_common": &common, "pt_regs": &regs} {
		if err = spec.TypeByName(name, target); err != nil {
			return l, 0, 0, err
		}
	}
	base, _, err := btfField(sock, "__sk_common")
	if err != nil {
		return l, 0, 0, err
	}
	fields := []struct {
		name string
		size int
		dest *int
	}{{"skc_family", 2, &l.Family}, {"skc_num", 2, &l.LocalPort}, {"skc_dport", 2, &l.RemotePort}, {"skc_rcv_saddr", 4, &l.Local4}, {"skc_daddr", 4, &l.Remote4}, {"skc_v6_rcv_saddr", 16, &l.Local6}, {"skc_v6_daddr", 16, &l.Remote6}}
	for _, field := range fields {
		offset, size, err := btfField(common, field.name)
		if err != nil {
			return l, 0, 0, err
		}
		if size != field.size || offset+size > 256 {
			return l, 0, 0, fmt.Errorf("BTF 字段 %s 布局不支持", field.name)
		}
		*field.dest = offset
		if offset+size > l.Size {
			l.Size = offset + size
		}
	}
	var regName string
	switch runtime.GOARCH {
	case "amd64":
		regName = "ax"
	case "arm64":
		regName = "regs"
	default:
		return l, 0, 0, fmt.Errorf("不支持的寄存器架构 %s", runtime.GOARCH)
	}
	ret, size, err := btfField(regs, regName)
	if err != nil {
		return l, 0, 0, err
	}
	if (runtime.GOARCH == "amd64" && size != 8) || (runtime.GOARCH == "arm64" && size < 8) || ret > 256 || base > 4096 {
		return l, 0, 0, fmt.Errorf("寄存器或 socket 布局越界")
	}
	return l, base, ret, nil
}
