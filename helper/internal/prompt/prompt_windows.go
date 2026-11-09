//go:build windows

package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// New returns the Asker for this computer: native dialogs. pages is unused
// on Windows, which always has them.
func New(pages *Pages) Asker { return winAsker{} }

// PageOpener opens a page prompt in the default browser.
func PageOpener(url string) error { return shellOpen(url) }

// Notify shows msg in a message box; a helper started without a console has
// nowhere else to say it.
func Notify(msg string) {
	windows.MessageBox(0, utf16(msg), utf16(Title), windows.MB_OK|windows.MB_ICONINFORMATION|windows.MB_TOPMOST|windows.MB_SETFOREGROUND)
}

type winAsker struct{}

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")

	procSetWindowPos        = user32.NewProc("SetWindowPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procCreateActCtxW       = kernel32.NewProc("CreateActCtxW")
	procActivateActCtx      = kernel32.NewProc("ActivateActCtx")
	procDeactivateActCtx    = kernel32.NewProc("DeactivateActCtx")
	procCoInitializeEx      = ole32.NewProc("CoInitializeEx")
	procCoUninitialize      = ole32.NewProc("CoUninitialize")
	procCoCreateInstance    = ole32.NewProc("CoCreateInstance")
	procSHCreateItem        = shell32.NewProc("SHCreateItemFromParsingName")
)

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil { // a NUL inside: show the text without it
		p, _ = windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	}
	return p
}

// ---- Allow / Deny ----------------------------------------------------------

const (
	idAllow = 100
	idDeny  = 101
	idYes   = 6 // MessageBox IDYES

	tdfAllowDialogCancellation = 0x0008
	tdnCreated                 = 0

	hwndTopmost   = ^uintptr(0) // (HWND)-1
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpShowWindow = 0x0040
)

// AskAllow shows a task dialog with Allow and Deny buttons, kept on top. If
// the task dialog can't be shown (comctl32 v6 missing), it falls back to a
// Yes/No message box that says which is which.
func (winAsker) AskAllow(origin string) (bool, error) {
	ok, err := taskDialogAllow(origin)
	if err == nil {
		return ok, nil
	}
	text := AllowText(origin) + "\n\nChoose Yes to allow, or No to deny."
	ret, merr := windows.MessageBox(0, utf16(text), utf16(Title),
		windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2|windows.MB_TOPMOST|windows.MB_SETFOREGROUND)
	if ret == 0 {
		return false, fmt.Errorf("couldn't show the Allow step: task dialog: %v; message box: %v", err, merr)
	}
	return ret == idYes, nil
}

// TaskDialogIndirect lives only in comctl32 v6, which a program gets through
// an activation context. The helper has no embedded manifest, so it writes
// one to its temp folder and activates it around each call.
const commonControlsManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
<dependency><dependentAssembly>
<assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
</dependentAssembly></dependency>
</assembly>
`

type actCtx struct {
	cbSize                 uint32
	dwFlags                uint32
	lpSource               *uint16
	wProcessorArchitecture uint16
	wLangID                uint16
	lpAssemblyDirectory    *uint16
	lpResourceName         *uint16
	lpApplicationName      *uint16
	hModule                windows.Handle
}

var (
	v6Once     sync.Once
	v6Ctx      uintptr
	v6Dialog   uintptr // TaskDialogIndirect
	v6Err      error
	v6Callback uintptr
)

func loadTaskDialog() {
	dir := filepath.Join(os.TempDir(), "hops-helper")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		v6Err = err
		return
	}
	path := filepath.Join(dir, "common-controls.manifest")
	if err := os.WriteFile(path, []byte(commonControlsManifest), 0o600); err != nil {
		v6Err = err
		return
	}
	ac := actCtx{lpSource: utf16(path)}
	ac.cbSize = uint32(unsafe.Sizeof(ac))
	h, _, err := procCreateActCtxW.Call(uintptr(unsafe.Pointer(&ac)))
	if h == uintptr(windows.InvalidHandle) {
		v6Err = fmt.Errorf("CreateActCtx: %w", err)
		return
	}
	v6Ctx = h
	var cookie uintptr
	if r, _, err := procActivateActCtx.Call(h, uintptr(unsafe.Pointer(&cookie))); r == 0 {
		v6Err = fmt.Errorf("ActivateActCtx: %w", err)
		return
	}
	defer procDeactivateActCtx.Call(0, cookie)
	mod, err := windows.LoadLibrary("comctl32.dll")
	if err != nil {
		v6Err = err
		return
	}
	v6Dialog, v6Err = windows.GetProcAddress(mod, "TaskDialogIndirect")
	v6Callback = syscall.NewCallback(func(hwnd, msg, wparam, lparam, data uintptr) uintptr {
		if msg == tdnCreated {
			procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
			procSetForegroundWindow.Call(hwnd)
		}
		return 0 // S_OK
	})
}

func taskDialogAllow(origin string) (bool, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	v6Once.Do(loadTaskDialog)
	if v6Err != nil {
		return false, v6Err
	}
	var cookie uintptr
	if r, _, err := procActivateActCtx.Call(v6Ctx, uintptr(unsafe.Pointer(&cookie))); r == 0 {
		return false, fmt.Errorf("ActivateActCtx: %w", err)
	}
	defer procDeactivateActCtx.Call(0, cookie)

	title, instr := utf16(Title), utf16(AllowText(origin))
	allow, deny := utf16(AllowLabel), utf16(DenyLabel)
	ptr := int(unsafe.Sizeof(uintptr(0)))
	buttons := taskDialogButtons(ptr, []int32{idAllow, idDeny},
		[]uintptr{uintptr(unsafe.Pointer(allow)), uintptr(unsafe.Pointer(deny))})
	cfg := taskDialogConfig(ptr, taskDialogFields{
		Flags:         tdfAllowDialogCancellation,
		Title:         uintptr(unsafe.Pointer(title)),
		Instruction:   uintptr(unsafe.Pointer(instr)),
		Buttons:       uintptr(unsafe.Pointer(&buttons[0])),
		NButtons:      2,
		DefaultButton: idDeny,
		Callback:      v6Callback,
	})
	var pressed int32
	hr, _, _ := syscall.SyscallN(v6Dialog, uintptr(unsafe.Pointer(&cfg[0])), uintptr(unsafe.Pointer(&pressed)), 0, 0)
	runtime.KeepAlive(title)
	runtime.KeepAlive(instr)
	runtime.KeepAlive(allow)
	runtime.KeepAlive(deny)
	runtime.KeepAlive(buttons)
	runtime.KeepAlive(cfg)
	if int32(hr) < 0 {
		return false, fmt.Errorf("TaskDialogIndirect: HRESULT %#x", uint32(hr))
	}
	return pressed == idAllow, nil // Deny, Esc and closing all deny
}

// ---- Folder chooser (IFileOpenDialog) ---------------------------------------

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE, Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidIFileOpenDialog  = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768, Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidIShellItem       = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE, Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}
)

const (
	coinitApartmentThreaded = 0x2
	coinitDisableOLE1DDE    = 0x4
	clsctxInprocServer      = 0x1
	rpcEChangedMode         = 0x80010106
	hrCancelled             = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)

	fosPickFolders     = 0x20
	fosForceFileSystem = 0x40
	fosPathMustExist   = 0x800

	sigdnFileSysPath = 0x80058000

	// vtable slots
	vRelease        = 2
	vShow           = 3
	vSetOptions     = 9
	vGetOptions     = 10
	vSetFolder      = 12
	vSetTitle       = 17
	vGetResult      = 20
	vGetDisplayName = 5 // IShellItem
)

type comObj struct{ vtbl *[32]uintptr }

func (o *comObj) call(slot int, args ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return uint32(r)
}

func (o *comObj) release() { o.call(vRelease) }

func failed(hr uint32) bool { return int32(hr) < 0 }

// ChooseFolder shows the system folder picker.
func (winAsker) ChooseFolder(start string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOLE1DDE)
	switch {
	case uint32(hr) == rpcEChangedMode:
	case failed(uint32(hr)):
		return "", fmt.Errorf("CoInitializeEx: HRESULT %#x", uint32(hr))
	default:
		defer procCoUninitialize.Call()
	}

	var dlg *comObj
	hr, _, _ = procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIFileOpenDialog)), uintptr(unsafe.Pointer(&dlg)))
	if failed(uint32(hr)) || dlg == nil {
		return "", fmt.Errorf("creating the folder chooser: HRESULT %#x", uint32(hr))
	}
	defer dlg.release()

	var opts uint32
	if r := dlg.call(vGetOptions, uintptr(unsafe.Pointer(&opts))); failed(r) {
		return "", fmt.Errorf("folder chooser GetOptions: HRESULT %#x", r)
	}
	if r := dlg.call(vSetOptions, uintptr(opts|fosPickFolders|fosForceFileSystem|fosPathMustExist)); failed(r) {
		return "", fmt.Errorf("folder chooser SetOptions: HRESULT %#x", r)
	}
	title := utf16(FolderTitle)
	dlg.call(vSetTitle, uintptr(unsafe.Pointer(title)))
	runtime.KeepAlive(title)
	if start != "" {
		var item *comObj
		sp := utf16(start)
		r, _, _ := procSHCreateItem.Call(uintptr(unsafe.Pointer(sp)), 0, uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&item)))
		runtime.KeepAlive(sp)
		if !failed(uint32(r)) && item != nil {
			dlg.call(vSetFolder, uintptr(unsafe.Pointer(item)))
			item.release()
		} // a start folder that is gone just opens the picker elsewhere
	}

	switch r := dlg.call(vShow, 0); {
	case r == hrCancelled:
		return "", ErrCancelled
	case failed(r):
		return "", fmt.Errorf("showing the folder chooser: HRESULT %#x", r)
	}
	var item *comObj
	if r := dlg.call(vGetResult, uintptr(unsafe.Pointer(&item))); failed(r) || item == nil {
		return "", fmt.Errorf("reading the chosen folder: HRESULT %#x", r)
	}
	defer item.release()
	var name *uint16
	if r := item.call(vGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); failed(r) || name == nil {
		return "", fmt.Errorf("the chosen folder has no file system path: HRESULT %#x", r)
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}

// ---- Open folder -------------------------------------------------------------

// OpenFolder opens path in File Explorer.
func (winAsker) OpenFolder(path string) error {
	if err := checkFolder(path); err != nil {
		return err
	}
	return shellOpen(path)
}

func shellOpen(target string) error {
	if err := windows.ShellExecute(0, utf16("open"), utf16(target), nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("opening %s: %w", target, err)
	}
	return nil
}
