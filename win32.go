package main

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")
)

var procs sync.Map // looking a function up once is enough

func call(d *syscall.LazyDLL, n string, a ...uintptr) uintptr {
	v, ok := procs.Load(n)
	if !ok {
		v, _ = procs.LoadOrStore(n, d.NewProc(n))
	}
	p := v.(*syscall.LazyProc)
	if p.Find() != nil {
		return 0
	}
	r, _, _ := p.Call(a...)
	return r
}
func u16(s string) uintptr {
	p, _ := syscall.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
	return ptr(p)
}

type rect struct{ L, T, R, B int32 }
type point struct{ X, Y int32 }

// ptr hands Windows an address. Keeping recent ones here forces them onto the
// heap (where Go never moves them) and stops them being freed mid-call.
func ptr[T any](v *T) uintptr {
	keep[keepAt.Add(1)%512].Store(&heldPtr{unsafe.Pointer(v)})
	return uintptr(unsafe.Pointer(v))
}

type heldPtr struct{ p unsafe.Pointer }

var keep [512]atomic.Pointer[heldPtr]
var keepAt atomic.Uint32

// ---- finding the Roblox window ----

var enumFound uintptr
var enumCB = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if call(user32, "IsWindowVisible", h) == 0 || windowText(h) != "Roblox" {
		return 1
	}
	if strings.HasPrefix(strings.ToLower(exeOf(h)), "robloxplayer") {
		enumFound = h
		return 0
	}
	return 1
})

func windowText(h uintptr) string {
	b := make([]uint16, 128)
	n := call(user32, "GetWindowTextW", h, ptr(&b[0]), 128)
	return syscall.UTF16ToString(b[:n])
}
func pidOf(h uintptr) uint32 {
	var pid uint32
	call(user32, "GetWindowThreadProcessId", h, ptr(&pid))
	return pid
}
func exeOf(h uintptr) string {
	p := call(kernel32, "OpenProcess", 0x1000, 0, uintptr(pidOf(h)))
	if p == 0 {
		return ""
	}
	defer call(kernel32, "CloseHandle", p)
	b := make([]uint16, 512)
	n := uint32(512)
	call(kernel32, "QueryFullProcessImageNameW", p, 0, ptr(&b[0]), ptr(&n))
	return filepath.Base(strings.ReplaceAll(syscall.UTF16ToString(b[:n]), `\`, "/"))
}
func findRoblox() uintptr {
	enumFound = 0
	call(user32, "EnumWindows", enumCB, 0)
	return enumFound
}

// clientRect gives the game picture's position on screen.
func clientRect(h uintptr) (x, y, w, ht int) {
	var r rect
	var p point
	if h == 0 || call(user32, "GetClientRect", h, ptr(&r)) == 0 {
		return
	}
	call(user32, "ClientToScreen", h, ptr(&p))
	return int(p.X), int(p.Y), int(r.R), int(r.B)
}

func foreground() uintptr { return call(user32, "GetForegroundWindow") }

func activate(h uintptr) bool {
	for i := 0; i < 6; i++ {
		if foreground() == h {
			return true
		}
		if call(user32, "IsIconic", h) != 0 {
			call(user32, "ShowWindow", h, 9)
		}
		me := call(kernel32, "GetCurrentThreadId")
		var x uint32
		other := call(user32, "GetWindowThreadProcessId", foreground(), ptr(&x))
		if other != 0 && other != me {
			call(user32, "AttachThreadInput", me, other, 1)
		}
		call(user32, "BringWindowToTop", h)
		call(user32, "SetForegroundWindow", h)
		if other != 0 && other != me {
			call(user32, "AttachThreadInput", me, other, 0)
		}
		time.Sleep(120 * time.Millisecond)
	}
	return foreground() == h
}

func closeRoblox(h uintptr) {
	if h == 0 {
		return
	}
	pid := pidOf(h)
	call(user32, "PostMessageW", h, 0x10, 0, 0)
	for i := 0; i < 25; i++ {
		time.Sleep(200 * time.Millisecond)
		if findRoblox() == 0 {
			return
		}
	}
	if p := call(kernel32, "OpenProcess", 1, 0, uintptr(pid)); p != 0 {
		call(kernel32, "TerminateProcess", p, 0)
		call(kernel32, "CloseHandle", p)
	}
}

func openURL(u string) bool {
	return call(shell32, "ShellExecuteW", 0, u16("open"), u16(u), 0, 0, 1) > 32
}

// ---- screenshots ----

type bmih struct {
	Size          uint32
	W, H          int32
	Planes, Bits  uint16
	Compr, SizeIm uint32
	XP, YP        int32
	Used, Imp     uint32
}

// shot keeps the drawing surface for one screenshot size, so repeated looks at
// the same area cost almost nothing.
type shot struct {
	dc, bm uintptr
	img    *Img
}

var shots = map[[2]int]*shot{}

// grab returns a view that is only valid until the next grab of the same size.
// Only the bot's own thread may call it.
func grab(x, y, w, h int) (*Img, error) {
	if w <= 0 || h <= 0 {
		return nil, errors.New("empty area")
	}
	id := [2]int{w, h}
	s := shots[id]
	if s == nil {
		if len(shots) >= 16 {
			dropShots()
		}
		dc := call(gdi32, "CreateCompatibleDC", 0)
		bm, px := dib(dc, w, h)
		if bm == 0 {
			call(gdi32, "DeleteDC", dc)
			return nil, errors.New("could not set up a screenshot")
		}
		s = &shot{dc, bm, &Img{w, h, px}}
		shots[id] = s
	}
	scr := call(user32, "GetDC", 0)
	ok := call(gdi32, "BitBlt", s.dc, 0, 0, uintptr(w), uintptr(h), scr, uintptr(x), uintptr(y), 0x00CC0020)
	call(user32, "ReleaseDC", 0, scr)
	call(gdi32, "GdiFlush")
	if ok == 0 {
		return nil, errors.New("could not read the screen")
	}
	return s.img, nil
}

func dropShots() {
	for k, s := range shots {
		call(gdi32, "DeleteDC", s.dc)
		call(gdi32, "DeleteObject", s.bm)
		delete(shots, k)
	}
}

// dib makes a bitmap whose pixels we can read and write directly.
func dib(dc uintptr, w, h int) (uintptr, []byte) {
	bi := bmih{W: int32(w), H: -int32(h), Planes: 1, Bits: 32}
	bi.Size = uint32(unsafe.Sizeof(bi))
	bits := new(unsafe.Pointer)
	bm := call(gdi32, "CreateDIBSection", dc, ptr(&bi), 0, ptr(bits), 0, 0)
	if bm == 0 {
		return 0, nil
	}
	call(gdi32, "SelectObject", dc, bm)
	return bm, unsafe.Slice((*byte)(*bits), w*h*4)
}

// ---- keyboard and mouse, sent the normal Windows way ----

var scan = map[string]uint16{
	"w": 0x11, "a": 0x1e, "s": 0x1f, "d": 0x20, "e": 0x12, "space": 0x39, "r": 0x13, "esc": 0x01, "enter": 0x1c,
	"1": 0x02, "2": 0x03, "3": 0x04, "4": 0x05, "5": 0x06, "6": 0x07, "7": 0x08, "i": 0x17, "o": 0x18, "left": 0x33, "right": 0x34, "up": 0x149, "down": 0x151, "l": 0x26, "shift": 0x2a,
}

type inputKey struct {
	Type       uint32
	_          uint32
	Vk, Scan   uint16
	Flags, Tim uint32
	_          uint32
	Extra      uintptr
	_          [8]byte
}
type inputMouse struct {
	Type       uint32
	_          uint32
	Dx, Dy     int32
	Data, Flag uint32
	Time       uint32
	_          uint32
	Extra      uintptr
}

func tick() uint32 { return uint32(call(kernel32, "GetTickCount")) }

func rawKey(name string, down bool) {
	s := scan[name]
	in := inputKey{Type: 1, Scan: s & 0xff, Flags: 8}
	if s&0x100 != 0 {
		in.Flags |= 1
	}
	if !down {
		in.Flags |= 2
	}
	call(user32, "SendInput", 1, ptr(&in), 40)
}
func rawMouse(flag uint32) {
	in := inputMouse{Flag: flag}
	call(user32, "SendInput", 1, ptr(&in), 40)
}

func cursor() (x, y int) {
	var p point
	call(user32, "GetCursorPos", ptr(&p))
	return int(p.X), int(p.Y)
}
func keyDown(vk int) bool { return call(user32, "GetAsyncKeyState", uintptr(vk))&0x8000 != 0 }

var vks = map[string]int{}

func vkOf(k string) int {
	if v, ok := vks[k]; ok {
		return v
	}
	s := uintptr(scan[k] & 0xff)
	if scan[k]&0x100 != 0 {
		s |= 0xe000
	}
	vks[k] = int(call(user32, "MapVirtualKeyW", s, 3))
	return vks[k]
}

func lastInputTick() uint32 {
	v := struct{ Size, Time uint32 }{Size: 8}
	call(user32, "GetLastInputInfo", ptr(&v))
	return v.Time
}
