//go:build windows

package backend

import (
	"errors"
	"golang.org/x/sys/windows"
)

func waitPersonalController(pid int) error {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	event, err := windows.WaitForSingleObject(h, 120000)
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("原控制器仍在运行，已取消更新")
	}
	return nil
}
