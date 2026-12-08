package config

import (
	"bytes"
	"fmt"
	"reflect"

	"go.yaml.in/yaml/v3"
)

type serverYAML struct{ decoder *yaml.Decoder }

var serverSections = map[string]map[string]string{
	"server":     {"listen": "listen", "web_dir": "web_dir", "artifact_dir": "artifact_dir", "tls_cert": "tls_cert", "tls_key": "tls_key"},
	"logging":    {"level": "log_level"},
	"postgresql": {"dsn": "postgres_dsn"},
	"clickhouse": {"dsn": "clickhouse_dsn"},
	"sqlite":     {"path": "db_path", "max_events": "max_events"},
	"auth":       {"enabled": "accounts", "bootstrap_password": "bootstrap_password", "bootstrap_password_file": "bootstrap_password_file", "secure_cookie": "secure_cookie"},
	"agents":     {"tokens": "agent_tokens", "credentials_file": "credentials_file"},
}

// Decode 接受分组配置及旧版平铺字段，拒绝未知字段和重复声明。
func (d *serverYAML) Decode(value any) error {
	var doc yaml.Node
	if err := d.decoder.Decode(&doc); err != nil {
		return err
	}
	config, ok := value.(*Server)
	if !ok || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("服务端配置必须为一个映射")
	}
	fields := map[string]bool{}
	typ := reflect.TypeFor[Server]()
	for i := range typ.NumField() {
		fields[typ.Field(i).Tag.Get("yaml")] = true
	}
	flat := yaml.Node{Kind: yaml.MappingNode}
	add := func(name string, node *yaml.Node) error {
		if !fields[name] {
			return fmt.Errorf("未知或重复字段 %s", name)
		}
		delete(fields, name)
		flat.Content = append(flat.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name}, node)
		return nil
	}
	top := doc.Content[0].Content
	sections := map[string]bool{}
	for i := 0; i < len(top); i += 2 {
		name, node := top[i].Value, top[i+1]
		section, grouped := serverSections[name]
		if !grouped {
			if err := add(name, node); err != nil {
				return err
			}
			continue
		}
		if sections[name] || node.Kind != yaml.MappingNode {
			return fmt.Errorf("配置分组 %s 重复或格式无效", name)
		}
		sections[name] = true
		if name == "postgresql" || name == "clickhouse" {
			data, err := yaml.Marshal(node)
			if err != nil {
				return err
			}
			decoder := yaml.NewDecoder(bytes.NewReader(data))
			decoder.KnownFields(true)
			if name == "postgresql" {
				err = decoder.Decode(&config.Postgres)
			} else {
				err = decoder.Decode(&config.ClickHouse)
			}
			if err != nil {
				return err
			}
			for _, key := range node.Content {
				if key.Value == "dsn" {
					if !fields[section["dsn"]] {
						return fmt.Errorf("重复数据库 DSN")
					}
					delete(fields, section["dsn"])
					break
				}
			}
			continue
		}
		for j := 0; j < len(node.Content); j += 2 {
			key := node.Content[j].Value
			target, exists := section[key]
			if !exists {
				return fmt.Errorf("未知配置字段 %s.%s", name, key)
			}
			if err := add(target, node.Content[j+1]); err != nil {
				return err
			}
		}
	}
	return flat.Decode(config)
}
