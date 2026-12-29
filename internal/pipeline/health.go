package pipeline

import (
	"bytes"
	"errors"
	"os"
)

// CheckSpool 使用独立临时文件测试队列所在目录，不入队、不占用事件序号。
func (c *Client) CheckSpool() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("队列已关闭")
	}
	const probe = "netmonitor-spool-check"
	if c.opts.MaxSpoolBytes-c.queuedBytes < int64(len(probe)) {
		return ErrCapacity
	}
	f, err := os.CreateTemp(c.opts.SpoolDir, ".pending-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.WriteString(probe); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, []byte(probe)) {
		return errors.New("队列自检内容不一致")
	}
	if err = os.Remove(name); err != nil {
		return err
	}
	return c.syncDir()
}
