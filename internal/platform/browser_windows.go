//go:build windows

package platform

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Reading a browser's address bar uses UI Automation, the accessibility
// interface screen readers use: no browser extension and no admin rights.
// UI Automation is COM, so all calls run on one OS thread of their own; a
// call that hangs (a busy browser) only makes the tracker skip the site.

var (
	ole32                = windows.NewLazySystemDLL("ole32.dll")
	oleaut32             = windows.NewLazySystemDLL("oleaut32.dll")
	procCoCreateInstance = ole32.NewProc("CoCreateInstance")
	procSysFreeString    = oleaut32.NewProc("SysFreeString")
	procSysAllocString   = oleaut32.NewProc("SysAllocString")
	procVariantClear     = oleaut32.NewProc("VariantClear")
	procGetWindowTextW   = user32.NewProc("GetWindowTextW")
	procGetClassNameW    = user32.NewProc("GetClassNameW")

	clsidCUIAutomation = windows.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidIUIAutomation   = windows.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
)

// UI Automation constants (UIAutomationClient.h).
const (
	uiaControlTypeProperty  = 30003
	uiaNameProperty         = 30005
	uiaAutomationIDProperty = 30011
	uiaClassNameProperty    = 30012
	uiaValueValueProperty   = 30045

	uiaButtonControlType = 50000
	uiaEditControlType   = 50004

	treeScopeDescendants = 4

	vtI4   = 3
	vtBSTR = 8

	clsctxInprocServer   = 1
	coinitMultithreaded  = 0
	uiaTimeout           = 800 * time.Millisecond
	addressRetry         = 5 * time.Second // how often a missing address bar is looked for again
	reportMaxNodes       = 900
	reportMaxDepth       = 12
	maxAncestorsToSearch = 4
)

// Method indexes in the COM vtables.
const (
	mRelease = 2

	// IUIAutomation
	mElementFromHandle       = 6
	mGetControlViewWalker    = 14
	mCreateTrueCondition     = 21
	mCreatePropertyCondition = 23

	// IUIAutomationElement
	mFindFirst               = 5
	mFindAll                 = 6
	mGetCurrentPropertyValue = 10
	mGetCurrentControlType   = 21
	mGetCurrentName          = 23
	mGetCurrentAutomationID  = 29
	mGetCurrentClassName     = 30

	// IUIAutomationElementArray
	mArrayLength  = 3
	mArrayElement = 4

	// IUIAutomationTreeWalker
	mGetParentElement      = 3
	mGetFirstChildElement  = 4
	mGetNextSiblingElement = 6
)

// com is a COM interface pointer.
type com struct{ p unsafe.Pointer }

func (c com) ok() bool { return c.p != nil }

// call invokes method idx of the interface and returns the HRESULT.
//
// Callers pass out-parameters as uintptr(unsafe.Pointer(&v)). Outside a
// syscall's own argument list such a uintptr is just a number: if the
// goroutine's stack grew on the way to SyscallN, v would move and the COM
// method would write its result (often a BSTR or an interface we must
// free) into the old stack. uintptrescapes makes the compiler put those
// variables on the heap and keep them alive for the call, as it does for
// LazyProc.Call; noinline keeps the directive in effect.
//
//go:uintptrescapes
//go:noinline
func (c com) call(idx int, args ...uintptr) int32 {
	vtbl := *(*unsafe.Pointer)(c.p)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(idx)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(c.p)}, args...)...)
	return int32(r)
}

func (c *com) release() {
	if c.p != nil {
		c.call(mRelease)
		c.p = nil
	}
}

// variantI4 and variantBSTR are VARIANTs holding a number or a string
// (24 bytes on 64-bit Windows, passed by reference).
type variantI4 struct {
	VT uint16
	_  [3]uint16
	I4 int32
	_  int32
	_  uintptr
}

type variantBSTR struct {
	VT  uint16
	_   [3]uint16
	Str *uint16
	_   uintptr
}

// variantBSTRIn is a VARIANT holding a BSTR made by SysAllocString, kept as
// a number: it is Windows memory, freed with SysFreeString.
type variantBSTRIn struct {
	VT  uint16
	_   [3]uint16
	Str uintptr
	_   uintptr
}

func freeBSTR(p *uint16) {
	if p != nil {
		procSysFreeString.Call(uintptr(unsafe.Pointer(p)))
	}
}

// uia is the UI Automation client and what it knows about the browser
// window in the foreground.
type uia struct {
	auto    com
	walker  com
	hwnd    uintptr   // window the cache below is about
	exe     string    // the program it belongs to
	edit    com       // its address bar
	looked  time.Time // when the address bar was looked for
	private bool
	last    string // the last address read in this window
}

type uiaReq struct {
	pid    uint32
	exe    string
	report bool
	reply  chan uiaResp
}

type uiaResp struct {
	tab    BrowserTab
	report string
}

var (
	uiaOnce sync.Once
	uiaReqs = make(chan uiaReq)
	uiaBusy atomic.Bool
)

func uiaAsk(r uiaReq, wait time.Duration) (uiaResp, bool) {
	uiaOnce.Do(func() { go uiaLoop() })
	if uiaBusy.Load() {
		return uiaResp{}, false // still stuck on an earlier window
	}
	r.reply = make(chan uiaResp, 1)
	select {
	case uiaReqs <- r:
	case <-time.After(wait):
		return uiaResp{}, false
	}
	select {
	case resp := <-r.reply:
		return resp, true
	case <-time.After(wait):
		return uiaResp{}, false
	}
}

func uiaLoop() {
	runtime.LockOSThread() // COM objects belong to this thread
	windows.CoInitializeEx(0, coinitMultithreaded)
	u := &uia{}
	var p unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&p)))
	if int32(hr) >= 0 {
		u.auto = com{p}
		var w unsafe.Pointer
		if u.auto.call(mGetControlViewWalker, uintptr(unsafe.Pointer(&w))) >= 0 {
			u.walker = com{w}
		}
	}
	for r := range uiaReqs {
		uiaBusy.Store(true)
		var resp uiaResp
		if u.auto.ok() {
			if r.report {
				resp.report = u.report()
			} else {
				resp.tab = u.tab(r.pid, r.exe)
			}
		} else {
			resp.report = "UI Automation is not available on this computer."
		}
		uiaBusy.Store(false)
		r.reply <- resp
	}
}

// ForegroundTab reads the address bar of pid's window in the foreground.
func (Windows) ForegroundTab(pid uint32, exe string) BrowserTab {
	resp, _ := uiaAsk(uiaReq{pid: pid, exe: exe}, uiaTimeout)
	return resp.tab
}

// BrowserReport describes the window in the foreground as UI Automation
// sees it, for checking how a browser shows its address bar and private
// windows.
func (Windows) BrowserReport() string {
	resp, ok := uiaAsk(uiaReq{report: true}, 20*time.Second)
	if !ok {
		return "The window didn't answer in time."
	}
	return resp.report
}

func foregroundWindow() (uintptr, uint32) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return 0, 0
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	return hwnd, pid
}

func windowText(hwnd uintptr, proc *windows.LazyProc) string {
	buf := make([]uint16, 512)
	n, _, _ := proc.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}

// tab returns what the foreground window of pid shows.
func (u *uia) tab(pid uint32, exe string) BrowserTab {
	hwnd, owner := foregroundWindow()
	if hwnd == 0 || owner != pid {
		return BrowserTab{}
	}
	// Look for the address bar in a new window, and again every few
	// seconds while it can't be found: a window still opening, or a
	// full-screen video that hides it, shows it again later.
	if hwnd != u.hwnd || (!u.edit.ok() && time.Since(u.looked) >= addressRetry) {
		if hwnd != u.hwnd {
			u.hwnd, u.exe, u.last, u.private = hwnd, exe, "", false
		}
		u.edit.release()
		u.looked = time.Now()
		root := u.fromHandle(hwnd)
		u.edit = u.addressBar(root, exe)
		// A window seen as private stays private: in full screen Chrome
		// hides the badge that told.
		u.private = u.private || titlePrivate(windowText(hwnd, procGetWindowTextW)) || u.badgePrivate()
		root.release()
	}
	if !u.edit.ok() {
		// No address bar (a full-screen video hides it): the window shows
		// what it showed before.
		return BrowserTab{Address: u.last, Private: u.private, Known: u.last != "" || u.private}
	}
	if v, ok := u.value(u.edit); ok {
		u.last = v
	}
	return BrowserTab{Address: u.last, Private: u.private, Known: true}
}

func (u *uia) fromHandle(hwnd uintptr) com {
	var p unsafe.Pointer
	if u.auto.call(mElementFromHandle, hwnd, uintptr(unsafe.Pointer(&p))) < 0 {
		return com{}
	}
	return com{p}
}

// condition makes "property == value" for a number or a string value.
func (u *uia) condition(prop int, value any) com {
	var p unsafe.Pointer
	switch v := value.(type) {
	case int:
		vr := variantI4{VT: vtI4, I4: int32(v)}
		u.auto.call(mCreatePropertyCondition, uintptr(prop), uintptr(unsafe.Pointer(&vr)), uintptr(unsafe.Pointer(&p)))
	case string:
		w, _ := windows.UTF16PtrFromString(v)
		b, _, _ := procSysAllocString.Call(uintptr(unsafe.Pointer(w)))
		if b == 0 {
			return com{}
		}
		vr := variantBSTRIn{VT: vtBSTR, Str: b}
		u.auto.call(mCreatePropertyCondition, uintptr(prop), uintptr(unsafe.Pointer(&vr)), uintptr(unsafe.Pointer(&p)))
		procSysFreeString.Call(b) // the condition keeps its own copy
	}
	return com{p}
}

// findFirst returns the first element under el matching prop == value.
func (u *uia) findFirst(el com, prop int, value any) com {
	if !el.ok() {
		return com{}
	}
	cond := u.condition(prop, value)
	if !cond.ok() {
		// No property conditions (some UI Automation versions): look
		// through everything and compare.
		var found com
		for _, e := range u.all(el, 3000) {
			if !found.ok() && u.matches(e, prop, value) {
				found = e
				continue
			}
			e.release()
		}
		return found
	}
	defer cond.release()
	var p unsafe.Pointer
	if el.call(mFindFirst, treeScopeDescendants, uintptr(cond.p), uintptr(unsafe.Pointer(&p))) < 0 {
		return com{}
	}
	return com{p}
}

// findAll returns the elements under el matching prop == value (at most
// limit); the caller releases them.
func (u *uia) findAll(el com, prop int, value any, limit int) []com {
	cond := u.condition(prop, value)
	if !cond.ok() {
		var out []com
		for _, e := range u.all(el, 3000) {
			if len(out) < limit && u.matches(e, prop, value) {
				out = append(out, e)
				continue
			}
			e.release()
		}
		return out
	}
	defer cond.release()
	return u.elements(el, cond, limit)
}

// all returns every element under el (at most limit).
func (u *uia) all(el com, limit int) []com {
	var p unsafe.Pointer
	if !el.ok() || u.auto.call(mCreateTrueCondition, uintptr(unsafe.Pointer(&p))) < 0 || p == nil {
		return nil
	}
	cond := com{p}
	defer cond.release()
	return u.elements(el, cond, limit)
}

func (u *uia) elements(el, cond com, limit int) []com {
	var arr unsafe.Pointer
	if el.call(mFindAll, treeScopeDescendants, uintptr(cond.p), uintptr(unsafe.Pointer(&arr))) < 0 || arr == nil {
		return nil
	}
	a := com{arr}
	defer a.release()
	var n int32
	a.call(mArrayLength, uintptr(unsafe.Pointer(&n)))
	var out []com
	for i := int32(0); i < n && len(out) < limit; i++ {
		var p unsafe.Pointer
		if a.call(mArrayElement, uintptr(i), uintptr(unsafe.Pointer(&p))) >= 0 && p != nil {
			out = append(out, com{p})
		}
	}
	return out
}

// matches compares one property of el with value.
func (u *uia) matches(el com, prop int, value any) bool {
	switch prop {
	case uiaControlTypeProperty:
		return u.controlType(el) == value
	case uiaClassNameProperty:
		return u.str(el, mGetCurrentClassName) == value
	case uiaAutomationIDProperty:
		return u.str(el, mGetCurrentAutomationID) == value
	case uiaNameProperty:
		return u.str(el, mGetCurrentName) == value
	}
	return false
}

// addressBar finds the browser's address bar: Chromium's omnibox, Firefox's
// URL bar, or else the first text box (the toolbar comes before the page).
func (u *uia) addressBar(root com, exe string) com {
	var e com
	if IsFirefoxLike(exe) {
		e = u.findFirst(root, uiaAutomationIDProperty, "urlbar-input")
	} else {
		e = u.findFirst(root, uiaClassNameProperty, "OmniboxViewViews")
	}
	if !e.ok() {
		e = u.findFirst(root, uiaControlTypeProperty, uiaEditControlType)
	}
	return e
}

// value reads an element's Value (the address bar's text).
func (u *uia) value(el com) (string, bool) { return u.propString(el, uiaValueValueProperty) }

// propString reads a string property of an element.
func (u *uia) propString(el com, prop int) (string, bool) {
	var v variantBSTR
	if el.call(mGetCurrentPropertyValue, uintptr(prop), uintptr(unsafe.Pointer(&v))) < 0 {
		return "", false
	}
	defer procVariantClear.Call(uintptr(unsafe.Pointer(&v)))
	if v.VT != vtBSTR {
		return "", false
	}
	if v.Str == nil { // a null BSTR is an empty string
		return "", true
	}
	return windows.UTF16PtrToString(v.Str), true
}

func (u *uia) str(el com, idx int) string {
	var s *uint16
	if el.call(idx, uintptr(unsafe.Pointer(&s))) < 0 || s == nil {
		return ""
	}
	defer freeBSTR(s)
	return windows.UTF16PtrToString(s)
}

func (u *uia) controlType(el com) int {
	var t int32
	el.call(mGetCurrentControlType, uintptr(unsafe.Pointer(&t)))
	return int(t)
}

// badgePrivate looks along the address bar's toolbar for the button a
// browser shows on a private window ("Incognito" next to Chrome's profile
// button, Edge's "InPrivate").
func (u *uia) badgePrivate() bool {
	if !u.edit.ok() || !u.walker.ok() {
		return false
	}
	// The toolbar is a few levels above the address bar; searching only
	// there keeps the page itself out of it.
	cur := u.edit
	cur.call(1) // AddRef: cur is released below like the parents
	for i := 0; i < maxAncestorsToSearch; i++ {
		var p unsafe.Pointer
		if u.walker.call(mGetParentElement, uintptr(cur.p), uintptr(unsafe.Pointer(&p))) < 0 || p == nil {
			break
		}
		cur.release()
		cur = com{p}
	}
	defer cur.release()
	private := false
	for _, b := range u.findAll(cur, uiaControlTypeProperty, uiaButtonControlType, 200) {
		if !private && IsPrivateBadge(u.exe, u.str(b, mGetCurrentName), u.str(b, mGetCurrentClassName)) {
			private = true
		}
		b.release()
	}
	return private
}

var controlNames = map[int]string{
	50000: "Button", 50001: "Calendar", 50002: "CheckBox", 50003: "ComboBox", 50004: "Edit", 50005: "Hyperlink",
	50006: "Image", 50007: "ListItem", 50008: "List", 50009: "Menu", 50010: "MenuBar", 50011: "MenuItem",
	50018: "Tab", 50019: "TabItem", 50020: "Text", 50021: "ToolBar", 50025: "Custom", 50026: "Group",
	50030: "Document", 50031: "SplitButton", 50032: "Window", 50033: "Pane", 50037: "TitleBar",
}

// report lists the foreground window's elements, a level of indent per
// level of the tree, with what the tracker makes of the window.
func (u *uia) report() string {
	hwnd, pid := foregroundWindow()
	if hwnd == 0 {
		return "No window is in the foreground."
	}
	var b strings.Builder
	exe := ""
	if path, err := (Windows{}).ImagePath(pid); err == nil {
		exe = ExeBase(path)
	}
	title := windowText(hwnd, procGetWindowTextW)
	fmt.Fprintf(&b, "Program: %s\nWindow class: %s\nTitle: %s\n", exe, windowText(hwnd, procGetClassNameW), title)
	u.hwnd = 0 // read the window afresh
	tab := u.tab(pid, exe)
	fmt.Fprintf(&b, "Address bar found: %v\nAddress: %s\nPrivate (title): %v\nPrivate (toolbar badge): %v\n\n",
		u.edit.ok(), tab.Address, titlePrivate(title), u.badgePrivate())
	root := u.fromHandle(hwnd)
	defer root.release()
	count := 0
	var walk func(el com, depth int)
	walk = func(el com, depth int) {
		if count >= reportMaxNodes || depth > reportMaxDepth {
			return
		}
		count++
		ct := u.controlType(el)
		line := fmt.Sprintf("%s%s name=%q class=%q id=%q", strings.Repeat("  ", depth), controlNames[ct],
			u.str(el, mGetCurrentName), u.str(el, mGetCurrentClassName), u.str(el, mGetCurrentAutomationID))
		if ct == uiaEditControlType {
			if v, ok := u.value(el); ok {
				line += fmt.Sprintf(" value=%q", v)
			}
		}
		b.WriteString(line + "\n")
		var c unsafe.Pointer
		if u.walker.call(mGetFirstChildElement, uintptr(el.p), uintptr(unsafe.Pointer(&c))) < 0 {
			return
		}
		for c != nil {
			child := com{c}
			if count >= reportMaxNodes {
				child.release() // cut short: don't walk the rest of the siblings
				break
			}
			walk(child, depth+1)
			var next unsafe.Pointer
			if u.walker.call(mGetNextSiblingElement, uintptr(child.p), uintptr(unsafe.Pointer(&next))) < 0 {
				next = nil
			}
			child.release()
			c = next
		}
	}
	switch {
	case root.ok() && u.walker.ok():
		walk(root, 0)
	case root.ok(): // no tree walker: a flat list
		for _, e := range u.all(root, reportMaxNodes) {
			count++
			line := fmt.Sprintf("%s name=%q class=%q id=%q", controlNames[u.controlType(e)],
				u.str(e, mGetCurrentName), u.str(e, mGetCurrentClassName), u.str(e, mGetCurrentAutomationID))
			if v, ok := u.value(e); ok && u.controlType(e) == uiaEditControlType {
				line += fmt.Sprintf(" value=%q", v)
			}
			b.WriteString(line + "\n")
			e.release()
		}
	}
	if count >= reportMaxNodes {
		b.WriteString("… (cut short)\n")
	}
	return b.String()
}
