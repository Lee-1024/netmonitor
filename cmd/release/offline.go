package main

import (
	"bytes"
	"debug/elf"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"

	"netmonitor/internal/updater"
)

func readArtifact(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	const maxSize = 128 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSize {
		return nil, fmt.Errorf("制品超过 128 MiB")
	}
	return data, nil
}

func validateELF(data []byte, arch string) error {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer f.Close()
	want := map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}
	if f.Machine != want[arch] || f.Class != elf.ELFCLASS64 || f.Data != elf.ELFDATA2LSB || (f.Type != elf.ET_EXEC && f.Type != elf.ET_DYN) || f.Entry == 0 {
		return fmt.Errorf("ELF 制品与目标架构不匹配或无入口")
	}
	for _, seg := range f.Progs {
		if seg.Type == elf.PT_LOAD && seg.Flags&elf.PF_X != 0 && f.Entry >= seg.Vaddr && f.Entry-seg.Vaddr < seg.Filesz && seg.Off <= uint64(len(data)) && seg.Filesz <= uint64(len(data))-seg.Off {
			return nil
		}
	}
	return fmt.Errorf("ELF 入口不在有效可执行段内")
}

// 离线验证后用摘要命名。同目录硬链接原子发布，不覆盖已有文件。
func importOffline(manifest, binary, public, dir, base string) (updater.Manifest, error) {
	var m updater.Manifest
	if dir == "" || public == "" || updater.ValidateURL(base) != nil {
		return m, fmt.Errorf("请指定仓库、可信公钥和下载目录 URL")
	}
	u, err := url.Parse(base)
	if err != nil || u.RawQuery != "" || u.ForceQuery {
		return m, fmt.Errorf("下载目录不能含查询参数")
	}
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return m, err
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&m) != nil || decoder.Decode(new(any)) != io.EOF || m.ID != "" || m.HostID != "" {
		return m, fmt.Errorf("离线清单格式错误")
	}
	if err = m.VerifyTrusted(public); err != nil {
		return m, err
	}
	data, err := readArtifact(binary)
	if err != nil {
		return m, err
	}
	if err = m.VerifyBinary(data); err != nil {
		return m, err
	}
	if err = validateELF(data, m.Arch); err != nil {
		return m, err
	}
	if err = os.MkdirAll(dir, 0750); err != nil {
		return m, err
	}
	name := "agent-" + m.SHA256
	m.URL = u.JoinPath(name).String()
	path := filepath.Join(dir, name)
	tmp, err := os.CreateTemp(dir, ".import-*")
	if err != nil {
		return m, err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Chmod(0644)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return m, err
	}
	if closeErr != nil {
		return m, closeErr
	}
	if err = os.Link(tmp.Name(), path); os.IsExist(err) {
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.Mode().IsRegular() {
			return m, fmt.Errorf("仓库目标不是普通文件")
		}
		existing, readErr := readArtifact(path)
		if readErr != nil {
			return m, readErr
		}
		err = m.VerifyBinary(existing)
	}
	return m, err
}
