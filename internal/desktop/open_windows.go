package desktop

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Open(addr, ticket string) error {
	return openTarget("http://" + addr + "/#launch=" + ticket)
}

func openTarget(target string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	path, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	ret, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(path)), 0, 0, 1)
	if ret <= 32 {
		return errors.New("could not open target")
	}
	return nil
}

func Alert(message string) {
	title, _ := windows.UTF16PtrFromString("Breeze")
	body, _ := windows.UTF16PtrFromString(message)
	windows.MessageBox(0, body, title, windows.MB_ICONERROR)
}
