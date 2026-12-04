//go:build windows

package platform

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostThreadMessageW  = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadId  = kernel32.NewProc("GetCurrentThreadId")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
)

// fakeBrowser opens a window titled title with a text box holding address,
// in the foreground, and pumps its messages until the test ends.
func fakeBrowser(t *testing.T, title, address string) (window, edit uintptr) {
	type made struct{ window, edit, tid uintptr }
	ch := make(chan made)
	go func() {
		runtime.LockOSThread()
		u := func(s string) uintptr { p, _ := windows.UTF16PtrFromString(s); return uintptr(unsafe.Pointer(p)) }
		const wsOverlappedWindow, wsVisible, wsChild = 0x00CF0000, 0x10000000, 0x40000000
		w, _, _ := procCreateWindowExW.Call(0, u("STATIC"), u(title), wsOverlappedWindow|wsVisible, 10, 10, 500, 200, 0, 0, 0, 0)
		e, _, _ := procCreateWindowExW.Call(0, u("EDIT"), u(address), wsChild|wsVisible, 10, 10, 400, 24, w, 0, 0, 0)
		procSetForegroundWindow.Call(w)
		tid, _, _ := procGetCurrentThreadId.Call()
		ch <- made{w, e, tid}
		var msg [64]byte
		for {
			if r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0); int32(r) <= 0 {
				procDestroyWindow.Call(w) // gone, so nothing waits on it later
				return
			}
			procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg[0])))
		}
	}()
	m := <-ch
	t.Cleanup(func() { procPostThreadMessageW.Call(m.tid, 0x0012 /* WM_QUIT */, 0, 0) })
	if m.window == 0 || m.edit == 0 {
		t.Fatal("no window")
	}
	time.Sleep(300 * time.Millisecond)
	return m.window, m.edit
}

// inForeground skips the test when the window can't be brought to the
// foreground (a CI machine without an interactive desktop).
func inForeground(t *testing.T, w uintptr) {
	if fg, _ := foregroundWindow(); fg != w {
		t.Skip("the test window can't be brought to the foreground here")
	}
}

func underWine() bool {
	return windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil
}

// The COM plumbing: UI Automation is created, elements are read, and a
// string property comes back through a VARIANT the same as directly.
func TestUIAutomationCalls(t *testing.T) {
	_, edit := fakeBrowser(t, "Cats - Fake Browser", "www.example.com/page")
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		windows.CoInitializeEx(0, coinitMultithreaded)
		var p unsafe.Pointer
		if hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
			uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&p))); int32(hr) < 0 {
			t.Errorf("CoCreateInstance %x", uint32(hr))
			return
		}
		u := &uia{auto: com{p}}
		defer u.auto.release()
		e := u.fromHandle(edit)
		defer e.release()
		if !e.ok() || u.controlType(e) != uiaEditControlType || !u.matches(e, uiaControlTypeProperty, uiaEditControlType) {
			t.Errorf("the text box is not an Edit (%d)", u.controlType(e))
		}
		// Wine names a text box after its text; Windows gives it no name.
		name := u.str(e, mGetCurrentName)
		if underWine() {
			if name != "www.example.com/page" {
				t.Errorf("name %q", name)
			}
			return // Wine 9 doesn't read properties through VARIANTs
		}
		if v, ok := u.propString(e, uiaNameProperty); !ok || v != name {
			t.Errorf("name %q, through a VARIANT %q %v", name, v, ok)
		}
		if v, ok := u.value(e); !ok || v != "www.example.com/page" {
			t.Errorf("value %q %v", v, ok)
		}
	}()
	<-done
}

// End to end: the reader finds the text box in the window in the
// foreground. Wine's UI Automation doesn't list a window's child
// controls, so this only runs on Windows itself.
func TestReadAddressBar(t *testing.T) {
	if underWine() {
		t.Skip("Wine's UI Automation doesn't list child windows")
	}
	w, _ := fakeBrowser(t, "Cats - Fake Browser", "www.example.com/page?q=1")
	inForeground(t, w)
	// The first call starts UI Automation, which can take longer than a
	// sample is allowed; the tracker just tries again at the next one.
	var tab BrowserTab
	for i := 0; i < 20 && !tab.Known; i++ {
		tab = Windows{}.ForegroundTab(uint32(os.Getpid()), "chrome.exe")
		if !tab.Known {
			time.Sleep(250 * time.Millisecond)
		}
	}
	// On a desktop someone is using, another window (the terminal running
	// the tests, a click elsewhere) can take the foreground while this
	// waits; the reader then rightly says it doesn't know the tab.
	if fg, _ := foregroundWindow(); !tab.Known && fg != w {
		t.Skipf("the test window lost the foreground to %#x", fg)
	}
	if !tab.Known || tab.Address != "www.example.com/page?q=1" || tab.Private {
		t.Fatalf("tab %+v", tab)
	}
	if report := (Windows{}).BrowserReport(); !strings.Contains(report, "Address: www.example.com/page?q=1") {
		t.Fatalf("report:\n%s", report)
	}
}

// Asking about a window that isn't the program's gives nothing.
func TestForegroundTabOtherProgram(t *testing.T) {
	w, _ := fakeBrowser(t, "Cats - Fake Browser", "www.example.com")
	inForeground(t, w)
	if tab := (Windows{}).ForegroundTab(1, "chrome.exe"); tab.Known {
		t.Fatalf("tab %+v for another program", tab)
	}
	if r := (Windows{}).BrowserReport(); !strings.Contains(r, "Title: Cats - Fake Browser") {
		t.Fatalf("report:\n%s", r)
	}
}

// A COM method's out-parameter arrives even when the call grows the
// goroutine's stack (and so moves it) before the method writes it.
func TestCOMCallOutParamSurvivesStackGrowth(t *testing.T) {
	var deep func(n int) byte
	deep = func(n int) byte {
		var pad [1024]byte
		pad[n%len(pad)] = byte(n)
		if n == 0 {
			return pad[0]
		}
		return deep(n-1) + pad[n%len(pad)]
	}
	method := windows.NewCallback(func(this uintptr, out *uintptr) uintptr {
		deep(256) // 256 KB of stack: the goroutine's stack is copied
		*out = 0xC0FFEE
		return 0
	})
	vtbl := []uintptr{method}
	obj := &struct{ vtbl *uintptr }{&vtbl[0]}
	c := com{unsafe.Pointer(obj)}
	done := make(chan uintptr)
	go func() { // a fresh goroutine with a small stack, like uiaLoop's
		var p uintptr
		c.call(0, uintptr(unsafe.Pointer(&p)))
		done <- p
	}()
	if got := <-done; got != 0xC0FFEE {
		t.Fatalf("out-parameter lost: got %#x", got)
	}
}
