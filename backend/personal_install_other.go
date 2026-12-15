//go:build !windows

package backend

import "errors"

func waitPersonalController(pid int) error { return errors.New("请通过安装包更新此平台") }
