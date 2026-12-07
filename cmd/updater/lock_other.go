//go:build !linux

package main

import "fmt"

func acquireLock(string) (func(), error) { return nil, fmt.Errorf("升级器仅支持 Linux") }
